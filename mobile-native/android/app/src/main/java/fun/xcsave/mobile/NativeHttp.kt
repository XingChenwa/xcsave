package `fun`.xcsave.mobile

import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.atomic.AtomicBoolean

class ApiFailure(val code: Int, message: String,val retryMillis: Long=0) : Exception(message)
class Cancelled : Exception("已取消")
class Operation {
    val cancelled = AtomicBoolean(false)
    @Volatile var connection: HttpURLConnection? = null
    fun check() { if (cancelled.get()) throw Cancelled() }
    fun cancel() { cancelled.set(true); connection?.disconnect() }
}

object NativeHttp {
    private var testOrigins: List<String>?=null
    val API: String get() = testOrigins?.get(0)?.plus("/v2") ?: "https://api.xcsave.fun/v2"
    val NEXUS: String get() = testOrigins?.get(1) ?: "https://notgot.xyz"
    val CDN: String get() = testOrigins?.get(2) ?: "https://savecdnapi.q2.hk"
    internal fun configureForTests(hub: String,nexus: String,cdn: String) {
        check(BuildConfig.DEBUG)
        val all=listOf(hub,nexus,cdn)
        require(all.distinct().size==3)
        all.forEach { value -> val parsed=URL(value); require(parsed.protocol=="http" && parsed.host=="127.0.0.1" && parsed.port in 1024..65535 && parsed.userInfo==null && parsed.path.isBlank()) }
        testOrigins=all
    }
    internal fun resetTestOrigins() { check(BuildConfig.DEBUG); testOrigins=null }
    private fun origin(url: URL)=url.protocol+"://"+url.host+(if(url.port in listOf(-1,443)) "" else ":"+url.port)
    fun isNexus(url: String)=origin(URL(url))==NEXUS
    fun open(url: String, method: String = "GET", token: String = "", workerKey: String = "", operation: Operation? = null): HttpURLConnection {
        val parsed = URL(url)
        val origins=testOrigins?.toSet() ?: setOf("https://api.xcsave.fun",NEXUS,CDN)
        require(parsed.userInfo==null && origin(parsed) in origins && (parsed.protocol=="https" || (BuildConfig.DEBUG && testOrigins!=null))) { "服务地址无效" }
        operation?.check()
        val connection = parsed.openConnection() as HttpURLConnection
        connection.instanceFollowRedirects = false
        connection.connectTimeout = 15000
        connection.readTimeout = 30000
        connection.requestMethod = method
        connection.setRequestProperty("Accept", "application/json")
        connection.setRequestProperty("Cache-Control", "no-store")
        connection.setRequestProperty("User-Agent", "xcsave/${BuildConfig.VERSION_NAME} Android-Native")
        if (token.isNotEmpty()) {
            require(origin(parsed) in setOf(API.removeSuffix("/v2"),NEXUS))
            connection.setRequestProperty("Authorization", "Bearer $token")
        }
        if (workerKey.isNotEmpty()) {
            require(origin(parsed)==NEXUS)
            connection.setRequestProperty("X-Worker-Key", workerKey)
        }
        operation?.connection = connection
        return connection
    }
    fun json(url: String, method: String = "GET", body: JSONObject? = null, token: String = "", workerKey: String = "", operation: Operation? = null, extraHeaders: Map<String,String> = emptyMap()): String {
        val connection = open(url, method, token, workerKey, operation)
        try {
            for((key,value) in extraHeaders) {
                require(key in setOf("X-SG-Path","X-SG-Size","X-Moon-Session"))
                require(!value.contains('\r') && !value.contains('\n'))
                connection.setRequestProperty(key,value)
            }
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                val data = body.toString().toByteArray(Charsets.UTF_8)
                connection.setFixedLengthStreamingMode(data.size)
                connection.outputStream.use { it.write(data) }
            }
            val code = connection.responseCode
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            val raw = stream?.use { streamValue ->
                val out = java.io.ByteArrayOutputStream()
                val buffer = ByteArray(32768)
                while (true) {
                    val count = streamValue.read(buffer)
                    if (count < 0) break
                    require(out.size()+count <= 4*1024*1024) { "服务响应过大" }
                    out.write(buffer,0,count)
                    operation?.check()
                }
                out.toString("UTF-8")
            }.orEmpty()
            operation?.check()
            if (code !in 200..299) {
                val message = runCatching { JSONObject(raw).optString("error").ifBlank { JSONObject(raw).optString("message") } }.getOrDefault("")
                throw ApiFailure(code, message.take(200).ifBlank { "请求未完成（HTTP $code）" },retryMillis(connection,raw))
            }
            return raw.ifBlank { "{}" }
        } finally { connection.disconnect(); operation?.connection = null }
    }
}

fun retryMillis(connection: HttpURLConnection,body: String=""): Long {
    val header=connection.getHeaderField("Retry-After").orEmpty().trim()
    val seconds=header.toLongOrNull()
    val date=if(seconds==null && header.isNotEmpty()) runCatching { java.time.ZonedDateTime.parse(header,java.time.format.DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli()-System.currentTimeMillis() }.getOrDefault(0) else 0
    val json=runCatching { JSONObject(body).optLong("retry_after_seconds",0) }.getOrDefault(0)
    return maxOf(seconds?.coerceIn(0,600)?.times(1000) ?: date,json.coerceIn(0,600)*1000).coerceIn(0,600000)
}
fun waitCancellable(operation: Operation,millis: Long) {
    val until=System.currentTimeMillis()+millis
    while(System.currentTimeMillis()<until) { operation.check(); Thread.sleep(minOf(100,until-System.currentTimeMillis()).coerceAtLeast(1)) }
    operation.check()
}

data class Session(val token: String, val user: JSONObject)
class AccountClient(private val vault: SecretStore) {
    @Volatile var session: Session? = null; private set
    @Volatile var storageError = ""; private set
    init {
        runCatching { vault.read("account")?.let { data ->
            val objectValue = JSONObject(data)
            session = Session(objectValue.getString("token"), objectValue.getJSONObject("user"))
        } }.onFailure { storageError = "旧登录会话不可用，请重新登录"; runCatching { vault.remove("account") } }
    }
    fun call(path: String, method: String = "GET", body: JSONObject? = null, authenticated: Boolean = false, operation: Operation? = null): String {
        require(path.startsWith("/") && !path.startsWith("//"))
        val token = if (authenticated) session?.token ?: throw ApiFailure(401,"请先登录 xcsave") else ""
        try { return NativeHttp.json(NativeHttp.API + path, method, body, token, operation = operation) }
        catch (failure: ApiFailure) {
            if (authenticated && failure.code == 401) clearIfCurrent(token)
            throw failure
        }
    }
    @Synchronized fun accept(raw: String) {
        val reply = JSONObject(raw)
        val token = reply.getString("token")
        require(Regex("^[A-Za-z0-9_-]{43}$").matches(token)) { "登录会话格式无效" }
        val user = reply.getJSONObject("user")
        require(user.optString("id").isNotBlank() && user.optString("name").length <= 200) { "账号资料无效" }
        try { vault.write("account", JSONObject().put("token",token).put("user",user).toString()) }
        catch(error: Exception) {
            runCatching { NativeHttp.json(NativeHttp.API+"/auth/logout","POST",JSONObject(),token=token) }
            throw error
        }
        session = Session(token,user)
        storageError = ""
    }
    fun login(email: String, password: String) { accept(call("/auth/password/login","POST",JSONObject().put("email",email.trim()).put("password",password))) }
    fun refresh() {
        val active = session ?: throw ApiFailure(401,"请先登录")
        val reply = JSONObject(call("/auth/me",authenticated=true))
        synchronized(this) {
            if(session?.token!=active.token) return
            accept(JSONObject().put("token",active.token).put("user",reply.getJSONObject("user")).toString())
        }
    }
    fun code(email: String,purpose: String): JSONObject = JSONObject(call("/auth/email/code","POST",JSONObject().put("email",email.trim()).put("purpose",purpose),authenticated=purpose=="delete"))
    fun logout() {
        try { if (session != null) call("/auth/logout","POST",JSONObject(),true) } finally { clear() }
    }
    @Synchronized fun clear() { session = null; vault.remove("account") }
    @Synchronized fun clearIfCurrent(token: String) { if(session?.token==token) clear() }
    fun community(): JSONArray = JSONArray(call("/saves"))
}

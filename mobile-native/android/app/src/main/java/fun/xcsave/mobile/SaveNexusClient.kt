package `fun`.xcsave.mobile

import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.util.UUID

data class NexusPending(val userCode: String,val deviceCode: String,val expires: Long,var interval: Int,var next: Long)
class SaveNexusClient(private val vault: SecretStore) {
    @Volatile var token = ""; private set
    @Volatile var username = ""; private set
    @Volatile var expires = 0L; private set
    @Volatile private var renewAt=0L
    @Volatile private var longGrant=false
    @Volatile var pending: NexusPending? = null; private set
    init {
        runCatching { vault.read("savenexus")?.let { raw ->
            val obj = JSONObject(raw)
            if (obj.optLong("expires") > System.currentTimeMillis()/1000) {
                token = obj.getString("token"); username = obj.optString("username"); expires = obj.getLong("expires")
                renewAt=obj.optLong("renewAt",expires); longGrant=obj.optBoolean("longGrant",true)
            } else vault.remove("savenexus")
        } }.onFailure { runCatching { vault.remove("savenexus") } }
    }
    fun signedIn() = token.isNotEmpty() && expires > System.currentTimeMillis()/1000
    fun start(): NexusPending {
        val reply = JSONObject(NativeHttp.json(NativeHttp.NEXUS+"/device/start","POST",JSONObject().put("app","xcsaveps5")
            .put("device","xcsave ${BuildConfig.VERSION_NAME} · Android PS5 存档服务").put("remember",true)))
        val code = reply.getString("user_code")
        require(Regex("^[A-Z0-9]{5}-[A-Z0-9]{5}$").matches(code)) { "服务授权码格式无效" }
        val interval = reply.optInt("interval",3).coerceIn(3,600)
        val now = System.currentTimeMillis()/1000
        return NexusPending(code,reply.getString("device_code"),now+reply.getLong("expires_in").coerceIn(1,600),interval,now+interval).also { pending=it }
    }
    fun poll(): Boolean {
        val value = pending ?: return signedIn()
        val now = System.currentTimeMillis()/1000
        require(now < value.expires) { pending=null; "授权已到期，请重试" }
        if (now < value.next) return false
        value.next = now+value.interval
        val reply = JSONObject(NativeHttp.json(NativeHttp.NEXUS+"/device/token","POST",JSONObject().put("device_code",value.deviceCode)))
        if (pending !== value) return false
        when (reply.optString("state")) {
            "pending","slow_down" -> {
                if (reply.optString("state") == "slow_down") value.interval = (value.interval+3).coerceAtMost(600)
                value.interval = maxOf(value.interval,reply.optInt("interval",value.interval)).coerceAtMost(600)
                value.next = now+value.interval
                return false
            }
            "approved" -> {
                val secret = reply.getString("token")
                require(secret.length in 8..4096 && secret.none { it.code !in 33..126 }) { "服务会话无效" }
                val ttl=reply.optLong("expires_in",3600)
                require(ttl in 1..7*24*3600) { "服务授权有效期无效" }
                val until = now+ttl
                val name = reply.optString("username","已授权账号")
                try { synchronized(this) {
                    require(pending===value) { "授权已取消" }
                    vault.write("savenexus",JSONObject().put("token",secret).put("username",name).put("expires",until).put("renewAt",now+ttl*2/3).put("longGrant",ttl>3600).toString())
                    token=secret; username=name; expires=until; renewAt=now+ttl*2/3; longGrant=ttl>3600; pending=null
                } }
                catch(error: Exception) { runCatching { NativeHttp.json(NativeHttp.NEXUS+"/logout","POST",JSONObject(),token=secret) }; throw error }
                return true
            }
            else -> { pending=null; error("授权未获批准，请重新连接") }
        }
    }
    fun cancelAuth() { synchronized(this) { pending=null } }
    fun logout() {
        val captured=token
        try { if (captured.isNotEmpty()) NativeHttp.json(NativeHttp.NEXUS+"/logout","POST",JSONObject(),token=captured) }
        finally { synchronized(this) { clearIfCurrent(captured); pending=null } }
    }
    @Synchronized private fun clearIfCurrent(captured: String) { if(token==captured) { token=""; username=""; expires=0; renewAt=0; longGrant=false; vault.remove("savenexus") } }
    @Synchronized private fun workerToken(): String {
        if(!signedIn()) { if(token.isNotEmpty()) clearIfCurrent(token); error("SaveNexus(CN) 授权已到期，请重新连接") }
        val captured=token; val now=System.currentTimeMillis()/1000
        if(!longGrant && now>=renewAt) {
            try {
                val result=JSONObject(NativeHttp.json(NativeHttp.NEXUS+"/renew","POST",JSONObject(),token=captured))
                val next=result.getString("token"); val ttl=result.getLong("expires_in")
                require(next.length in 8..4096 && next.none { it.code !in 33..126 } && ttl in 1..3600) { "服务续期响应无效" }
                if(token==captured) {
                    vault.write("savenexus",JSONObject().put("token",next).put("username",username).put("expires",now+ttl).put("renewAt",now+ttl*2/3).put("longGrant",false).toString())
                    token=next; expires=now+ttl; renewAt=now+ttl*2/3
                }
            } catch(failure: ApiFailure) { if(failure.code==401) clearIfCurrent(captured); throw failure }
        }
        return token
    }
    private fun workerJson(path: String,method: String="GET",body: JSONObject?=null,operation: Operation?=null,headers: Map<String,String> = emptyMap()): String {
        val captured=workerToken()
        try { return NativeHttp.json(NativeHttp.NEXUS+path,method,body,workerKey=captured,operation=operation,extraHeaders=headers) }
        catch(failure: ApiFailure) { if(failure.code==401 || failure.message?.lowercase() in setOf("authorize_device","invalid_token","token_expired","token_revoked")) clearIfCurrent(captured); throw failure }
    }
    fun identity(): String {
        val captured=workerToken()
        var name=username
        if(name.isBlank() || name=="已授权账号") {
            val profile=JSONObject(NativeHttp.json(NativeHttp.NEXUS+"/me",token=captured))
            name=when(val user=profile.opt("user")) { is JSONObject -> user.optString("username",user.optString("login")); is String -> user; else -> "" }
            synchronized(this) { check(token==captured) { "存档服务账号已切换，请重新操作" }; username=name }
        }
        require(name.isNotBlank() && name.length<=256) { "无法核对存档服务账号，请重新授权" }
        return name
    }
    fun reservation(path: String,body: JSONObject,operation: Operation,expectedAccount: String=""): JSONObject {
        require(path in setOf("/slot/begin","/slot/receipt","/slot/cancel"))
        val captured=workerToken(); val owner=identity()
        synchronized(this) { check(token==captured) { "存档服务账号已切换，请重新操作" } }
        if(expectedAccount.isNotEmpty()) require(owner==expectedAccount) { "请切回发起传回的 SaveNexus(CN) 账号" }
        val result=try { JSONObject(NativeHttp.json(NativeHttp.NEXUS+path,"POST",body,workerKey=captured,operation=operation)) }
        catch(failure: ApiFailure) { if(failure.code==401) clearIfCurrent(captured); throw failure }
        return if(path=="/slot/begin") result.put("account",owner) else result
    }
    fun submitFields(fields: Map<String,String>,operation: Operation,sid: String=""): String {
        val boundary="xcsave"+UUID.randomUUID().toString().replace("-","")
        val data=buildString {
            for((key,value) in fields) append("--$boundary\r\nContent-Disposition: form-data; name=\"$key\"\r\n\r\n$value\r\n")
            append("--$boundary--\r\n")
        }.toByteArray()
        val captured=workerToken()
        val connection=NativeHttp.open(NativeHttp.NEXUS+"/slot/api/v1/jobs","POST",workerKey=captured,operation=operation)
        try {
            for((key,value) in sessionHeaders(sid)) connection.setRequestProperty(key,value)
            connection.doOutput=true; connection.setRequestProperty("Content-Type","multipart/form-data; boundary=$boundary"); connection.setFixedLengthStreamingMode(data.size)
            connection.outputStream.use { it.write(data) }
            val code=connection.responseCode
            if(code !in 200..299) { if(code==401) clearIfCurrent(captured); throw ApiFailure(code,"服务握手请求失败（HTTP $code）") }
            val reply=JSONObject(readSmall(connection.inputStream))
            val id=reply.getString("job_id"); require(id.matches(Regex("^[a-f0-9]{32}$"))) { "任务响应无效" }; return id
        } finally { connection.disconnect(); operation.connection=null }
    }
    fun waitForJob(id: String,operation: Operation,sid: String="") {
        val deadline=System.currentTimeMillis()+10*60*1000
        while(true) {
            operation.check(); require(System.currentTimeMillis()<deadline) { "存档服务任务超时，可稍后重试" }
            val result=job(id,operation,sid)
            when(result.optString("status")) {
                "done" -> return
                "failed","error","cancelled" -> error(result.optString("error",result.optString("message","服务任务未完成")))
            }
            waitCancellable(operation,2000)
        }
    }
    fun resultJSON(id: String,operation: Operation,sid: String=""): JSONObject {
        require(id.matches(Regex("^[a-f0-9]{32}$")))
        val deadline=System.currentTimeMillis()+2*60*1000
        while(true) {
            operation.check(); require(System.currentTimeMillis()<deadline) { "服务握手结果仍未准备好" }
            val captured=workerToken()
            val connection=NativeHttp.open(NativeHttp.NEXUS+"/slot/api/v1/jobs/$id/result?_tr="+System.nanoTime(),workerKey=captured,operation=operation)
            var delay=0L
            try {
                for((key,value) in sessionHeaders(sid)) connection.setRequestProperty(key,value)
                val code=connection.responseCode
                val body=readSmall(if(code in 200..299) connection.inputStream else connection.errorStream ?: java.io.ByteArrayInputStream(ByteArray(0)))
                if(code in listOf(202,429,503)) delay=maxOf(1000,retryMillis(connection,body))
                else {
                    if(code==401) clearIfCurrent(captured)
                    if(code!=200) throw ApiFailure(code,"服务握手结果读取失败（HTTP $code）")
                    return JSONObject(body)
                }
            } finally { connection.disconnect(); operation.connection=null }
            waitCancellable(operation,delay)
        }
    }
    fun job(id: String,operation: Operation? = null,sid: String=""): JSONObject {
        require(Regex("^[a-f0-9]{32}$").matches(id)) { "任务 ID 必须为 32 位十六进制" }
        return JSONObject(workerJson("/slot/api/v1/jobs/$id?_tr="+System.nanoTime(),operation=operation,headers=sessionHeaders(sid)))
    }
    fun upload(file: File,name: String,operation: Operation,onProgress: (String,Long,Long)->Unit,fields: Map<String,String> = mapOf("operation" to "decrypt","include_sce_sys" to "true","platform" to "ps5"),sid: String=""): String {
        require(file.length() in 1..1024L*1024*1024) { "文件大小无效" }
        val multipart = File.createTempFile("native-nexus-",".multipart",file.parentFile)
        val boundary = "xcsave"+UUID.randomUUID().toString().replace("-","")
        try {
            multipart.outputStream().use { out ->
                for ((key,value) in fields)
                    out.write("--$boundary\r\nContent-Disposition: form-data; name=\"$key\"\r\n\r\n$value\r\n".toByteArray())
                val clean = name.replace(Regex("[\\\"\\r\\n]"),"_")
                out.write("--$boundary\r\nContent-Disposition: form-data; name=\"files\"; filename=\"$clean\"\r\nContent-Type: application/octet-stream\r\n\r\n".toByteArray())
                file.inputStream().use { input -> val buffer=ByteArray(131072); var count=0L; while(true) { operation.check(); val n=input.read(buffer); if(n<0) break; out.write(buffer,0,n); count+=n; onProgress("准备上传",count,file.length()) } }
                out.write("\r\n--$boundary--\r\n".toByteArray())
            }
            val digest=MessageDigest.getInstance("SHA-256")
            multipart.inputStream().use { input -> val buffer=ByteArray(131072); while(true) { operation.check(); val n=input.read(buffer); if(n<0) break; digest.update(buffer,0,n) } }
            val raw = workerJson("/slot/api/v1/jobs/uploads/init","POST",JSONObject()
                .put("total_size",multipart.length()).put("sha256",digest.digest().joinToString(""){"%02x".format(it)})
                .put("content_type","multipart/form-data; boundary=$boundary"),operation=operation,headers=sessionHeaders(sid))
            val initialized=JSONObject(raw); val uploadId=initialized.getString("upload_id"); val chunk=initialized.getInt("chunk_size")
            require(Regex("^[a-f0-9]{32}$").matches(uploadId) && chunk in 1..8*1024*1024) { "上传分片响应无效" }
            multipart.inputStream().use { input ->
                val buffer=ByteArray(chunk); var index=0; var sent=0L
                while(true) {
                    operation.check()
                    var n=0
                    while(n<buffer.size) { val read=input.read(buffer,n,buffer.size-n); if(read<0) break; n+=read }
                    if(n==0) break
                    sendChunk("/slot/api/v1/jobs/uploads/chunk/$index?upload_id=$uploadId",buffer,n,operation,sid)
                    sent+=n; index++; onProgress("上传分片",sent,multipart.length())
                }
            }
            val completed=JSONObject(workerJson("/slot/api/v1/jobs/uploads/complete?upload_id=$uploadId","POST",operation=operation,headers=sessionHeaders(sid)))
            val id=completed.getString("job_id"); require(Regex("^[a-f0-9]{32}$").matches(id)); return id
        } finally { multipart.delete() }
    }
    fun downloadResult(id: String,directory: File,operation: Operation,onProgress: (Long,Long)->Unit,sid: String=""): File {
        require(Regex("^[a-f0-9]{32}$").matches(id))
        val path="/slot/api/v1/jobs/$id/result"
        val deadline=System.currentTimeMillis()+10*60*1000
        while(true) {
            operation.check(); require(System.currentTimeMillis()<deadline) { "结果仍在准备，可稍后按任务 ID 重试下载" }
            val captured=workerToken()
            try {
                val metadata=try { resultMetadata(path,captured,sid,operation) } catch(failure: ApiFailure) { throw failure } catch(error: Exception) { operation.check(); null }
                val ticket=if(metadata!=null) runCatching { edgeTicket(path,0,operation,sid) }.getOrNull() else null
                if(ticket!=null) {
                    try { return downloadToTemporary(NativeHttp.CDN+"/_sgx/r/"+ticket.first,directory,operation,onProgress=onProgress,expectedProof=ticket.second,expectedSize=metadata!!.first,expectedETag=metadata.second) }
                    catch(error: Exception) { operation.check(); if(error is java.io.FileNotFoundException) throw error }
                }
                return downloadToTemporary(NativeHttp.NEXUS+path,directory,operation,"",captured,onProgress,sessionId=sid,expectedSize=metadata?.first ?: -1,expectedETag=metadata?.second.orEmpty())
            } catch(failure: ApiFailure) {
                if(failure.code==401) { clearIfCurrent(captured); throw failure }
                if(failure.code !in listOf(202,429,503)) throw failure
                waitCancellable(operation,maxOf(1000,failure.retryMillis))
            }
        }
    }
    private fun resultMetadata(path: String,captured: String,sid: String,operation: Operation): Pair<Long,String>? {
        val connection=NativeHttp.open(NativeHttp.NEXUS+path+"?_tr="+System.nanoTime(),"HEAD",workerKey=captured,operation=operation)
        try {
            if(sid.isNotEmpty()) connection.setRequestProperty("X-Moon-Session",sid)
            val code=connection.responseCode
            if(code in listOf(202,429,503)) throw ApiFailure(code,"结果仍在准备",retryMillis(connection))
            if(code==401) { clearIfCurrent(captured); throw ApiFailure(code,"SaveNexus(CN) 授权已失效") }
            if(code!=200) return null
            val length=connection.contentLengthLong
            require(length in 1..1024L*1024*1024) { "结果大小无效" }
            return length to connection.getHeaderField("ETag").orEmpty().take(256)
        } finally { connection.disconnect(); operation.connection=null }
    }
    private fun edgeTicket(path: String,size: Int,operation: Operation,sid: String=""): Pair<String,String> {
        val result=JSONObject(workerJson("/slot/api/v1/jobs/edge-ticket","POST",operation=operation,headers=sessionHeaders(sid)+mapOf("X-SG-Path" to path.removePrefix("/slot"),"X-SG-Size" to size.toString())))
        val ticket=result.getString("ticket"); val proof=result.getString("proof")
        require(Regex("^[a-f0-9]{64}$").matches(ticket) && Regex("^[a-f0-9]{32}$").matches(proof)) { "CDN 临时票据无效" }
        return ticket to proof
    }
    private fun sendChunk(path: String,data: ByteArray,count: Int,operation: Operation,sid: String) {
        val ticket=runCatching { edgeTicket(path,count,operation,sid) }.getOrNull()
        if(ticket!=null) {
            try {
                sendChunkOnce(NativeHttp.CDN+"/_sgx/u/"+ticket.first,data,count,operation,"",ticket.second)
                return
            } catch(error: Exception) { operation.check() }
        }
        for(attempt in 0..2) {
            val captured=workerToken()
            var delay=(attempt+1)*2000L
            try { sendChunkOnce(NativeHttp.NEXUS+path,data,count,operation,captured,"",sid); return }
            catch(failure: ApiFailure) {
                if(failure.code==401) { clearIfCurrent(captured); throw failure }
                if(attempt==2 || failure.code !in listOf(408,429,500,502,503,504)) throw failure
                delay=maxOf(delay,failure.retryMillis)
            }
            catch(error: java.io.IOException) { if(attempt==2) throw error }
            waitCancellable(operation,delay)
        }
    }
    private fun sendChunkOnce(url: String,data: ByteArray,count: Int,operation: Operation,key: String,proof: String,sid: String="") {
        val connection=NativeHttp.open(url,"POST",workerKey=key,operation=operation)
        try {
            connection.doOutput=true; connection.setRequestProperty("Content-Type","application/octet-stream"); connection.setFixedLengthStreamingMode(count)
            if(sid.isNotEmpty()) connection.setRequestProperty("X-Moon-Session",sid)
            connection.outputStream.use { it.write(data,0,count) }
            val code=connection.responseCode
            if(code !in 200..299) throw ApiFailure(code,"分片上传失败（HTTP $code）",retryMillis(connection))
            if(proof.isNotEmpty()) require(connection.getHeaderField("X-SG-Proof")==proof && connection.getHeaderField("Cache-Control").orEmpty().split(',').any { it.trim().equals("no-store",true) }) { "CDN 响应校验失败" }
            connection.inputStream.use { input -> val buffer=ByteArray(4096); var total=0; while(true) { val n=input.read(buffer); if(n<0) break; total+=n; require(total<=65536) { "分片响应过大" }; operation.check() } }
        } finally { connection.disconnect(); operation.connection=null }
    }
    private fun sessionHeaders(sid: String): Map<String,String> {
        if(sid.isEmpty()) return emptyMap()
        require(sid.matches(Regex("^[a-f0-9]{32}$")))
        return mapOf("X-Moon-Session" to sid)
    }
    private fun readSmall(input: java.io.InputStream): String = input.use { source ->
        val output=java.io.ByteArrayOutputStream(); val buffer=ByteArray(4096)
        while(true) { val n=source.read(buffer); if(n<0) break; require(output.size()+n<=1024*1024) { "服务响应过大" }; output.write(buffer,0,n) }
        output.toString("UTF-8")
    }
}

fun downloadToTemporary(url: String,directory: File,operation: Operation,token: String="",workerKey: String="",onProgress: (Long,Long)->Unit={_,_->},expectedProof: String="",sessionId: String="",expectedSize: Long=-1,expectedETag: String=""): File {
    val connection=NativeHttp.open(url,token=token,workerKey=workerKey,operation=operation)
    val file=File.createTempFile("download-",".part",directory)
    var done=false
    try {
        if(sessionId.isNotEmpty()) { require(NativeHttp.isNexus(url) && sessionId.matches(Regex("^[a-f0-9]{32}$"))); connection.setRequestProperty("X-Moon-Session",sessionId) }
        val code=connection.responseCode
        if(code!=200) throw ApiFailure(code,if(code==202) "结果仍在准备，请稍后重试" else "下载失败（HTTP $code）",retryMillis(connection))
        if(expectedProof.isNotEmpty()) require(connection.getHeaderField("X-SG-Proof")==expectedProof && connection.getHeaderField("Cache-Control").orEmpty().split(',').any { it.trim().equals("no-store",true) }) { "CDN 响应校验失败" }
        val length=connection.contentLengthLong
        require(length <= 1024L*1024*1024) { "结果文件超过 1 GiB" }
        if(expectedSize>=0) require(length==expectedSize) { "结果长度与原站记录不一致" }
        if(expectedETag.isNotEmpty()) require(connection.getHeaderField("ETag")==expectedETag) { "结果版本与原站记录不一致" }
        connection.inputStream.use { input -> file.outputStream().use { output ->
            val buffer=ByteArray(131072); var count=0L
            while(true) { operation.check(); val n=input.read(buffer); if(n<0) break; count+=n; require(count<=1024L*1024*1024) { "结果文件过大" }; output.write(buffer,0,n); onProgress(count,length) }
            require(count>0 && (length<0 || count==length)) { "下载不完整，请重试" }
        } }
        done=true
        return file
    } finally { connection.disconnect(); operation.connection=null; if(!done) file.delete() }
}


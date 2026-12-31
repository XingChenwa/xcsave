package `fun`.xcsave.mobile

import android.content.Context
import org.json.JSONObject
import java.io.File

/** Native cloud adapter. Only result bytes/keys, never cloud credentials, cross FFI. */
class NativeSaveService(private val context: Context,private val client: SaveNexusClient) {
    private val operations=OperationGroup()
    @Volatile var progress=JSONObject(); private set
    fun execute(raw: String): String {
        var id=""
        var current: Operation?=null
        try {
            require(raw.length<=2*1024*1024) { "服务请求过大" }
            val request=JSONObject(raw); val op=request.getString("op"); id=request.optString("operationId")
            require(id.length<=128)
            if(op=="console.service.cancel") {
                operations.cancel(id)
                return envelope(JSONObject().put("cancelled",true))
            }
            require(id.isNotEmpty()) { "操作标识无效" }
            val operation=Operation(); current=operation
            operations.register(id,operation)
            val data=when(op) {
                "console.service.identity" -> JSONObject().put("signedIn",client.signedIn()).put("account",if(client.signedIn()) client.identity() else "")
                "console.service.derive" -> {
                    val a=request.getString("clientValue"); val b=request.getString("serverValue")
                    require(Regex("^[a-fA-F0-9]{32}$").matches(a) && Regex("^[a-fA-F0-9]{32}$").matches(b)) { "握手参数无效" }
                    val sid=request.optString("sid")
                    val job=client.submitFields(mapOf("operation" to "ppr_derive","platform" to "ps5","client_value" to a,"server_value" to b),operation,sid)
                    client.waitForJob(job,operation,sid)
                    val response=client.resultJSON(job,operation,sid)
                    val pieces=listOf("key1" to 32,"key2" to 32,"nonce1" to 8,"nonce2" to 8).map { (key,length) ->
                        val value=response.getString(key); require(value.length==length && value.matches(Regex("^[a-fA-F0-9]+$"))) { "存档服务握手响应无效" }; value.lowercase()
                    }
                    JSONObject().put("keys",pieces.joinToString(""))
                }
                "console.service.decrypt","console.service.encrypt" -> {
                    val input=owned(request.getString("inputPath"),true)
                    val output=owned(request.getString("outputPath"),false)
                    require(!output.exists()) { "拒绝覆盖已有结果文件" }
                    val fields=linkedMapOf("operation" to if(op.endsWith("decrypt")) "decrypt" else "encrypt","platform" to "ps5")
                    if(op.endsWith("decrypt")) fields["include_sce_sys"]="true"
                    else {
                        val account=request.getString("accountId"); require(account.matches(Regex("^[a-fA-F0-9]{16}$"))) { "PSN 账号标识无效" }
                        fields["account_id"]=account
                    }
                    val sid=request.optString("sid")
                    if(sid.isNotEmpty()) require(sid.matches(Regex("^[a-f0-9]{32}$")))
                    val job=client.upload(input,request.optString("inputName",input.name),operation,{ stage,n,total -> progress=JSONObject().put("operationId",id).put("phase",stage).put("bytesDone",n).put("bytesTotal",total) },fields,sid)
                    client.waitForJob(job,operation,sid)
                    val downloaded=client.downloadResult(job,context.cacheDir,operation,{ n,total -> progress=JSONObject().put("operationId",id).put("phase","下载服务结果").put("bytesDone",n).put("bytesTotal",total) },sid)
                    try {
                        operation.check()
                        output.parentFile?.mkdirs()
                        val temporary=File(output.parentFile,output.name+".native-part")
                        require(!temporary.exists()) { "临时结果文件已存在，请检查任务状态" }
                        var committed=false
                        try {
                            downloaded.inputStream().use { source -> temporary.outputStream().use { sink ->
                                val buffer=ByteArray(131072)
                                while(true) { operation.check(); val n=source.read(buffer); if(n<0) break; sink.write(buffer,0,n) }
                                sink.fd.sync()
                            } }
                            operation.check(); check(temporary.renameTo(output)) { "无法提交服务结果" }; committed=true
                        } finally { if(!committed) temporary.delete() }
                    } finally { downloaded.delete() }
                    JSONObject().put("path",output.absolutePath)
                }
                "console.service.reserve" -> {
                    val body=JSONObject().put("device",request.getString("device")).put("account",request.getString("account")).put("batch",request.getString("batch")).put("files",request.getJSONArray("files"))
                    val result=client.reservation("/slot/begin",body,operation)
                    require(result.optString("sid").matches(Regex("^[a-f0-9]{32}$")) && result.optString("artifact").isNotBlank()) { "服务预占响应无效" }
                    result
                }
                "console.service.receipt","console.service.release" -> {
                    require(request.getString("account")==client.identity()) { "请切回发起传回的 SaveNexus(CN) 账号" }
                    val body=JSONObject().put("sid",request.getString("sid")).put("artifact",request.getString("artifact"))
                    val expected=if(op.endsWith("receipt")) "sealed" else "released"
                    val result=client.reservation(if(expected=="sealed") "/slot/receipt" else "/slot/cancel",body,operation,request.getString("account"))
                    require(result.optString("state")==expected) { "服务尚未确认传回回执，请保留任务并重试" }
                    result
                }
                else -> error("未知原生存档服务请求")
            }
            operation.check()
            return envelope(data)
        } catch(error: Throwable) {
            return JSONObject().put("ok",false).put("status",if(error is ApiFailure) error.code else 400).put("error",error.message?.take(300) ?: "存档服务请求失败").toString()
        } finally {
            val completed=current
            if(id.isNotEmpty() && completed!=null) operations.finish(id,completed)
        }
    }
    private fun owned(path: String,mustExist: Boolean): File {
        val file=File(path)
        require(file.isAbsolute)
        val canonical=file.canonicalFile
        val roots=listOf(context.filesDir,context.cacheDir).flatMap { listOf(it.absoluteFile,it.canonicalFile) }.distinct()
        val trusted=roots.firstOrNull { file.absoluteFile.toPath().normalize().startsWith(it.toPath()) && canonical.toPath().startsWith(it.canonicalFile.toPath()) }
            ?: error("服务文件必须在本应用工作区内")
        var component=file.absoluteFile
        while(component!=trusted) { require(!java.nio.file.Files.isSymbolicLink(component.toPath())) { "服务工作区不能包含符号链接" }; component=component.parentFile ?: error("服务工作区路径无效") }
        if(mustExist) require(file.isFile && file.length() in 1..1024L*1024*1024) { "待处理文件无效" }
        return file
    }
    private fun envelope(data: JSONObject) = JSONObject().put("ok",true).put("status",200).put("data",data).toString()
}

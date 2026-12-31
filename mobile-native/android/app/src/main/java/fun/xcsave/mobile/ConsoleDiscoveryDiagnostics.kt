package `fun`.xcsave.mobile

import org.json.JSONArray
import org.json.JSONObject

/** Only network fields enter the user-requested report; account/session objects never do. */
object ConsoleDiscoveryDiagnostics {
    fun permissionDenied(source: JSONObject?): Boolean {
        val errors=source?.optJSONArray("errors") ?: return false
        for(index in 0 until minOf(errors.length(),24)) {
            val item=errors.optJSONObject(index) ?: continue
            if(item.optString("errno").uppercase() in setOf("EPERM","EACCES","1","13")) return true
            val message=item.optString("error").lowercase()
            if(message.contains("operation not permitted") || message.contains("permission denied")) return true
        }
        return false
    }
    fun copy(source: JSONObject?): JSONObject? {
        if(source==null) return null
        val out=JSONObject()
        for(key in listOf("target")) out.put(key,source.optString(key).take(128))
        for(key in listOf("localPort","remotePort","sendSuccess","sendFailed","received","parsed","rejected")) {
            if(source.has(key)) out.put(key,source.optLong(key))
        }
        out.put("routes",rows(source.optJSONArray("routes"),16,listOf("localAddress","broadcastAddress","interfaceName"),listOf("localPort","remotePort"),128))
        out.put("errors",rows(source.optJSONArray("errors"),24,listOf("stage","localAddress","destination","error","errno"),emptyList(),256))
        out.put("packetSamples",rows(source.optJSONArray("packetSamples"),8,listOf("source","reason","payload"),listOf("bytes"),512,booleanKeys=listOf("accepted")))
        return out
    }
    private fun rows(source: JSONArray?,limit: Int,strings: List<String>,numbers: List<String>,maxText: Int,booleanKeys: List<String> = emptyList()): JSONArray {
        val result=JSONArray()
        for(index in 0 until minOf(source?.length() ?: 0,limit)) {
            val item=source?.optJSONObject(index) ?: continue
            val clean=JSONObject()
            strings.forEach { if(item.has(it)) clean.put(it,if(it=="payload") utf8Prefix(item.optString(it),512) else item.optString(it).take(maxText)) }
            numbers.forEach { if(item.has(it)) clean.put(it,item.optLong(it)) }
            booleanKeys.forEach { if(item.has(it)) clean.put(it,item.optBoolean(it)) }
            result.put(clean)
        }
        return result
    }
    private fun utf8Prefix(value: String,maxBytes: Int): String {
        var end=minOf(value.length,maxBytes)
        while(end>0 && value.substring(0,end).toByteArray(Charsets.UTF_8).size>maxBytes) end--
        if(end>0 && end<value.length && Character.isHighSurrogate(value[end-1])) end--
        return value.substring(0,end)
    }
    fun boundedText(report: JSONObject,maxBytes: Int=32768): String {
        val result=JSONObject(report.toString())
        fun tooLarge()=result.toString(2).toByteArray(Charsets.UTF_8).size>maxBytes
        val backend=result.optJSONObject("discoveryDiagnostics")
        val native=result.optJSONObject("native")
        for(array in listOf(backend?.optJSONArray("packetSamples"),backend?.optJSONArray("errors"),native?.optJSONArray("available"))) {
            while(tooLarge() && array!=null && array.length()>0) { array.remove(array.length()-1); result.put("truncated",true) }
        }
        check(!tooLarge()) { "网络诊断超出大小限制" }
        return result.toString(2)
    }
}

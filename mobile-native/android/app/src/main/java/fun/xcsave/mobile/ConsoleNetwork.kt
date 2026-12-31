package `fun`.xcsave.mobile

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.Build
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

/** Selects a LAN and holds its radio leases before the native core creates sockets. */
class ConsoleNetwork(private val app: SaveApplication) {
    private val connectivity=app.getSystemService(ConnectivityManager::class.java)
    private val gate=Any()
    private data class Resources(val profile: ConsoleNetworkProfile,val wifi: WifiManager.WifiLock?,val multicast: WifiManager.MulticastLock?)
    private val leases=ConsoleLeaseRegistry<Resources>()
    @Volatile private var lastTarget=""
    @Volatile private var lastError=""
    @Volatile private var selected: ConsoleNetworkProfile?=null
    @Volatile private var nativeSnapshot=JSONObject()
    @Volatile private var lastLeaseState=JSONObject().put("active",false).put("wifiHeld",false).put("multicastHeld",false)

    @Suppress("DEPRECATION")
    fun refresh(target: String=lastTarget): ConsoleNetworkProfile? {
        val default=connectivity.activeNetwork
        val candidates=connectivity.allNetworks.mapNotNull { network ->
            val capabilities=connectivity.getNetworkCapabilities(network) ?: return@mapNotNull null
            val properties=connectivity.getLinkProperties(network) ?: return@mapNotNull null
            val vpn=capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
            val transport=when {
                vpn -> "vpn"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                else -> "other"
            }
            ConsoleNetworkProfile(java.lang.Long.toUnsignedString(network.networkHandle),properties.interfaceName.orEmpty(),transport,
                properties.linkAddresses.map { ConsoleLocalAddress(it.address.hostAddress.orEmpty(),it.prefixLength) }.filter(ConsoleNetworkPolicy::usable)
                    .sortedBy { if(ConsoleNetworkPolicy.literal(it.address)?.size==4) 0 else 1 },
                network==default,vpn,capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET),capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED))
        }
        val chosen=leases.current()?.resource?.profile ?: ConsoleNetworkPolicy.select(candidates,target)
        selected=chosen
        nativeSnapshot=JSONObject().put("selected",chosen?.let { profileJSON(it) } ?: JSONObject.NULL)
            .put("defaultNetwork",candidates.firstOrNull { it.isDefault }?.let { profileJSON(it) } ?: JSONObject.NULL)
            .put("available",JSONArray(candidates.take(8).map { profileJSON(it,8) }))
            .put("permissions",permissionJSON()).put("checkedAt",System.currentTimeMillis())
        return chosen
    }
    fun summary(): JSONObject=JSONObject(nativeSnapshot.toString()).put("lastError",lastError.take(512))
    fun currentToken(): String=leases.current()?.token.orEmpty()
    fun operationFor(token: String): String=leases.current()?.takeIf { it.token==token }?.operationId.orEmpty()
    fun isPreparing(token: String): Boolean=leases.current()?.let { it.token==token && it.operationId.isEmpty() }==true
    fun recordError(error: Throwable) { lastError=(error.javaClass.simpleName+": "+error.message.orEmpty()).take(512) }

    fun execute(op: String,args: JSONObject,target: String,cancelled: ()->Boolean): JSONObject = synchronized(gate) {
        val prior=NativeEngine.console("console.status")
        observe(prior)
        check(!prior.optBoolean("busy")) { "请先完成或取消当前主机操作" }
        check(!cancelled()) { "主机操作已取消" }
        val effectiveTarget=if(op=="console.discover") target else target.ifBlank { lastTarget }
        val chosen=refresh(effectiveTarget) ?: error("没有可用的 Wi-Fi 或以太网 IPv4 地址，请先连接 PS5 所在局域网")
        val token=UUID.randomUUID().toString()
        var wifi: WifiManager.WifiLock?=null
        var multicast: WifiManager.MulticastLock?=null
        try {
            if(chosen.transport=="wifi") {
                val manager=app.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
                @Suppress("DEPRECATION")
                val radio=manager.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF,"xcsave:console-lan")
                wifi=radio; radio.setReferenceCounted(false); radio.acquire()
                val multicastLock=manager.createMulticastLock("xcsave:console-discovery")
                multicast=multicastLock; multicastLock.setReferenceCounted(false); multicastLock.acquire()
                check(radio.isHeld && multicastLock.isHeld) { "无法取得 Wi-Fi 发现锁" }
            }
            leases.acquire(token,Resources(chosen,wifi,multicast))
            lastError=""; lastTarget=effectiveTarget
            ConsoleTaskService.ensure(app,leaseToken=token)
            check(!cancelled()) { "主机操作已取消" }
            val networkState=NativeEngine.console("console.network",JSONObject().put("androidNetworkHandle",chosen.handle).put("interfaceName",chosen.interfaceName)
                .put("localAddresses",JSONArray(chosen.addresses.map { JSONObject().put("address",it.address).put("prefixLength",it.prefixLength) })))
            app.consoleState=networkState
            if(op=="console.download" && networkState.optString("state")=="network_changed") error("本机网络已变化，请重新读取主机用户与游戏")
            check(!cancelled()) { "主机操作已取消" }
            val result=NativeEngine.console(op,args)
            leases.attach(token,result.optString("operationId"))
            app.consoleState=result
            if(cancelled()) cancel(token,result.optString("operationId")) else observe(result)
            app.consoleState
        } catch(error: Throwable) {
            recordError(error)
            val owned=leases.release(token)
            if(owned!=null) close(owned.resource) else {
                runCatching { if(multicast?.isHeld==true) multicast?.release() }
                runCatching { if(wifi?.isHeld==true) wifi?.release() }
            }
            throw error
        }
    }
    fun observe(status: JSONObject) {
        leases.completed(status.optString("operationId"),status.optBoolean("busy"))?.let { close(it.resource) }
    }
    fun cancel(token: String,operationId: String): JSONObject = synchronized(gate) {
        val owned=leases.current()?.takeIf { token.isNotEmpty() && it.token==token }
        try {
            val state=NativeEngine.console("console.status")
            val expected=owned?.operationId?.ifBlank { operationId } ?: operationId
            val result=if(state.optBoolean("busy") && expected.isNotEmpty() && state.optString("operationId")==expected) NativeEngine.console("console.cancel") else state
            app.consoleState=result
            result
        } finally { if(owned!=null) leases.release(token)?.let { close(it.resource) } }
    }
    private fun close(resources: Resources) {
        runCatching { if(resources.multicast?.isHeld==true) resources.multicast.release() }.onFailure(::recordError)
        runCatching { if(resources.wifi?.isHeld==true) resources.wifi.release() }.onFailure(::recordError)
        lastLeaseState=JSONObject().put("active",false).put("preparing",false)
            .put("wifiHeld",resources.wifi?.isHeld==true).put("multicastHeld",resources.multicast?.isHeld==true)
    }
    fun report(status: JSONObject): String {
        val native=summary()
        val lease=leases.current()
        native.put("lease",if(lease==null) JSONObject(lastLeaseState.toString()) else JSONObject().put("active",true).put("preparing",lease.operationId.isEmpty())
            .put("wifiHeld",lease.resource.wifi?.isHeld==true).put("multicastHeld",lease.resource.multicast?.isHeld==true))
        val report=JSONObject().put("schema",1).put("clientVersion",BuildConfig.VERSION_NAME).put("clientBuild",BuildConfig.VERSION_CODE)
            .put("androidSdk",Build.VERSION.SDK_INT).put("targetSdk",app.applicationInfo.targetSdkVersion).put("target",lastTarget.take(128))
            .put("lanRuntimePermissionRequired",app.applicationInfo.targetSdkVersion>=37 && Build.VERSION.SDK_INT>=37)
            .put("native",native).put("operation",JSONObject().put("state",status.optString("state").take(64)).put("busy",status.optBoolean("busy"))
                .put("message",status.optString("message").take(256)).put("error",status.optString("error").take(512)))
        ConsoleDiscoveryDiagnostics.copy(status.optJSONObject("discoveryDiagnostics"))?.let { report.put("discoveryDiagnostics",it) }
        return ConsoleDiscoveryDiagnostics.boundedText(report)
    }
    private fun permissionJSON(): JSONObject {
        val out=JSONObject()
        for(name in listOf("INTERNET","ACCESS_NETWORK_STATE","ACCESS_WIFI_STATE","CHANGE_WIFI_MULTICAST_STATE","NEARBY_WIFI_DEVICES","ACCESS_LOCAL_NETWORK","POST_NOTIFICATIONS")) {
            out.put(name,app.checkSelfPermission("android.permission.$name")==android.content.pm.PackageManager.PERMISSION_GRANTED)
        }
        return out
    }
    private fun profileJSON(profile: ConsoleNetworkProfile,addressLimit: Int=16): JSONObject=JSONObject()
        .put("androidNetworkHandle",profile.handle).put("interfaceName",profile.interfaceName.take(64)).put("transport",profile.transport)
        .put("default",profile.isDefault).put("vpn",profile.vpn).put("internet",profile.internet).put("validated",profile.validated)
        .put("localAddresses",JSONArray(profile.addresses.take(addressLimit).map { JSONObject().put("address",it.address.take(96)).put("prefixLength",it.prefixLength) }))
}

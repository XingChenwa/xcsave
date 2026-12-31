package `fun`.xcsave.mobile

import java.net.InetAddress

data class ConsoleLocalAddress(val address: String,val prefixLength: Int)

data class ConsoleNetworkProfile(
    val handle: String,
    val interfaceName: String,
    val transport: String,
    val addresses: List<ConsoleLocalAddress>,
    val isDefault: Boolean=false,
    val vpn: Boolean=false,
    val internet: Boolean=false,
    val validated: Boolean=false
)

/** Platform-independent selection. A working LAN does not need Internet validation. */
object ConsoleNetworkPolicy {
    fun literal(value: String): ByteArray? {
        val text=value.substringBefore('%')
        if(text.contains(':')) {
            if(!text.matches(Regex("^[0-9a-fA-F:.]+$"))) return null
            return runCatching { InetAddress.getByName(text).address }.getOrNull()?.takeIf { it.size==16 }
        }
        val pieces=text.split('.')
        if(pieces.size!=4) return null
        val numbers=pieces.map { if(!it.matches(Regex("^(0|[1-9][0-9]{0,2})$"))) return null else it.toInt().takeIf { n -> n<=255 } ?: return null }
        return ByteArray(4) { numbers[it].toByte() }
    }
    fun usable(address: ConsoleLocalAddress): Boolean {
        val bytes=literal(address.address) ?: return false
        if(address.prefixLength !in 0..bytes.size*8) return false
        val parsed=InetAddress.getByAddress(bytes)
        return !parsed.isAnyLocalAddress && !parsed.isLoopbackAddress && !parsed.isMulticastAddress && !bytes.all { it==(-1).toByte() }
    }
    fun contains(local: ConsoleLocalAddress,target: ByteArray): Boolean {
        val source=literal(local.address) ?: return false
        if(source.size!=target.size || local.prefixLength !in 0..source.size*8) return false
        val complete=local.prefixLength/8
        for(index in 0 until complete) if(source[index]!=target[index]) return false
        val rest=local.prefixLength%8
        if(rest==0) return true
        val mask=(0xff shl (8-rest)) and 0xff
        return (source[complete].toInt() and mask)==(target[complete].toInt() and mask)
    }
    fun select(candidates: List<ConsoleNetworkProfile>,target: String=""): ConsoleNetworkProfile? {
        val destination=literal(target.trim())
        return candidates.asSequence()
            .filter { !it.vpn && it.transport in setOf("wifi","ethernet") && it.addresses.any { address -> usable(address) && literal(address.address)?.size==4 } }
            .sortedWith(compareByDescending<ConsoleNetworkProfile> { profile ->
                if(destination==null) -1 else profile.addresses.filter { usable(it) && contains(it,destination) }.maxOfOrNull { it.prefixLength } ?: -1
            }.thenByDescending { it.isDefault }.thenBy { if(it.transport=="wifi") 0 else 1 }.thenBy { it.handle })
            .firstOrNull()
    }
}

/** Completion is conditional on the exact lease, so an older callback cannot release a new one. */
class ConsoleLeaseRegistry<T> {
    data class Lease<T>(val token: String,val resource: T,@Volatile var operationId: String="")
    private var active: Lease<T>?=null
    @Synchronized fun current(): Lease<T>?=active
    @Synchronized fun acquire(token: String,resource: T): Lease<T> {
        check(active==null) { "当前主机网络操作尚未结束" }
        return Lease(token,resource).also { active=it }
    }
    @Synchronized fun attach(token: String,operationId: String) {
        check(active?.token==token) { "主机操作已取消" }
        active!!.operationId=operationId
    }
    @Synchronized fun release(token: String): Lease<T>? {
        if(active?.token!=token) return null
        return active.also { active=null }
    }
    @Synchronized fun completed(operationId: String,busy: Boolean): Lease<T>? {
        val lease=active ?: return null
        if(busy || lease.operationId.isEmpty() || lease.operationId!=operationId) return null
        active=null
        return lease
    }
}

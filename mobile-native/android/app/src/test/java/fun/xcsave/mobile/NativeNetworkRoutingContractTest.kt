package `fun`.xcsave.mobile

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class NativeNetworkRoutingContractTest {
    private fun profile(handle: String,transport: String,address: String,prefix: Int,default: Boolean=false,vpn: Boolean=false)=
        ConsoleNetworkProfile(handle,if(transport=="wifi") "wlan0" else "eth0",transport,listOf(ConsoleLocalAddress(address,prefix)),default,vpn)

    @Test fun lanWithoutInternetWinsOverCellularAndVPNDefault() {
        val wifi=profile("300","wifi","192.168.4.2",24)
        val cellular=profile("100","cellular","10.1.0.4",8,true)
        val vpn=profile("200","wifi","192.168.4.3",24,true,true)
        assertEquals(wifi,ConsoleNetworkPolicy.select(listOf(cellular,vpn,wifi)))
        assertFalse(wifi.internet); assertFalse(wifi.validated)
    }
    @Test fun targetUsesLongestMatchingLANPrefixInsteadOfDefaultNetwork() {
        val wifi=profile("300","wifi","192.168.1.2",16,true)
        val ethernet=profile("400","ethernet","192.168.20.2",24)
        assertEquals(ethernet,ConsoleNetworkPolicy.select(listOf(wifi,ethernet),"192.168.20.9"))
        assertEquals(wifi,ConsoleNetworkPolicy.select(listOf(wifi,ethernet),"192.168.80.9"))
    }
    @Test fun invalidAndIPv6OnlyInterfacesCannotPretendToBePS5IPv4LAN() {
        val loopback=profile("1","wifi","127.0.0.1",8)
        val malformed=profile("2","wifi","192.168.0.2",99)
        val onlyV6=profile("3","wifi","fe80::12%wlan0",64)
        assertNull(ConsoleNetworkPolicy.select(listOf(loopback,malformed,onlyV6)))
        assertNull(ConsoleNetworkPolicy.literal("host.example"))
        assertNull(ConsoleNetworkPolicy.literal("192.168.0.999"))
    }
    @Test fun scopedIPv6AndPartialIPv4PrefixesRetainExactNetworkMeaning() {
        assertTrue(ConsoleNetworkPolicy.contains(ConsoleLocalAddress("fe80::1234%wlan0",64),ConsoleNetworkPolicy.literal("fe80::beef")!!))
        assertTrue(ConsoleNetworkPolicy.contains(ConsoleLocalAddress("10.20.16.2",20),ConsoleNetworkPolicy.literal("10.20.31.255")!!))
        assertFalse(ConsoleNetworkPolicy.contains(ConsoleLocalAddress("10.20.16.2",20),ConsoleNetworkPolicy.literal("10.20.32.1")!!))
        assertFalse(ConsoleNetworkPolicy.contains(ConsoleLocalAddress("10.20.16.2",20),ConsoleNetworkPolicy.literal("fe80::beef")!!))
    }
    @Test fun lateCompletionAndReleaseFromPreviousOperationCannotReleaseNewLease() {
        val leases=ConsoleLeaseRegistry<String>()
        leases.acquire("old","old-lock"); leases.attach("old","operation-a")
        assertEquals("old-lock",leases.completed("operation-a",false)?.resource)
        leases.acquire("new","new-lock"); leases.attach("new","operation-b")
        assertNull(leases.release("old")); assertNull(leases.completed("operation-a",false))
        assertNull(leases.completed("operation-b",true))
        assertEquals("new-lock",leases.current()?.resource)
        assertThrows(IllegalStateException::class.java) { leases.attach("old","operation-a") }
        assertEquals("new-lock",leases.release("new")?.resource)
        assertNull(leases.current())
    }
    @Test fun preparingLeaseIsNotReleasedByIdleSnapshotBeforeOperationIsAssigned() {
        val leases=ConsoleLeaseRegistry<String>()
        leases.acquire("preparing","radio")
        assertNull(leases.completed("previous-operation",false))
        assertThrows(IllegalStateException::class.java) { leases.acquire("racing","another-radio") }
        assertEquals("preparing",leases.current()?.token)
    }
    @Test fun diagnosticsPreserveRealErrorsAndCountersWithoutCopyingCredentials() {
        val errors=JSONArray(); repeat(30) { errors.put(JSONObject().put("stage","send").put("errno","EPERM").put("error","denied".repeat(100)).put("token","never-copy")) }
        val source=JSONObject().put("sendSuccess",0).put("sendFailed",7).put("received",2).put("parsed",0).put("errors",errors).put("Authorization","Bearer secret")
        val copied=ConsoleDiscoveryDiagnostics.copy(source)!!
        assertEquals(7,copied.getInt("sendFailed")); assertEquals(2,copied.getInt("received"))
        assertEquals(24,copied.getJSONArray("errors").length())
        assertEquals("EPERM",copied.getJSONArray("errors").getJSONObject(0).getString("errno"))
        assertTrue(ConsoleDiscoveryDiagnostics.permissionDenied(copied))
        assertTrue(ConsoleDiscoveryDiagnostics.permissionDenied(JSONObject().put("errors",JSONArray().put(JSONObject().put("errno",13)))))
        assertFalse(ConsoleDiscoveryDiagnostics.permissionDenied(JSONObject().put("packetSamples",JSONArray().put(JSONObject().put("payload","EPERM")))))
        assertTrue(copied.getJSONArray("errors").getJSONObject(0).getString("error").length<=256)
        assertFalse(copied.toString().contains("never-copy")); assertFalse(copied.toString().contains("Bearer"))
        assertNull(ConsoleDiscoveryDiagnostics.copy(null))
    }
    @Test fun unicodeDiagnosticClipboardIsBoundedValidJSONAndKeepsFailureTotals() {
        val samples=JSONArray(); repeat(8) { samples.put(JSONObject().put("payload","故障".repeat(500)).put("source","192.168.1.3")) }
        val available=JSONArray(); repeat(8) { available.put(JSONObject().put("description","网".repeat(4000))) }
        val report=JSONObject().put("native",JSONObject().put("available",available))
            .put("discoveryDiagnostics",ConsoleDiscoveryDiagnostics.copy(JSONObject().put("sendFailed",11).put("packetSamples",samples)))
        assertTrue(report.getJSONObject("discoveryDiagnostics").getJSONArray("packetSamples").getJSONObject(0).getString("payload").toByteArray(Charsets.UTF_8).size<=512)
        val text=ConsoleDiscoveryDiagnostics.boundedText(report)
        assertTrue(text.toByteArray(Charsets.UTF_8).size<=32768)
        val parsed=JSONObject(text)
        assertEquals(11,parsed.getJSONObject("discoveryDiagnostics").getInt("sendFailed"))
        assertTrue(parsed.getBoolean("truncated"))
    }
}

package `fun`.xcsave.mobile

import org.json.JSONObject
import org.junit.After
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import java.io.File
import java.security.MessageDigest
import java.nio.file.Files

class NativeNetworkContractTest {
    class MemoryStore : SecretStore {
        val data=mutableMapOf<String,String>()
        var refuseWrite=false
        override fun read(name: String)=data[name]
        override fun write(name: String,value: String) { check(!refuseWrite) { "Injected secure-storage failure" }; data[name]=value }
        override fun remove(name: String) { data.remove(name) }
    }
    private lateinit var fixture: JSONObject
    @Before fun configure() {
        val path=System.getenv("XCSAVE_NATIVE_MOCK_CONFIG")
        assumeTrue("Run build-tools/test-native-http.py to enable isolated native HTTP integration",!path.isNullOrBlank())
        fixture=JSONObject(File(path!!).readText())
        check(fixture.getBoolean("testOnly"))
        NativeHttp.configureForTests(fixture.getString("hub").removeSuffix("/v2"),fixture.getString("saveNexus"),fixture.getString("saveNexusCDN"))
    }
    @After fun reset() { NativeHttp.resetTestOrigins() }
    @Test fun actualKotlinLoginSessionsDownloadsAndCDNMatchSharedContract() {
        val store=MemoryStore(); val client=AccountClient(store)
        val credentials=fixture.getJSONObject("testAccount")
        val email=credentials.getString("email"); val password=credentials.getString("password")
        client.login(email,password)
        assertNotNull(client.session)
        assertFalse(store.data.getValue("account").contains(password))
        client.refresh()
        assertEquals(email,client.session!!.user.getString("email"))
        val shares=client.community(); assertTrue(shares.length()>0)
        val share=shares.getJSONObject(0)
        val folder=Files.createTempDirectory("native-http-contract-").toFile()
        try {
            val downloaded=downloadToTemporary(NativeHttp.API+"/saves/"+share.getString("id")+"/download",folder,Operation(),token=client.session!!.token)
            assertEquals(share.getLong("size"),downloaded.length())
            assertEquals(share.getString("digest"),MessageDigest.getInstance("SHA-256").digest(downloaded.readBytes()).joinToString(""){"%02x".format(it)})
            downloaded.delete()
            client.logout(); assertNull(client.session); assertFalse(store.data.containsKey("account"))
            val code=client.code(email,"login")
            client.accept(client.call("/auth/email/verify","POST",JSONObject().put("challengeId",code.getString("challengeId")).put("code",fixture.getString("testEmailCode")).put("purpose","login").put("name","").put("acceptedTerms",false)))
            assertNotNull(client.session)
            val nexus=SaveNexusClient(store)
            nexus.start(); nexus.pending!!.next=0; assertFalse(nexus.poll()); nexus.pending!!.next=0; assertTrue(nexus.poll())
            assertEquals("fixture-user",nexus.identity())
            val input=File(folder,"opaque-sample.bin").apply { writeBytes(ByteArray(400000) { (it%251).toByte() }) }
            val operation=Operation()
            val job=nexus.upload(input,input.name,operation,onProgress={ _,_,_ -> })
            assertTrue(job.matches(Regex("^[a-f0-9]{32}$")))
            nexus.waitForJob(job,operation)
            val result=nexus.downloadResult(job,folder,operation,onProgress={ _,_ -> })
            assertTrue(result.length()>0)
            val stats=JSONObject(NativeHttp.json(NativeHttp.NEXUS+"/_test/stats"))
            assertEquals(0,stats.getInt("credentialViolations"))
            assertTrue(stats.getJSONObject("requests").keys().asSequence().any { it.startsWith("cdn POST /_sgx/u/") })
            assertTrue(stats.getJSONObject("requests").keys().asSequence().any { it.startsWith("cdn GET /_sgx/r/") })
            // Invalidate only the service's server grant. A subsequent 401 must
            // remove that native grant while retaining the separate hub login.
            NativeHttp.json(NativeHttp.NEXUS+"/logout","POST",JSONObject(),token=nexus.token)
            assertThrows(ApiFailure::class.java) { nexus.job(job,operation) }
            assertFalse(nexus.signedIn()); assertFalse(store.data.containsKey("savenexus")); assertNotNull(client.session)
            client.logout()
        } finally { folder.listFiles().orEmpty().filter { it.isFile }.forEach { it.delete() }; folder.delete() }
    }
    @Test fun secureStoreFailureRevokesNewGrantAndCredentialsNeverReachOtherOrigins() {
        val store=MemoryStore().apply { refuseWrite=true }
        val account=AccountClient(store)
        val credentials=fixture.getJSONObject("testAccount")
        assertThrows(IllegalStateException::class.java) { account.login(credentials.getString("email"),credentials.getString("password")) }
        assertNull(account.session)
        assertThrows(ApiFailure::class.java) { NativeHttp.json(NativeHttp.API+"/auth/me",token="H".repeat(43)) }
        assertThrows(IllegalArgumentException::class.java) { NativeHttp.open(NativeHttp.CDN+"/_test/stats",token="H".repeat(43)) }
        assertThrows(IllegalArgumentException::class.java) { NativeHttp.open(NativeHttp.API+"/saves",workerKey="N".repeat(48)) }
        assertThrows(IllegalArgumentException::class.java) { NativeHttp.open("https://untrusted.invalid/file") }
        val stats=JSONObject(NativeHttp.json(NativeHttp.API.removeSuffix("/v2")+"/_test/stats"))
        assertEquals(0,stats.getInt("credentialViolations"))
    }
}

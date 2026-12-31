package `fun`.xcsave.mobile

import android.app.Application
import java.util.concurrent.Executors

class SaveApplication : Application() {
    lateinit var documents: DocumentStore; private set
    lateinit var account: AccountClient; private set
    lateinit var service: SaveNexusClient; private set
    lateinit var nativeService: NativeSaveService; private set
    lateinit var consoleNetwork: ConsoleNetwork; private set
    val worker = Executors.newFixedThreadPool(3)
    @Volatile var activeEditor: org.json.JSONObject?=null
    @Volatile var consoleState=org.json.JSONObject()
    @Volatile var consoleConfigured=false
    @Volatile var consoleConfiguring=false
    override fun onCreate() {
        super.onCreate()
        val vault = SecureVault(this)
        documents = DocumentStore(this)
        account = AccountClient(vault)
        service = SaveNexusClient(vault)
        nativeService=NativeSaveService(this,service)
        NativeEngine.install(this,nativeService::execute)
        consoleNetwork=ConsoleNetwork(this)
    }
}

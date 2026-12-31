package `fun`.xcsave.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.IBinder
import android.os.PowerManager
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/** Keeps an explicitly started console transfer alive when the Activity pauses. */
class ConsoleTaskService : Service() {
    private val worker=Executors.newSingleThreadScheduledExecutor()
    private var wake: PowerManager.WakeLock?=null
    private var cancelled=false
    @Volatile private var completedNormally=false
    @Volatile private var latestStartId=0
    @Volatile private var activeLease=""
    @Volatile private var activeOperation=""
    override fun onCreate() {
        super.onCreate()
        val app=application as SaveApplication
        activeLease=app.consoleNetwork.currentToken()
        activeOperation=app.consoleNetwork.operationFor(activeLease)
        val manager=getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL,"主机存档传输",NotificationManager.IMPORTANCE_LOW))
        startForeground(ID,notification("正在处理你启动的主机存档任务"))
        wake=getSystemService(PowerManager::class.java).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK,"xcsave:console-transfer").apply { setReferenceCounted(false); acquire(30*60*1000L) }
        worker.scheduleWithFixedDelay({
            val app=application as SaveApplication
            val result=runCatching { NativeEngine.console("console.status") }
            val state=result.getOrNull()
            if(state==null) {
                result.exceptionOrNull()?.let { app.consoleNetwork.recordError(it) }
                runCatching { app.consoleNetwork.cancel(activeLease,activeOperation) }
                completedNormally=true
                if(!stopSelfResult(latestStartId)) completedNormally=false
                return@scheduleWithFixedDelay
            }
            app.consoleState=state; app.consoleNetwork.observe(state)
            if(activeLease.isNotEmpty()) app.consoleNetwork.operationFor(activeLease).takeIf { it.isNotEmpty() }?.let { activeOperation=it }
            val preparing=app.consoleNetwork.isPreparing(activeLease)
            if(!state.optBoolean("busy") && !preparing && latestStartId>0) {
                completedNormally=true
                if(!stopSelfResult(latestStartId)) completedNormally=false
            }
            else manager.notify(ID,notification(if(cancelled) "正在取消并保存已完成的本地数据" else if(preparing) "正在准备本机局域网连接" else state.optString("message","正在处理主机存档")))
        },1,1,TimeUnit.SECONDS)
    }
    override fun onStartCommand(intent: Intent?,flags: Int,startId: Int): Int {
        latestStartId=startId
        if(intent?.action==CANCEL) {
            val lease=intent.getStringExtra(LEASE).orEmpty()
            val operation=intent.getStringExtra(OPERATION).orEmpty()
            if((lease.isNotEmpty() && lease==activeLease) || (operation.isNotEmpty() && operation==activeOperation)) cancelled=true
            worker.execute { runCatching { (application as SaveApplication).consoleNetwork.cancel(lease,operation) } }
        } else {
            completedNormally=false; cancelled=false
            activeLease=intent?.getStringExtra(LEASE).orEmpty()
            activeOperation=intent?.getStringExtra(OPERATION).orEmpty()
        }
        getSystemService(NotificationManager::class.java).notify(ID,notification(if((application as SaveApplication).consoleNetwork.isPreparing(activeLease)) "正在准备本机局域网连接" else "正在处理你启动的主机任务"))
        return START_NOT_STICKY
    }
    override fun onBind(intent: Intent?): IBinder?=null
    override fun onTimeout(startId: Int,fgsType: Int) { val lease=activeLease; val operation=activeOperation; worker.execute { runCatching { (application as SaveApplication).consoleNetwork.cancel(lease,operation) }; stopSelfResult(startId) } }
    override fun onDestroy() {
        worker.shutdownNow()
        if(!completedNormally && !cancelled) {
            val app=application as SaveApplication
            val lease=activeLease; val expected=activeOperation
            app.worker.execute {
                runCatching { app.consoleNetwork.cancel(lease,expected) }
            }
        }
        runCatching { if(wake?.isHeld==true) wake?.release() }
        super.onDestroy()
    }
    private fun notification(message: String): Notification {
        val open=Intent(this,MainActivity::class.java).putExtra("openDevices",true)
        val content=PendingIntent.getActivity(this,0,open,PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val stop=PendingIntent.getService(this,1,Intent(this,ConsoleTaskService::class.java).setAction(CANCEL)
            .setData(Uri.parse("xcsave-console://cancel/"+Uri.encode(activeLease.ifBlank { activeOperation })))
            .putExtra(LEASE,activeLease).putExtra(OPERATION,activeOperation),PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this,CHANNEL).setSmallIcon(R.drawable.ic_notification).setContentTitle("xcsave · 主机存档")
            .setContentText(message.take(100)).setContentIntent(content).setOngoing(true).setOnlyAlertOnce(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE).addAction(Notification.Action.Builder(null,"取消任务",stop).build()).build()
    }
    companion object {
        const val CHANNEL="xcsave-console-transfer"
        const val ID=5519
        const val CANCEL="fun.xcsave.console.CANCEL"
        private const val LEASE="consoleLease"
        private const val OPERATION="consoleOperation"
        fun ensure(context: Context,operationId: String="",leaseToken: String="") { context.startForegroundService(Intent(context,ConsoleTaskService::class.java).putExtra(LEASE,leaseToken).putExtra(OPERATION,operationId)) }
    }
}

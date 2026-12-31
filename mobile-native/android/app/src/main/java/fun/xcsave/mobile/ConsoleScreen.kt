package `fun`.xcsave.mobile

import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.widget.LinearLayout
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean

/** Native device workflow. All completion states come from the protocol core. */
class ConsoleScreen(private val activity: MainActivity,private val ui: NativeDesign,private val redraw: ()->Unit) {
    private val app get()=activity.application as SaveApplication
    private val handler=Handler(Looper.getMainLooper())
    private var visible=false
    private var configured=false
    private var polling=false
    private var selection: JSONObject?=null
    private var selectedUser=""
    private var selectedGame=""
    private var tickCount=0
    private var lastSignature=""
    private var submitting=false
    private var requestCancelled=AtomicBoolean(false)
    private var networkRefreshed=false
    private var snapshot: JSONObject
        get()=app.consoleState
        set(value) { app.consoleState=value }
    fun pause() { visible=false; handler.removeCallbacksAndMessages(null) }
    fun resume() { visible=true; schedule() }
    fun render(parent: LinearLayout) {
        visible=true
        ui.label(parent,"连接你的主机",29,ui.foreground,true); ui.space(parent,8)
        ui.label(parent,"发现 → 配对 → 读取 → 编辑 → 确认传回",13,ui.muted); ui.space(parent,8)
        ui.label(parent,"手机服务监听 · 控制 $LOCAL_CONTROL_PORT / 数据 $LOCAL_DATA_PORT / 发现 $LOCAL_DISCOVERY_PORT",12,ui.muted); ui.space(parent,22)
        if(!app.consoleConfigured && !app.consoleConfiguring) {
            app.consoleConfiguring=true
            app.worker.execute {
                val result=runCatching {
                    // Local listeners are independent of the PS5 target ports in Console/Backup.
                    NativeEngine.console("console.configure",JSONObject()
                        .put("dataDir",File(activity.filesDir,"native-console").canonicalPath)
                        .put("localControlPort",LOCAL_CONTROL_PORT)
                        .put("localDataPort",LOCAL_DATA_PORT)
                        .put("localDiscoveryPort",LOCAL_DISCOVERY_PORT))
                }
                result.onSuccess { snapshot=it; app.consoleConfigured=true }
                app.consoleConfiguring=false
                activity.runOnUiThread {
                    if(activity.isDestroyed) return@runOnUiThread
                    result.onSuccess { redraw(); schedule() }.onFailure { activity.showError(it) }
                }
            }
        }
        renderNetwork(parent)
        if(!app.service.signedIn()) ui.card(parent,ui.tint) { card ->
            ui.label(card,"先连接存档服务",18,ui.foreground,true)
            ui.label(card,"PS5 安全连接及存档处理需要你授权的 SaveNexus(CN) 服务。",13,ui.muted)
            ui.button(card,"连接 SaveNexus(CN)",true) { activity.openSaveService() }
        }
        if(snapshot.optBoolean("busy") || submitting) {
            renderProgress(parent)
            ui.button(parent,"取消当前主机操作") { command("console.cancel") }
        } else {
            val message=snapshot.optString("message")
            if(message.isNotBlank()) ui.card(parent,ui.tint) { card -> ui.label(card,message,15,ui.foreground,true) }
            val error=snapshot.optString("error")
            if(error.isNotBlank()) ui.card(parent) { card -> ui.label(card,error,14,ui.muted); ui.label(card,"原始备份保留；可检查网络和主机状态后重试。",12,ui.muted) }
        }
        val busy=snapshot.optBoolean("busy") || submitting || !app.consoleConfigured || app.consoleConfiguring
        ui.card(parent) { card ->
            ui.label(card,"发现 PS5",19,ui.foreground,true)
            ui.label(card,"手机和主机连接同一局域网，在主机开启数据传输。",13,ui.muted)
            ui.button(card,"搜索附近主机",true) { command("console.discover",JSONObject().put("timeoutMs",4000)) }.isEnabled=!busy
            val address=ui.field(card,"或输入主机 IPv4 地址")
            ui.button(card,"查找指定地址") { command("console.discover",JSONObject().put("target",address.text.toString().trim()).put("timeoutMs",4000)) }.isEnabled=!busy
        }
        val consoles=snapshot.optJSONArray("consoles") ?: JSONArray()
        for(i in 0 until consoles.length()) {
            val console=consoles.getJSONObject(i)
            ui.card(parent) { card ->
                ui.label(card,console.optString("name","PlayStation 5"),19,ui.foreground,true)
                ui.label(card,console.optString("host")+" · "+console.optString("firmware"),12,ui.muted)
                ui.button(card,"配对这台主机") {
                    selection=console
                    AlertDialog.Builder(activity).setTitle("准备配对").setMessage("开始后请在 5 分钟内，在这台 PS5 的数据传输列表中选择 xcsave。配对期间保持手机前台与 Wi-Fi 连接；超过等待时间可取消后重试。").setNegativeButton("取消",null).setPositiveButton("开始配对") { _,_ -> command("console.pair",console) }.show()
                }.isEnabled=!busy && app.service.signedIn()
                ui.button(card,"读取用户与游戏",true) { selection=console; selectedUser=""; selectedGame=""; command("console.catalog",console) }.isEnabled=!busy && app.service.signedIn()
            }
        }
        val users=snapshot.optJSONArray("users") ?: JSONArray()
        val entries=snapshot.optJSONArray("entries") ?: JSONArray()
        if(users.length()>0) {
            ui.label(parent,"选择主机用户",19,ui.foreground,true); ui.space(parent,12)
            for(i in 0 until users.length()) {
                val user=users.getJSONObject(i)
                ui.card(parent,if(selectedUser==user.optString("id")) ui.tint else ui.surface) { card ->
                    ui.label(card,user.optString("name","主机用户"),17,ui.foreground,true)
                    ui.label(card,user.optString("id"),12,ui.muted)
                    ui.button(card,if(selectedUser==user.optString("id")) "已选择" else "选择此用户") { selectedUser=user.getString("id"); selectedGame=""; redraw() }.isEnabled=!busy
                }
            }
        }
        if(selectedUser.isNotEmpty()) {
            val games=linkedMapOf<String,MutableList<JSONObject>>()
            for(i in 0 until entries.length()) { val entry=entries.getJSONObject(i); if(entry.optString("owner")==selectedUser) games.getOrPut(entry.getString("titleId")) { mutableListOf() }.add(entry) }
            ui.label(parent,"选择游戏与存档",19,ui.foreground,true); ui.space(parent,12)
            if(games.isEmpty()) ui.label(parent,"此用户没有可读取的 PS5 游戏存档。",14,ui.muted)
            for((titleId,images) in games) ui.card(parent) { card ->
                ui.label(card,images.first().optString("title").ifBlank { titleId },18,ui.foreground,true)
                ui.label(card,"$titleId · ${images.size} 个目录 · ${MainActivity.pretty(images.sumOf { it.optLong("size") })}",12,ui.muted)
                ui.button(card,"下载此游戏的工作副本",true) {
                    selectedGame=titleId
                    AlertDialog.Builder(activity).setTitle("下载并准备工作副本？").setMessage("将从 PS5 读取所选游戏，再通过你授权的 SaveNexus(CN) 服务处理。原主机存档不会因下载改变。").setNegativeButton("取消",null).setPositiveButton("开始下载") { _,_ ->
                        command("console.download",JSONObject().put("owner",selectedUser).put("titleId",titleId).put("entryIds",JSONArray(images.map { it.getLong("id") })))
                    }.show()
                }.isEnabled=!busy && app.service.signedIn()
            }
        }
        val backups=snapshot.optJSONArray("backups") ?: JSONArray()
        ui.label(parent,"本机主机备份",20,ui.foreground,true); ui.space(parent,12)
        ui.button(parent,"刷新备份列表") { command("console.backups") }.isEnabled=!busy
        for(i in 0 until backups.length()) backup(parent,backups.getJSONObject(i),busy)
        if((0 until backups.length()).any { backups.getJSONObject(it).optBoolean("pendingReceipt") }) ui.button(parent,"重试待处理的服务回执") { command("console.retryReceipts") }.isEnabled=!busy && app.service.signedIn()
        if(backups.length()==0) ui.label(parent,"下载完成后，原始备份与可编辑副本会保存在这里。",14,ui.muted)
        ui.card(parent) { card ->
            ui.label(card,"旧版主机备份",18,ui.foreground,true)
            ui.label(card,"只读查找旧客户端资料并导出完整 ZIP，不移动原件，也不把旧包直接当成可传回副本。",13,ui.muted)
            ui.button(card,"查看旧版主机备份") { legacyBackups() }.isEnabled=!busy
        }
        if(snapshot.optString("state")=="legacy_exported" && snapshot.optString("exportPath").isNotBlank()) {
            ui.card(parent,ui.tint) { card ->
                ui.label(card,"旧版备份 ZIP 已准备好",19,ui.foreground,true)
                ui.label(card,snapshot.optString("exportName","主机备份.zip"),13,ui.muted)
                ui.button(card,"系统分享 ZIP",true) { activity.shareCoreExport(snapshot.getString("exportPath"),snapshot.optString("exportName","主机备份.zip")) }
                ui.button(card,"导出到文件") { activity.saveCoreExport(snapshot.getString("exportPath"),snapshot.optString("exportName","主机备份.zip")) }
            }
        }
        val preview=snapshot.optJSONObject("preview")
        if(preview!=null) preview(parent,preview,busy)
        schedule()
    }
    private fun renderProgress(parent: LinearLayout) {
        ui.card(parent,ui.tint) { card ->
            ui.label(card,if(submitting) "正在准备主机网络操作" else snapshot.optString("message","正在与主机通信"),18,ui.foreground,true)
            val progress=snapshot.optJSONObject("progress") ?: JSONObject()
            val cloud=app.nativeService.progress.takeIf { it.optString("operationId")==snapshot.optString("operationId") } ?: JSONObject()
            val phase=cloud.optString("phase").ifBlank { progress.optString("phase") }
            val done=if(cloud.optLong("bytesTotal")>0) cloud.optLong("bytesDone") else progress.optLong("bytesDone")
            val total=if(cloud.optLong("bytesTotal")>0) cloud.optLong("bytesTotal") else progress.optLong("bytesTotal")
            if(phase.isNotBlank()) ui.label(card,phase,13,ui.muted)
            val bar=android.widget.ProgressBar(activity,null,android.R.attr.progressBarStyleHorizontal)
            bar.isIndeterminate=total<=0; if(total>0) bar.progress=(done*100/total).toInt().coerceIn(0,100)
            card.addView(bar,LinearLayout.LayoutParams(-1,ui.dp(8)).apply { topMargin=ui.dp(12) })
            if(total>0) ui.label(card,"${MainActivity.pretty(done)} / ${MainActivity.pretty(total)}",12,ui.muted)
            ui.label(card,"请保持应用前台；取消后将保留已经完整保存的本地备份。",12,ui.muted)
        }
    }
    private fun backup(parent: LinearLayout,item: JSONObject,busy: Boolean) {
        ui.card(parent) { card ->
            val title=item.optString("title").ifBlank { item.optString("titleId") }
            ui.label(card,title,18,ui.foreground,true)
            ui.label(card,"${item.optString("owner")} · ${SimpleDateFormat("MM-dd HH:mm",Locale.CHINA).format(Date(item.optLong("createdAt")*1000))}",12,ui.muted)
            ui.label(card,"${item.optInt("images")} 个镜像 · ${MainActivity.pretty(item.optLong("bytes"))}",12,ui.muted)
            if(item.optBoolean("pendingReceipt")) ui.label(card,"有待确认的服务回执，将在传回流程中继续核对。",13,ui.accent,true)
            if(item.optBoolean("pendingReceipt")) ui.button(card,"明确放弃尚未确认的服务预占") {
                AlertDialog.Builder(activity).setTitle("放弃未确认的预占？").setMessage("仅取消 SaveNexus(CN) 中尚未确认的预占，不会撤回 PS5 已收到的数据。已被主机确认的记录将拒绝此操作，并要求重试回执。").setNegativeButton("保留",null).setPositiveButton("确认放弃") { _,_ -> command("console.abandonReturn",JSONObject().put("backupId",item.getString("id"))) }.show()
            }.isEnabled=!busy && app.service.signedIn()
            ui.button(card,"打开原生编辑器",true) { activity.openConsoleBackup(item) }.isEnabled=!busy
            ui.button(card,"预览修改并准备传回") {
                if(app.activeEditor!=null) { activity.toast("请先保存并关闭当前编辑器，再生成传回预览"); return@button }
                command("console.preview",JSONObject().put("backupId",item.getString("id")))
            }.isEnabled=!busy && app.service.signedIn()
        }
    }
    private fun preview(parent: LinearLayout,item: JSONObject,busy: Boolean) {
        ui.card(parent,ui.tint) { card ->
            ui.label(card,"传回前确认",21,ui.foreground,true)
            val changes=item.optJSONArray("changedImages") ?: JSONArray()
            for(i in 0 until changes.length()) { val image=changes.getJSONObject(i); ui.label(card,image.optString("name")+" · "+MainActivity.pretty(image.optLong("beforeSize"))+" → "+MainActivity.pretty(image.optLong("size")),13,ui.muted) }
            ui.label(card,"${item.optInt("files")} 个文件 · ${MainActivity.pretty(item.optLong("bytes"))}",14,ui.foreground,true)
            ui.label(card,"只在 PS5 确认接收成功后，才会完成服务回执。预览过期或文件变化后必须重新确认。",12,ui.muted)
            ui.button(card,"确认将这些修改传回 PS5",true) {
                if(app.activeEditor!=null) { activity.toast("请先关闭编辑会话"); return@button }
                AlertDialog.Builder(activity).setTitle("确认传回主机？").setMessage("即将把预览中的 ${changes.length()} 个已修改镜像传回原 PS5 用户。请再次核对游戏与主机，并保留原备份。出现等待主机提示后，请在 5 分钟内在 PS5 选择 xcsave；超过等待时间可取消后重试。").setNegativeButton("取消",null).setPositiveButton("确认传回") { _,_ -> command("console.return",JSONObject().put("backupId",item.getString("backupId")).put("confirmationToken",item.getString("confirmationToken"))) }.show()
            }.isEnabled=!busy && item.optLong("expiresAt")>System.currentTimeMillis()/1000
        }
    }
    private fun command(op: String,args: JSONObject=JSONObject()) {
        if(op=="console.cancel") {
            requestCancelled.set(true)
            val token=app.consoleNetwork.currentToken(); val operationId=snapshot.optString("operationId")
            app.worker.execute {
                val result=runCatching { app.consoleNetwork.cancel(token,operationId) }
                activity.runOnUiThread { if(!activity.isDestroyed) { result.onSuccess { snapshot=it; redraw(); schedule() }.onFailure { activity.showError(it) } } }
            }
            return
        }
        fun start() {
            if(submitting || activity.isRunningOperation()) { activity.toast("请先完成或取消当前操作"); return }
            val networkOperation=op in NETWORK_OPERATIONS
            val cancellation=AtomicBoolean(false); requestCancelled=cancellation
            submitting=true; redraw()
            activity.run("处理主机请求",{
                try {
                    if(networkOperation) app.consoleNetwork.execute(op,args,networkTarget(op,args)) { cancellation.get() }
                    else NativeEngine.console(op,args)
                } catch(error: Throwable) { if(networkOperation) app.consoleNetwork.recordError(error); throw error }
                finally { activity.runOnUiThread { if(requestCancelled===cancellation) { submitting=false; if(!activity.isDestroyed) redraw() } } }
            }) { data ->
                snapshot=data; lastSignature=""
                app.consoleNetwork.observe(data)
                if(data.optBoolean("busy") && !networkOperation) runCatching { ConsoleTaskService.ensure(activity,operationId=data.optString("operationId")) }.onFailure { activity.showError(it) }
                redraw(); schedule()
            }
        }
        if(op in NETWORK_OPERATIONS) activity.ensureConsolePermissions { start() } else start()
    }
    private fun networkTarget(op: String,args: JSONObject): String = when(op) {
        "console.discover" -> args.optString("target")
        "console.pair","console.catalog" -> args.optString("host")
        "console.return" -> snapshot.optJSONArray("backups")?.let { items -> (0 until items.length()).mapNotNull { items.optJSONObject(it) }.firstOrNull { it.optString("id")==args.optString("backupId") }?.optJSONObject("console")?.optString("host") }.orEmpty()
        else -> selection?.optString("host").orEmpty()
    }
    private fun renderNetwork(parent: LinearLayout) {
        if(!networkRefreshed) {
            networkRefreshed=true
            app.worker.execute {
                runCatching { app.consoleNetwork.refresh() }.onFailure { app.consoleNetwork.recordError(it) }
                activity.runOnUiThread { if(visible && !activity.isDestroyed) redraw() }
            }
        }
        val native=app.consoleNetwork.summary()
        val selected=native.optJSONObject("selected")
        val diagnostic=snapshot.optJSONObject("discoveryDiagnostics")
        ui.card(parent) { card ->
            ui.label(card,"手机局域网",18,ui.foreground,true)
            if(selected==null) ui.label(card,"尚未找到可用的 Wi-Fi 或以太网 IPv4 地址",13,ui.muted)
            else {
                val kind=if(selected.optString("transport")=="ethernet") "以太网" else "Wi-Fi"
                ui.label(card,"$kind · ${selected.optString("interfaceName")}",14,ui.foreground,true)
                val addresses=selected.optJSONArray("localAddresses") ?: JSONArray()
                for(index in 0 until minOf(addresses.length(),4)) { val address=addresses.getJSONObject(index); ui.label(card,"${address.optString("address")}/${address.optInt("prefixLength")}",12,ui.muted) }
            }
            val failure=native.optString("lastError")
            if(failure.isNotBlank()) ui.label(card,failure.take(240),12,ui.muted)
            if(diagnostic!=null) {
                ui.label(card,"发送 ${diagnostic.optLong("sendSuccess")} · 失败 ${diagnostic.optLong("sendFailed")} · 收包 ${diagnostic.optLong("received")} · 识别 ${diagnostic.optLong("parsed")}",12,ui.muted)
                if(!snapshot.optBoolean("busy") && diagnostic.optLong("parsed")==0L) ui.label(card,when {
                    diagnostic.optLong("sendSuccess")==0L && diagnostic.optLong("sendFailed")>0 -> "搜索发送失败，请复制诊断查看系统错误。"
                    diagnostic.optLong("received")>0 -> "收到网络数据，但没有识别到 PS5 回复。"
                    diagnostic.optLong("sendSuccess")>0 -> "搜索已发送，等待结束仍未收到 PS5 回复。请核对同一局域网和主机数据传输页面。"
                    else -> "尚未成功发送搜索请求，请查看网络诊断。"
                },13,ui.muted)
                val errors=diagnostic.optJSONArray("errors")
                if(errors!=null && errors.length()>0) ui.label(card,errors.optJSONObject(0)?.optString("error").orEmpty().take(240),12,ui.muted)
            }
            if(ConsoleDiscoveryDiagnostics.permissionDenied(diagnostic) || failure.contains("SecurityException")) {
                ui.label(card,"系统拒绝了局域网请求，请核对应用权限、VPN 或系统网络限制。",13,ui.muted)
                ui.button(card,"打开应用权限设置") { activity.startActivity(Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS,Uri.parse("package:${activity.packageName}"))) }
            }
            ui.button(card,"刷新手机网络") { activity.run("读取手机网络",{ app.consoleNetwork.refresh(); Unit }) { redraw() } }.isEnabled=!snapshot.optBoolean("busy") && !submitting
            ui.button(card,"复制网络诊断") {
                activity.run("读取网络诊断",{
                    val state=NativeEngine.console("console.status"); app.consoleNetwork.observe(state)
                    app.consoleNetwork.refresh(); app.consoleNetwork.report(state)
                }) { report ->
                    activity.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("xcsave 网络诊断",report))
                    activity.toast("网络诊断已复制")
                }
            }.isEnabled=!submitting
        }
    }
    private fun legacyBackups() {
        activity.run("检查旧版主机备份",{ NativeEngine.console("console.legacyBackups") }) { result ->
            val items=result.optJSONArray("backups") ?: JSONArray()
            if(items.length()==0) { activity.toast("没有发现旧版主机备份"); return@run }
            val labels=Array(items.length()) { index -> val value=items.getJSONObject(index); value.optString("title").ifBlank { value.optString("titleId") }+" · "+value.optString("owner")+" · "+value.optInt("images")+" 个镜像" }
            AlertDialog.Builder(activity).setTitle("旧版备份（只读）").setItems(labels) { _,index ->
                val item=items.getJSONObject(index)
                AlertDialog.Builder(activity).setTitle("导出完整旧备份？").setMessage("将复制原备份、已解包工作副本及可识别版本到新的 ZIP。原资料不变。导出本身不代表可直接传回主机。").setNegativeButton("取消",null).setPositiveButton("生成 ZIP") { _,_ -> command("console.exportLegacyBackup",JSONObject().put("backupId",item.getString("id"))) }.show()
            }.setNegativeButton("关闭",null).show()
        }
    }
    private fun schedule() { handler.removeCallbacks(poll); if(visible) handler.postDelayed(poll,if(snapshot.optBoolean("busy")) 500 else 2000) }
    private val poll=Runnable {
        if(!visible || polling || activity.isDestroyed) return@Runnable
        polling=true
        app.worker.execute {
            val result=runCatching { NativeEngine.console("console.status") }
            activity.runOnUiThread {
                polling=false
                if(!visible || activity.isDestroyed) return@runOnUiThread
                result.onSuccess { value ->
                    snapshot=value
                    app.consoleNetwork.observe(value)
                    val signature=value.toString()+if(value.optBoolean("busy")) app.nativeService.progress.toString() else ""
                    if(signature!=lastSignature) { lastSignature=signature; redraw() }
                }.onFailure { activity.showError(it) }
                schedule()
            }
        }
    }
    private companion object {
        const val LOCAL_CONTROL_PORT=11004
        const val LOCAL_DATA_PORT=11005
        const val LOCAL_DISCOVERY_PORT=11006
        val NETWORK_OPERATIONS=setOf("console.discover","console.pair","console.catalog","console.download","console.return")
    }
}

package `fun`.xcsave.mobile

import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.content.ClipData
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.Editable
import android.text.InputType
import android.text.SpannableString
import android.text.Spanned
import android.text.TextWatcher
import android.text.method.LinkMovementMethod
import android.text.style.URLSpan
import android.view.Gravity
import android.view.View
import android.view.WindowInsets
import android.widget.Button
import android.widget.CheckBox
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.NetworkInterface
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class MainActivity : Activity() {
    private val app get() = application as SaveApplication
    private lateinit var ui: NativeDesign
    private lateinit var main: LinearLayout
    private lateinit var body: LinearLayout
    private lateinit var progress: LinearLayout
    private lateinit var progressLabel: TextView
    private lateinit var progressBar: ProgressBar
    private lateinit var notice: TextView
    private val handler = Handler(Looper.getMainLooper())
    private var tab="home"
    private var filter=""
    private var operation: Operation?=null
    private var exporting: SaveDocument?=null
    private var exportingCore: File?=null
    private var editor: NativeEditor?=null
    private var console: ConsoleScreen?=null
    private var latestJob=""
    private var lastProgress=0L
    private var pendingDeepLink: Uri?=null
    private var editorPicker: ((String)->Unit)?=null
    private val pendingEditorExports=linkedMapOf<File,Uri>()
    private var pendingConsoleAction: (()->Unit)?=null
    private var busy=false

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        if(android.os.Build.VERSION.SDK_INT>=33) onBackInvokedDispatcher.registerOnBackInvokedCallback(android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT) { handleBack() }
        tab=state?.getString("tab") ?: "home"
        latestJob=getPreferences(MODE_PRIVATE).getString("latest-nexus-job","").orEmpty()
        if(tab=="editor" && app.activeEditor==null) tab="modules"
        ui=NativeDesign(this)
        if(!ui.dark) window.decorView.systemUiVisibility=View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR
        if(app.activeEditor!=null && state?.getString("tab")=="editor") editor=NativeEditor(this,ui,app.activeEditor!!,{ title,action,done -> run(title,action,done) },{ document -> share(document) },{ render() })
        render()
        if(!getPreferences(MODE_PRIVATE).getBoolean("agreement-v1",false)) showAgreement()
        handleIntent(intent)
    }
    override fun onSaveInstanceState(out: Bundle) { out.putString("tab",tab); super.onSaveInstanceState(out) }
    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); setIntent(intent); handleIntent(intent) }
    override fun onResume() { super.onResume(); scheduleAuthPoll(); if(tab=="devices") console?.resume() }
    override fun onPause() { super.onPause(); handler.removeCallbacks(authPoll); console?.pause() }
    override fun onDestroy() { operation?.cancel(); console?.pause(); handler.removeCallbacksAndMessages(null); super.onDestroy() }
    // API <= 32 uses this entry. API >= 33 invokes the native dispatcher callback
    // registered in onCreate, which calls handleBack directly.
    @SuppressLint("GestureBackNavigation")
    @Deprecated("Legacy back entry for API <= 32; API >= 33 uses the registered native dispatcher")
    override fun onBackPressed() { handleBack() }
    private fun handleBack() {
        if(tab=="editor") { editor?.confirmClose { editor=null; navigate("modules") }; return }
        if(tab !in listOf("home","saves","modules","devices","account")) { navigate("home"); return }
        if(tab!="home") navigate("home") else finishAfterTransition()
    }
    private fun navigate(value: String) {
        if(tab=="editor" && value!="editor") { editor?.confirmClose { editor=null; tab=value; render() }; return }
        tab=value; filter=""; render()
    }
    private fun render() {
        if(tab!="devices") console?.pause()
        main=ui.column(); main.setBackgroundColor(ui.background)
        main.setOnApplyWindowInsetsListener { view,insets ->
            val top: Int; val bottom: Int
            if(android.os.Build.VERSION.SDK_INT>=30) { val bars=insets.getInsets(WindowInsets.Type.systemBars()); top=bars.top; bottom=bars.bottom }
            else { top=insets.systemWindowInsetTop; bottom=insets.systemWindowInsetBottom }
            view.setPadding(0,top,0,bottom); insets
        }
        setContentView(main); main.requestApplyInsets()
        val brand=ui.row().apply { setPadding(ui.dp(24),ui.dp(14),ui.dp(24),ui.dp(10)) }
        ui.label(brand,"xcsave",22,ui.foreground,true).layoutParams=LinearLayout.LayoutParams(0,-2,1f)
        val profile=ui.text(app.account.session?.user?.optString("name")?.take(8) ?: "登录",13,ui.accent,true)
        profile.contentDescription="打开我的账号"; profile.setPadding(ui.dp(10),ui.dp(8),ui.dp(10),ui.dp(8)); profile.setOnClickListener { navigate("account") }; brand.addView(profile)
        main.addView(brand)
        notice=ui.text("",13,if(ui.dark) Color.parseColor("#FFC2AE") else Color.parseColor("#A23D21"))
        notice.setPadding(ui.dp(24),ui.dp(8),ui.dp(24),ui.dp(8)); notice.visibility=View.GONE; main.addView(notice)
        progress=ui.column(14); progress.setPadding(ui.dp(24),ui.dp(12),ui.dp(24),ui.dp(12)); progress.visibility=View.GONE
        progressLabel=ui.label(progress,"处理中",13,ui.accent,true)
        progressBar=ProgressBar(this,null,android.R.attr.progressBarStyleHorizontal); progressBar.isIndeterminate=true
        progress.addView(progressBar,LinearLayout.LayoutParams(-1,ui.dp(6)).apply { topMargin=ui.dp(7) })
        ui.button(progress,"取消当前操作") { operation?.cancel() }
        main.addView(progress)
        val scroll=ScrollView(this); scroll.isFillViewport=true; scroll.clipToPadding=false
        body=ui.column(24); body.setPadding(ui.dp(24),ui.dp(10),ui.dp(24),ui.dp(24)); scroll.addView(body)
        main.addView(scroll,LinearLayout.LayoutParams(-1,0,1f))
        when(tab) {
            "home" -> home(); "saves" -> saves(); "modules" -> modules(); "devices" -> devices(); "account" -> account(); "cloud" -> cloud(); "nexus" -> nexus(); "editor" -> editor?.render(body)
        }
        val nav=ui.row().apply { setBackgroundColor(ui.surface); setPadding(ui.dp(8),ui.dp(6),ui.dp(8),ui.dp(6)); elevation=ui.dp(4).toFloat() }
        for((id,name) in listOf("home" to "工作台","saves" to "存档","modules" to "模块","devices" to "设备","account" to "我的")) {
            val selected=tab==id || (id=="home" && tab in listOf("cloud","nexus")) || (id=="modules" && tab=="editor")
            val item=ui.column(6); item.gravity=Gravity.CENTER; item.contentDescription=name; item.isFocusable=true
            item.addView(NativeGlyph(this,id,if(selected) ui.accent else ui.muted),LinearLayout.LayoutParams(ui.dp(23),ui.dp(23)))
            ui.label(item,name,11,if(selected) ui.accent else ui.muted,selected).apply { gravity=Gravity.CENTER; setPadding(0,ui.dp(4),0,0) }
            if(selected) item.background=ui.rounded(ui.tint,14)
            item.setOnClickListener { navigate(id) }; nav.addView(item,LinearLayout.LayoutParams(0,ui.dp(64),1f))
        }
        main.addView(nav)
        if(busy) { progress.visibility=View.VISIBLE; progressLabel.text="操作正在后台完成…" }
    }
    private fun heading(title: String,description: String) { ui.label(body,title,30,ui.foreground,true); ui.space(body,8); ui.label(body,description,14,ui.muted); ui.space(body,24) }
    private fun home() {
        val date=SimpleDateFormat("M月d日 EEEE",Locale.CHINA).format(Date())
        ui.label(body,date,13,ui.muted); ui.space(body,8)
        ui.label(body,"让进度，\n随你同行。",32,ui.foreground,true); ui.space(body,22)
        ui.card(body,ui.tint) { card ->
            ui.label(card,"你的随身存档库",19,ui.foreground,true); ui.space(card,7)
            val docs=runCatching { app.documents.list() }.getOrDefault(emptyList())
            ui.label(card,"${docs.size} 个本地文件 · ${pretty(docs.sumOf { it.size })}",14,ui.muted)
            ui.button(card,"＋  导入存档",true) { pickImport() }
        }
        ui.card(body) { card ->
            ui.label(card,"继续你的游戏",18,ui.foreground,true)
            ui.label(card,"选择存档工作副本，在原生界面中编辑。",14,ui.muted)
            ui.button(card,"打开游戏模块") { navigate("modules") }
        }
        ui.card(body) { card ->
            ui.label(card,"连接存档服务",18,ui.foreground,true)
            ui.label(card,if(app.service.signedIn()) "SaveNexus(CN) · ${app.service.username}" else "连接后可提交文件任务、查看进度与下载结果。",14,ui.muted)
            ui.button(card,"SaveNexus(CN)") { navigate("nexus") }
            ui.button(card,"浏览社区存档") { navigate("cloud") }
        }
        ui.label(body,"最近导入",18,ui.foreground,true); ui.space(body,12)
        val docs=runCatching { app.documents.list() }.getOrDefault(emptyList()).take(3)
        if(docs.isEmpty()) ui.label(body,"从系统文件 App 选择存档，原始文件保持不变。",14,ui.muted) else docs.forEach { fileCard(body,it) }
    }
    private fun saves() {
        heading("我的存档","文件保存在本机，导入、分享和导出都由你决定。")
        ui.button(body,"＋  导入文件",true) { pickImport() }; ui.space(body,16)
        val search=ui.field(body,"搜索文件名")
        val list=ui.column(); body.addView(list)
        fun fill() {
            list.removeAllViews()
            val docs=runCatching { app.documents.list() }.getOrElse { showError(it); emptyList() }.filter { it.name.contains(filter,true) }
            ui.space(list,14)
            if(docs.isEmpty()) ui.card(list) { ui.label(it,if(filter.isEmpty()) "这里还没有存档" else "没有匹配的文件",19,ui.foreground,true); ui.space(it,8); ui.label(it,"支持 ZIP、ASAV 及其他普通存档文件，单文件最多 512 MB。",14,ui.muted) }
            docs.forEach { fileCard(list,it) }
        }
        search.addTextChangedListener(object: TextWatcher { override fun beforeTextChanged(s: CharSequence?,start: Int,count: Int,after: Int) {} ; override fun onTextChanged(s: CharSequence?,start: Int,before: Int,count: Int) { filter=s.toString(); fill() }; override fun afterTextChanged(s: Editable?) {} })
        fill()
        ui.button(body,"导入旧版客户端的本地副本") {
            run("检查旧版文件",{ app.documents.legacyCount() }) { count ->
                if(count==0) { toast("没有发现尚未导入的旧版文件"); return@run }
                AlertDialog.Builder(this).setTitle("发现 $count 个旧版文件").setMessage("只复制到新存档库，原件与旧版数据保持不变。已导入的条目不会重复。").setNegativeButton("取消",null).setPositiveButton("复制导入") { _,_ -> run("导入旧版副本",{ app.documents.importLegacy(operation) }) { imported -> toast("已复制 $imported 个旧版文件"); render() } }.show()
            }
        }
    }
    private fun fileCard(parent: LinearLayout,doc: SaveDocument) {
        val card=ui.card(parent) { item ->
            ui.label(item,doc.name,17,ui.foreground,true); ui.space(item,5)
            ui.label(item,"${pretty(doc.size)} · ${SimpleDateFormat("MM-dd HH:mm",Locale.CHINA).format(Date(doc.created))}",12,ui.muted)
        }
        card.isFocusable=true; card.contentDescription="查看 ${doc.name}"; card.setOnClickListener { showFile(doc) }
    }
    private fun showFile(doc: SaveDocument) {
        val options=arrayOf("导出到文件","系统分享","使用游戏模块","重命名","查看 SHA-256","删除本地副本")
        AlertDialog.Builder(this).setTitle(doc.name).setItems(options) { _,which -> when(which) {
            0 -> export(doc); 1 -> share(doc); 2 -> chooseModule(doc)
            3 -> { val input=ui.field(ui.column(),"文件名",doc.name); AlertDialog.Builder(this).setTitle("重命名").setView(input).setNegativeButton("取消",null).setPositiveButton("保存") { _,_ -> run("重命名",{ app.documents.rename(doc.id,input.text.toString()) }) { render() } }.show() }
            4 -> AlertDialog.Builder(this).setTitle("文件摘要").setMessage(doc.sha256.ifBlank { "当前文件没有摘要记录" }).setPositiveButton("关闭",null).show()
            5 -> AlertDialog.Builder(this).setTitle("删除本地副本？").setMessage("只删除 xcsave 中的副本，不会删除原文件。").setNegativeButton("保留",null).setPositiveButton("删除") { _,_ -> run("删除存档",{ app.documents.delete(doc.id) }) { render() } }.show()
        } }.setNegativeButton("关闭",null).show()
    }
    private fun modules() {
        heading("游戏模块","编辑器随应用提供，存档始终在独立工作副本中处理。")
        runLocal { NativeEngine.catalog() }.onSuccess { catalog ->
            val items=catalog.optJSONArray("modules") ?: JSONArray()
            for(i in 0 until items.length()) {
                val item=items.getJSONObject(i)
                ui.card(body) { card ->
                    ui.label(card,localized(item,"name"),20,ui.foreground,true); ui.space(card,8)
                    ui.label(card,"已内置 · v${item.optString("version")}",12,ui.accent,true); ui.space(card,8)
                    ui.label(card,localized(item,"description"),14,ui.muted)
                    ui.button(card,"选择存档并打开",true) { chooseFileForModule(item.getString("id")) }
                }
            }
        }.onFailure { ui.card(body) { card -> ui.label(card,"模块引擎暂不可用",19,ui.foreground,true); ui.space(card,8); ui.label(card,it.message ?: "请安装包含原生引擎的正式包",14,ui.muted) } }
        ui.label(body,"Save Garage 完整 Python 网页版暂不在手机运行。手机仅执行随安装包提供的模块。",12,ui.muted)
    }
    private fun chooseModule(doc: SaveDocument) {
        try {
            val list=NativeEngine.catalog().getJSONArray("modules")
            AlertDialog.Builder(this).setTitle("选择编辑器").setItems(Array(list.length()) { localized(list.getJSONObject(it),"name") }) { _,index -> openEditor(list.getJSONObject(index).getString("id"),doc) }.setNegativeButton("取消",null).show()
        } catch(error: Exception) { showError(error) }
    }
    private fun chooseFileForModule(module: String) {
        val docs=app.documents.list()
        if(docs.isEmpty()) { AlertDialog.Builder(this).setTitle("先导入工作区").setMessage("请选择含 workspace.json、同槽元数据及存档文件的工作区 ZIP。").setNegativeButton("取消",null).setPositiveButton("导入") { _,_ -> pickImport() }.show(); return }
        AlertDialog.Builder(this).setTitle("选择工作区文件").setItems(docs.map { it.name }.toTypedArray()) { _,index -> openEditor(module,docs[index]) }.setNegativeButton("取消",null).show()
    }
    private fun openEditor(module: String,doc: SaveDocument) {
        run("打开原生编辑器",{ NativeEngine.open(module,app.documents.dataFile(doc.id),File(filesDir,"native-engine")) }) { opened ->
            editor=NativeEditor(this,ui,opened,{ title,action,done -> run(title,action,done) },{ document -> share(document) },{ render() })
            tab="editor"; render()
        }
    }
    private fun account() {
        heading("我的","账号、服务与文件权限，由你掌握。")
        val session=app.account.session
        if(session==null) {
            ui.card(body,ui.tint) { card -> ui.label(card,"把你的存档，连在一起",20,ui.foreground,true); ui.space(card,8); ui.label(card,"本地文件无需登录；下载社区存档时登录。",14,ui.muted); ui.button(card,"登录 / 注册",true) { authDialog("login") } }
            if(app.account.storageError.isNotEmpty()) ui.label(body,app.account.storageError,13,ui.muted)
            else if(File(filesDir,"profile/account-hub-v1.json").isFile) ui.label(body,"新版使用独立系统安全存储，请重新登录。旧版本地文件可在存档页复制导入。",13,ui.muted)
        } else {
            ui.card(body,ui.tint) { card ->
                ui.label(card,session.user.optString("name","xcsave 用户"),23,ui.foreground,true); ui.space(card,8)
                ui.label(card,session.user.optString("email"),14,ui.muted)
                ui.button(card,"刷新账号资料") { run("检查登录状态",{ app.account.refresh() }) { render() } }
                ui.button(card,"退出登录") { AlertDialog.Builder(this).setTitle("退出当前账号？").setMessage("本地存档仍保留。").setNegativeButton("取消",null).setPositiveButton("退出") { _,_ -> run("退出登录",{ app.account.logout() }) { render() } }.show() }
            }
        }
        ui.card(body) { card ->
            ui.label(card,"存档服务",18,ui.foreground,true); ui.label(card,"SaveNexus(CN) 使用独立授权，不与 xcsave 密码混用。",13,ui.muted); ui.button(card,if(app.service.signedIn()) "管理 SaveNexus(CN)" else "连接 SaveNexus(CN)") { navigate("nexus") }
        }
        ui.card(body) { card ->
            ui.label(card,"应用设置",18,ui.foreground,true)
            ui.button(card,"外观：跟随系统") { AlertDialog.Builder(this).setTitle("跟随系统外观").setMessage("在 Android 系统设置中选择浅色或深色主题，xcsave 会自动同步。字体大小也跟随系统。").setPositiveButton("知道了",null).show() }
            ui.button(card,"隐私政策") { browser("https://xcsave.fun/privacy") }
            ui.button(card,"用户协议") { browser("https://xcsave.fun/terms") }
            ui.button(card,"开源与致谢") { showOpenSourceAcknowledgements() }
            ui.button(card,"GitHub 版本与更新") { browser("https://github.com/XingChenwa/xcsave/releases") }
            ui.button(card,"清理临时下载") { run("清理临时文件",{ cacheDir.listFiles().orEmpty().filter { it.isFile && it.name.startsWith("download-") }.forEach { it.delete() } }) { toast("临时下载已清理") } }
            if(session!=null) ui.button(card,"注销账号") { authDialog("delete") }
        }
        ui.label(body,"xcsave ${BuildConfig.VERSION_NAME} · ${BuildConfig.VERSION_CODE}\nAndroid 原生客户端 · Kotlin\n系统文件选择器与安全会话存储",12,ui.muted)
    }
    private fun showOpenSourceAcknowledgements() {
        val content=ui.column(22)
        ui.label(content,"xcsave 原生客户端",18,ui.foreground,true)
        ui.button(content,"阅读客户端 NOTICE") { showLegalDocument("xcsave NOTICE",R.raw.client_notice) }
        ui.button(content,"阅读 GPL v3 完整许可") { showLegalDocument("GNU GPL v3",R.raw.gpl3_license) }
        showScrollableLegalDialog("开源与致谢",content)
    }
    private fun showLegalDocument(title: String,resource: Int) {
        val fullText=resources.openRawResource(resource).bufferedReader(Charsets.UTF_8).use { it.readText() }
        val content=ui.text(fullText,14,ui.foreground).apply {
            setPadding(ui.dp(22),ui.dp(14),ui.dp(22),ui.dp(18))
            setTextIsSelectable(true)
        }
        showScrollableLegalDialog(title,content)
    }
    private fun showScrollableLegalDialog(title: String,content: View) {
        val scroll=ScrollView(this).apply { addView(content,android.widget.FrameLayout.LayoutParams(-1,-2)) }
        val layout=ui.column().apply {
            addView(scroll,LinearLayout.LayoutParams(-1,(resources.displayMetrics.heightPixels*0.6f).toInt()))
        }
        AlertDialog.Builder(this).setTitle(title).setView(layout).setPositiveButton("关闭",null).show()
    }
    private fun authDialog(mode: String) {
        val layout=ui.column(22)
        val titles=mapOf("login" to "登录 xcsave","code" to "验证码登录","register" to "注册账号","reset" to "忘记密码","delete" to "注销账号")
        val title=titles[mode] ?: "登录"
        val email=ui.field(layout,"邮箱",if(mode=="delete") app.account.session?.user?.optString("email").orEmpty() else "",InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS)
        email.isEnabled=mode!="delete"
        val name=if(mode=="register") ui.field(layout,"昵称") else null
        val password=if(mode in listOf("login","register","reset")) ui.field(layout,if(mode=="login") "密码" else "新密码（12–128 位）",input=InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD) else null
        val code=if(mode!="login") ui.field(layout,"邮箱验证码",input=InputType.TYPE_CLASS_TEXT) else null
        var challenge=""; var challengeEmail=""
        val purpose=when(mode) { "register" -> "register"; "delete" -> "delete"; "reset" -> "password-reset"; else -> "login" }
        var codeButton: Button?=null
        if(code!=null) codeButton=ui.button(layout,"发送验证码") {
            if(!email.text.toString().contains('@')) { toast("请输入正确的邮箱"); return@button }
            val current=email.text.toString().trim()
            codeButton?.isEnabled=false
            run("发送邮箱验证码",{ app.account.code(current,purpose) }) { reply ->
                challenge=reply.getString("challengeId"); challengeEmail=current
                codeButton?.text="验证码已发送"
                handler.postDelayed({ codeButton?.isEnabled=true; codeButton?.text="重新发送验证码" },reply.optInt("retryAfter",60).coerceAtLeast(1)*1000L)
                toast("请查看邮箱中的验证码")
            }
        }
        val accepted=if(mode=="register") CheckBox(this).apply { text="我已阅读并同意用户协议和隐私政策"; setTextColor(ui.foreground); layout.addView(this) } else null
        if(mode=="delete") ui.label(layout,"注销会删除云端账号及关联内容，本地副本保留。此操作不能撤销。",14,ui.muted)
        val dialog=AlertDialog.Builder(this).setTitle(title).setView(layout).setNegativeButton("取消",null).setPositiveButton(if(mode=="delete") "确认注销" else "继续",null).create()
        if(mode=="login") {
            ui.button(layout,"使用验证码登录") { dialog.dismiss(); authDialog("code") }
            ui.button(layout,"创建账号") { dialog.dismiss(); authDialog("register") }
            ui.button(layout,"忘记密码") { dialog.dismiss(); authDialog("reset") }
        }
        dialog.setOnShowListener { dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
            val address=email.text.toString().trim(); val secret=password?.text?.toString().orEmpty()
            val enteredCode=code?.text?.toString()?.trim().orEmpty(); val enteredName=name?.text?.toString()?.trim().orEmpty()
            if(!address.contains('@')) { toast("请输入邮箱"); return@setOnClickListener }
            if(mode!="login" && (challenge.isEmpty() || address!=challengeEmail || code?.text.isNullOrBlank())) { toast("请先获取并填写当前邮箱的验证码"); return@setOnClickListener }
            if(mode in listOf("register","reset") && secret.length !in 12..128) { toast("密码须为 12–128 位"); return@setOnClickListener }
            if(mode=="register" && accepted?.isChecked!=true) { toast("请先阅读并同意协议"); return@setOnClickListener }
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled=false
            run(title,{
                when(mode) {
                    "login" -> app.account.login(address,secret)
                    "code" -> app.account.accept(app.account.call("/auth/email/verify","POST",JSONObject().put("challengeId",challenge).put("code",enteredCode).put("purpose","login").put("name","").put("acceptedTerms",false)))
                    "register" -> app.account.accept(app.account.call("/auth/password/register","POST",JSONObject().put("challengeId",challenge).put("code",enteredCode).put("name",enteredName).put("password",secret).put("acceptedTerms",true)))
                    "reset" -> { app.account.call("/auth/password/reset","POST",JSONObject().put("challengeId",challenge).put("code",enteredCode).put("password",secret)); Unit }
                    "delete" -> { val out=JSONObject(app.account.call("/auth/account","DELETE",JSONObject().put("challengeId",challenge).put("code",enteredCode).put("confirm",true),true)); check(out.optBoolean("deleted")); app.account.clear() }
                }
            }) { password?.setText(""); dialog.dismiss(); render(); if(mode=="reset") toast("密码已更新，请重新登录") }
            handler.postDelayed({ if(dialog.isShowing) dialog.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled=true },1500)
        } }
        dialog.show()
    }
    private fun cloud() {
        heading("社区存档","浏览真实分享，确认后下载到本机。")
        val target=ui.column(); body.addView(target)
        run("读取社区存档",{ app.account.community() }) { list ->
            if(tab!="cloud") return@run
            for(i in 0 until list.length()) {
                val item=list.getJSONObject(i)
                ui.card(target) { card ->
                    ui.label(card,item.optString("title",item.optString("titleId")),18,ui.foreground,true)
                    ui.label(card,item.optString("description").take(240),13,ui.muted)
                    ui.label(card,"${item.optString("titleId")} · ${pretty(item.optLong("size"))}",12,ui.accent)
                    ui.button(card,"下载到本机") { downloadCommunity(item) }
                }
            }
            if(list.length()==0) ui.label(target,"暂无公开分享",16,ui.muted)
        }
    }
    private fun downloadCommunity(item: JSONObject) {
        if(app.account.session==null) { authDialog("login"); return }
        val id=item.optString("id")
        if(!Regex("^[a-f0-9]{48}$").matches(id)) { showError(IllegalArgumentException("分享 ID 无效")); return }
        val digest=item.optString("digest"); val size=item.optLong("size",-1)
        if(!Regex("^[a-f0-9]{64}$").matches(digest) || size !in 1..DocumentStore.LIMIT) { showError(IllegalArgumentException("分享的大小或摘要信息无效")); return }
        AlertDialog.Builder(this).setTitle("下载这份存档？").setMessage(item.optString("title")+"\n"+pretty(item.optLong("size"))).setNegativeButton("取消",null).setPositiveButton("下载") { _,_ ->
            run("下载社区存档",{
                val op=operation!!
                val token=app.account.session?.token ?: error("登录已过期")
                val temp=try { downloadToTemporary(NativeHttp.API+"/saves/$id/download",cacheDir,op,token=token,onProgress={ n,total -> updateProgress("正在下载",n,total) }) }
                catch(failure: ApiFailure) { if(failure.code==401) app.account.clearIfCurrent(token); throw failure }
                try {
                    require(temp.length()==size) { "下载大小与服务器记录不一致，已丢弃" }
                    val expected=item.optString("digest")
                    if(expected.isNotEmpty()) {
                        val digest=java.security.MessageDigest.getInstance("SHA-256"); temp.inputStream().use { input -> val b=ByteArray(131072); while(true) { op.check(); val n=input.read(b); if(n<0) break; digest.update(b,0,n) } }
                        require(digest.digest().joinToString(""){"%02x".format(it)}.equals(expected,true)) { "下载摘要与服务器不一致，已丢弃" }
                    }
                    temp.inputStream().use { app.documents.importStream(item.optString("titleId","save")+".zip",it,op) }
                } finally { temp.delete() }
            }) { toast("已下载到本地存档库"); tab="saves"; render() }
        }.show()
    }
    private fun nexus() {
        heading("SaveNexus(CN)","独立授权 · 文件任务 · 按需获取结果")
        ui.card(body,ui.tint) { card ->
            ui.label(card,if(app.service.signedIn()) app.service.username else "连接你的存档服务",21,ui.foreground,true)
            if(app.service.signedIn()) {
                ui.label(card,"已授权 · 到期 ${SimpleDateFormat("MM-dd HH:mm",Locale.CHINA).format(Date(app.service.expires*1000))}",13,ui.muted)
                ui.button(card,"断开连接") { run("退出存档服务",{ app.service.logout() }) { render() } }
            } else if(app.service.pending!=null) {
                ui.label(card,"授权码：${app.service.pending!!.userCode}",20,ui.accent,true)
                ui.label(card,"请在系统浏览器批准授权，返回后将自动检查。",13,ui.muted)
                ui.button(card,"打开授权页面",true) { browser(NativeHttp.NEXUS+"/device#user_code="+app.service.pending!!.userCode) }
                ui.button(card,"取消授权") { app.service.cancelAuth(); render() }
            } else {
                ui.label(card,"授权在系统浏览器完成，不向 xcsave 账号发送服务密码。",14,ui.muted)
                ui.button(card,"连接 SaveNexus(CN)",true) { run("创建授权请求",{ app.service.start() }) { pending -> render(); browser(NativeHttp.NEXUS+"/device#user_code="+pending.userCode); scheduleAuthPoll() } }
            }
        }
        if(app.service.signedIn()) {
            ui.card(body) { card ->
                ui.label(card,"处理文件副本",18,ui.foreground,true); ui.label(card,"选择本地 PS5 存档镜像，确认后上传至 SaveNexus(CN) 解密服务。结果另存为新文件。",13,ui.muted)
                ui.button(card,"选择文件并提交",true) {
                    val docs=app.documents.list()
                    if(docs.isEmpty()) { pickImport(); return@button }
                    AlertDialog.Builder(this).setTitle("选择要处理的文件").setItems(docs.map { it.name }.toTypedArray()) { _,index ->
                        val doc=docs[index]
                        AlertDialog.Builder(this).setTitle("上传到 SaveNexus(CN)？").setMessage("${doc.name}\n${pretty(doc.size)}\n文件会发送给你已授权的存档服务。").setNegativeButton("取消",null).setPositiveButton("提交") { _,_ ->
                            run("提交存档任务",{ val id=app.service.upload(app.documents.dataFile(doc.id),doc.name,operation!!,onProgress={ stage,n,total -> updateProgress(stage,n,total) }); getPreferences(MODE_PRIVATE).edit().putString("latest-nexus-job",id).commit(); id }) { id -> latestJob=id; render(); watchJob(id) }
                        }.show()
                    }.setNegativeButton("取消",null).show()
                }
            }
            ui.card(body) { card ->
                ui.label(card,"查找任务",18,ui.foreground,true)
                val job=ui.field(card,"32 位任务 ID",latestJob)
                ui.button(card,"读取真实任务状态") { val id=job.text.toString().trim(); run("查询任务",{ app.service.job(id,operation) }) { result -> latestJob=id; showJob(id,result) } }
            }
        }
        ui.label(body,"原生客户端直接访问 SaveNexus(CN) 分片接口。任务失败不会显示成功，也不会覆盖原始文件。",12,ui.muted)
    }
    private val authPoll=Runnable {
        if(app.service.pending!=null && !busy) {
            app.worker.execute {
                val result=runCatching { app.service.poll() }
                runOnUiThread { result.onSuccess { approved -> if(approved && tab=="nexus") { render(); toast("SaveNexus(CN) 已连接") } }.onFailure { showError(it) }; scheduleAuthPoll() }
            }
        } else scheduleAuthPoll()
    }
    private fun scheduleAuthPoll() { handler.removeCallbacks(authPoll); if(app.service.pending!=null) handler.postDelayed(authPoll,3000) }
    private fun watchJob(id: String) {
        run("等待 SaveNexus(CN) 处理",{
            val op=operation!!; val deadline=System.currentTimeMillis()+10*60*1000
            while(true) {
                op.check(); require(System.currentTimeMillis()<deadline) { "任务仍未完成，可稍后按任务 ID 查询" }
                val result=app.service.job(id,op); val status=result.optString("status")
                updateProgress("服务状态：$status",0,0)
                if(status in listOf("done","completed","success","failed","error","cancelled")) return@run result
                Thread.sleep(2500)
            }
            @Suppress("UNREACHABLE_CODE") JSONObject()
        }) { result -> showJob(id,result) }
    }
    private fun showJob(id: String,result: JSONObject) {
        val status=result.optString("status","未知")
        val builder=AlertDialog.Builder(this).setTitle("任务：$status").setMessage("任务 ID：$id\n"+result.optString("message",result.optString("error"))).setNegativeButton("关闭",null)
        if(status in listOf("done","completed","success")) builder.setPositiveButton("下载结果") { _,_ -> run("下载任务结果",{
            val temporary=app.service.downloadResult(id,cacheDir,operation!!,onProgress={ n,total -> updateProgress("下载结果",n,total) })
            try { temporary.inputStream().use { app.documents.importStream("SaveNexus-$id.zip",it,operation) } } finally { temporary.delete() }
        }) { toast("结果已另存到本地存档库") } }
        else if(status !in listOf("failed","error","cancelled")) builder.setPositiveButton("继续检查") { _,_ -> watchJob(id) }
        builder.show()
    }
    private fun devices() {
        if(console==null) console=ConsoleScreen(this,ui) { if(tab=="devices") render() }
        console!!.render(body)
    }
    fun openSaveService() { navigate("nexus") }
    fun ensureConsolePermissions(done: ()->Unit) {
        val permissions=mutableListOf<String>()
        // targetSdk 36 has LAN access through INTERNET. Android 16's nearby-device
        // restriction is an explicit compatibility opt-in, not a prerequisite.
        if(android.os.Build.VERSION.SDK_INT>=33 && !getPreferences(MODE_PRIVATE).getBoolean("notification-asked",false) && checkSelfPermission("android.permission.POST_NOTIFICATIONS")!=android.content.pm.PackageManager.PERMISSION_GRANTED) permissions.add("android.permission.POST_NOTIFICATIONS")
        if(permissions.isEmpty()) { done(); return }
        pendingConsoleAction=done
        if("android.permission.POST_NOTIFICATIONS" in permissions) getPreferences(MODE_PRIVATE).edit().putBoolean("notification-asked",true).apply()
        requestPermissions(permissions.toTypedArray(),105)
    }
    override fun onRequestPermissionsResult(requestCode: Int,permissions: Array<out String>,grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode,permissions,grantResults)
        if(requestCode!=105) return
        val action=pendingConsoleAction; pendingConsoleAction=null
        action?.invoke()
    }
    fun openConsoleBackup(backup: JSONObject) {
        try {
            val modules=NativeEngine.catalog().getJSONArray("modules")
            val selected=(0 until modules.length()).map { modules.getJSONObject(it) }.filter { item ->
                val titles=item.optJSONArray("titleIds") ?: JSONArray()
                (0 until titles.length()).any { titles.optString(it)==backup.optString("titleId") }
            }
            if(selected.isEmpty()) { toast("当前游戏尚无内置编辑模块，原始备份仍保留"); return }
            AlertDialog.Builder(this).setTitle("选择编辑模块").setItems(selected.map { localized(it,"name") }.toTypedArray()) { _,index ->
                run("打开主机工作副本",{ NativeEngine.open(selected[index].getString("id"),File(backup.getString("workspacePath")),File(filesDir,"native-engine"),backup.getString("id")) }) { opened ->
                    editor=NativeEditor(this,ui,opened,{ title,action,done -> run(title,action,done) },{ document -> share(document) },{ render() }); tab="editor"; render()
                }
            }.setNegativeButton("取消",null).show()
        } catch(error: Exception) { showError(error) }
    }
    private fun pickImport() { startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"),100) }
    fun pickEditorResource(kind: String,done: (String)->Unit) {
        editorPicker=done
        when(kind) {
            "directory","folder" -> startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT_TREE),103)
            "save-file" -> startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE,"xcsave-export.bin"),104)
            else -> startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"),102)
        }
    }
    fun flushEditorExports(done: ()->Unit) {
        val ready=pendingEditorExports.filter { it.key.isFile }
        if(ready.isEmpty()) { done(); return }
        run("导出所选文件",{
            for((file,uri) in ready) contentResolver.openOutputStream(uri,"wt")?.use { output -> file.inputStream().use { input ->
                val buffer=ByteArray(131072)
                while(true) { operation?.check(); val n=input.read(buffer); if(n<0) break; output.write(buffer,0,n) }
            } } ?: error("无法写入所选位置")
        }) { ready.keys.forEach { pendingEditorExports.remove(it) }; toast("所选文件已导出"); done() }
    }
    private fun export(doc: SaveDocument) { exporting=doc; startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType(if(doc.name.endsWith(".zip",true)) "application/zip" else "application/octet-stream").putExtra(Intent.EXTRA_TITLE,doc.name),101) }
    fun share(doc: SaveDocument) {
        val uri=app.documents.shareUri(doc)
        val send=Intent(Intent.ACTION_SEND).setType(if(doc.name.endsWith(".zip",true)) "application/zip" else "application/octet-stream").putExtra(Intent.EXTRA_STREAM,uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        send.clipData=ClipData.newRawUri(doc.name,uri)
        startActivity(Intent.createChooser(send,"分享存档副本"))
    }
    fun shareCoreExport(path: String,name: String) {
        try {
            val uri=CoreExports.register(this,path,name)
            val send=Intent(Intent.ACTION_SEND).setType("application/zip").putExtra(Intent.EXTRA_STREAM,uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            send.clipData=ClipData.newRawUri(name,uri)
            startActivity(Intent.createChooser(send,"分享旧版主机备份 ZIP"))
        } catch(error: Exception) { showError(error) }
    }
    fun saveCoreExport(path: String,name: String) {
        try { exportingCore=CoreExports.validate(this,path); startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/zip").putExtra(Intent.EXTRA_TITLE,name),106) }
        catch(error: Exception) { showError(error) }
    }
    @Deprecated("Native platform document result callback")
    override fun onActivityResult(requestCode: Int,resultCode: Int,data: Intent?) {
        super.onActivityResult(requestCode,resultCode,data)
        if(resultCode!=RESULT_OK || data?.data==null) return
        val uri=data.data!!
        if(requestCode==106) {
            val file=exportingCore ?: return; exportingCore=null
            run("导出旧版主机备份",{
                contentResolver.openOutputStream(uri,"wt")?.use { output -> file.inputStream().use { input ->
                    val buffer=ByteArray(131072); var copied=0L
                    while(true) { operation?.check(); val n=input.read(buffer); if(n<0) break; output.write(buffer,0,n); copied+=n; updateProgress("复制导出备份",copied,file.length()) }
                    check(copied==file.length()) { "导出内容不完整" }
                } } ?: error("无法写入所选位置")
            }) { toast("旧版备份已写入所选位置") }
            return
        }
        if(requestCode in 102..104) {
            val callback=editorPicker ?: return; editorPicker=null
            if(requestCode==102) run("复制所选文件到工作区",{ val doc=app.documents.importUri(uri,operation); app.documents.dataFile(doc.id).canonicalPath }) { callback(it) }
            if(requestCode==103) run("复制已授权目录",{ NativeFileAccess.copyTree(this,uri,operation!!).canonicalPath }) { callback(it) }
            if(requestCode==104) {
                val parent=File(filesDir,"native-picker/"+java.util.UUID.randomUUID()).apply { mkdirs() }
                val target=File(parent,"export.bin"); pendingEditorExports[target]=uri; callback(target.canonicalPath)
            }
            return
        }
        if(requestCode==100) import(uri)
        if(requestCode==101) { val doc=exporting ?: return; exporting=null; run("导出文件",{
            contentResolver.openOutputStream(uri,"wt")?.use { output -> app.documents.dataFile(doc.id).inputStream().use { input -> val buffer=ByteArray(131072); while(true) { operation?.check(); val n=input.read(buffer); if(n<0) break; output.write(buffer,0,n) } } } ?: error("无法写入所选位置")
        }) { toast("导出完成") } }
    }
    private fun import(uri: Uri) { run("导入存档副本",{ app.documents.importUri(uri,operation) { n -> updateProgress("正在复制文件",n,0) } }) { toast("文件已导入，原件保留"); tab="saves"; render() } }
    private fun handleIntent(intent: Intent?) {
        if(intent?.getBooleanExtra("openDevices",false)==true) navigate("devices")
        if(intent?.action==Intent.ACTION_SEND) {
            @Suppress("DEPRECATION") val uri=intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM) ?: return
            if(uri.scheme=="content") AlertDialog.Builder(this).setTitle("导入分享文件？").setMessage("将在本机创建副本，不自动上传或执行。").setNegativeButton("取消",null).setPositiveButton("导入") { _,_ -> import(uri) }.show()
        }
        val uri=intent?.data ?: return
        if(uri.scheme!="xcsave") return
        when(uri.host) {
            "modules" -> { val id=uri.pathSegments.firstOrNull().orEmpty(); if(Regex("^[a-z0-9][a-z0-9._-]{1,47}$").matches(id)) { navigate("modules"); toast("请在本机模块中选择对应编辑器") } }
            "saves" -> { val id=uri.pathSegments.firstOrNull().orEmpty(); if(Regex("^[a-f0-9]{48}$").matches(id)) { pendingDeepLink=uri; navigate("cloud") } }
        }
    }
    private fun showAgreement() {
        val view=ui.column(22)
        ui.label(view,"本地文件只在你选择后导入，存档服务上传会先征求确认。账号会话保存在 Android Keystore 保护的私有存储中。我们不会扫描其他应用的私有目录。",15,ui.foreground)
        ui.button(view,"阅读隐私政策") { browser("https://xcsave.fun/privacy") }; ui.button(view,"阅读用户协议") { browser("https://xcsave.fun/terms") }
        AlertDialog.Builder(this).setTitle("欢迎使用 xcsave").setView(view).setCancelable(false).setNegativeButton("退出") { _,_ -> finish() }.setPositiveButton("同意并继续") { _,_ -> getPreferences(MODE_PRIVATE).edit().putBoolean("agreement-v1",true).apply() }.show()
    }
    fun browser(url: String) { val uri=Uri.parse(url); require(uri.scheme=="https" && uri.host in setOf("xcsave.fun","notgot.xyz","github.com")); startActivity(Intent(Intent.ACTION_VIEW,uri)) }
    fun toast(message: String) { Toast.makeText(this,message,Toast.LENGTH_SHORT).show() }
    fun isRunningOperation(): Boolean=busy
    fun showError(error: Throwable) { if(isDestroyed) return; notice.text=error.message?.take(240) ?: "操作未完成，请重试"; notice.visibility=View.VISIBLE }
    fun updateProgress(stage: String,current: Long,total: Long) {
        val now=System.currentTimeMillis(); if(now-lastProgress<80 && current!=total) return; lastProgress=now
        runOnUiThread { if(isDestroyed) return@runOnUiThread; progressLabel.text=stage+if(total>0) " · ${pretty(current)} / ${pretty(total)}" else if(current>0) " · ${pretty(current)}" else ""; progressBar.isIndeterminate=total<=0; if(total>0) progressBar.progress=(current*100/total).toInt().coerceIn(0,100) }
    }
    fun <T> run(title: String,action: ()->T,done: (T)->Unit) {
        if(busy) { toast("请先完成或取消当前操作"); return }
        busy=true; operation=Operation(); notice.visibility=View.GONE; progress.visibility=View.VISIBLE; progressLabel.text=title; progressBar.isIndeterminate=true
        app.worker.execute {
            val result=runCatching(action)
            runOnUiThread { busy=false; operation=null; if(isDestroyed) return@runOnUiThread; progress.visibility=View.GONE; result.onSuccess(done).onFailure { showError(it) } }
        }
    }
    private fun <T> runLocal(action: ()->T) = runCatching(action)
    fun localized(item: JSONObject,key: String): String = when(val value=item.opt(key)) { is JSONObject -> value.optString("zh",value.optString("en")); else -> value?.toString().orEmpty() }
    fun store() = app.documents
    companion object {
        fun pretty(value: Long): String = when { value>=1024*1024*1024 -> "%.2f GB".format(value.toDouble()/1024/1024/1024); value>=1024*1024 -> "%.1f MB".format(value.toDouble()/1024/1024); value>=1024 -> "%.1f KB".format(value.toDouble()/1024); else -> "$value B" }
    }
}

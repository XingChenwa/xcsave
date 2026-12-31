package `fun`.xcsave.mobile

import android.app.AlertDialog
import android.text.Editable
import android.text.InputFilter
import android.text.InputType
import android.text.TextWatcher
import android.view.View
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.Spinner
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.URLEncoder

/** Single JSON bridge to a compiled local engine; no JavaScript or WebView. */
object NativeEngine {
    @Volatile private var initialized=false
    private var appContext: android.content.Context?=null
    private var serviceCallback: ((String)->String)?=null
    private var callbackProxy: Any?=null
    fun install(context: android.content.Context,callback: (String)->String) { appContext=context.applicationContext; serviceCallback=callback }
    @Synchronized private fun initialize(type: Class<*>) {
        if(initialized) return
        appContext?.let { context -> Class.forName("go.Seq").getMethod("setContext",android.content.Context::class.java).invoke(null,context) }
        val setter=type.methods.firstOrNull { it.name=="setSaveService" && it.parameterCount==1 }
        if(setter!=null) {
            val iface=setter.parameterTypes[0]
            callbackProxy=java.lang.reflect.Proxy.newProxyInstance(iface.classLoader,arrayOf(iface)) { proxy,method,args ->
                when(method.name) {
                    "execute" -> serviceCallback?.invoke((args?.getOrNull(0) as? String).orEmpty()) ?: JSONObject().put("ok",false).put("status",503).put("error","原生存档服务尚未就绪").toString()
                    "toString" -> "xcsave NativeSaveService"
                    "hashCode" -> System.identityHashCode(proxy)
                    "equals" -> proxy === args?.get(0)
                    else -> null
                }
            }
            setter.invoke(null,callbackProxy)
        }
        initialized=true
    }
    private fun request(input: JSONObject): JSONObject {
        val type = try { Class.forName("fun.xcsave.engine.enginebridge.Enginebridge") }
        catch(_: ClassNotFoundException) { error("此安装包缺少原生模块引擎，请安装完整版本") }
        initialize(type)
        val method=type.getMethod("request",String::class.java)
        val raw=method.invoke(null,input.toString()) as String
        val response=JSONObject(raw)
        check(response.optBoolean("ok")) { response.optString("error","模块请求未完成") }
        return response.optJSONObject("data") ?: JSONObject()
    }
    fun catalog() = request(JSONObject().put("op","catalog"))
    fun open(module: String,input: File,data: File,backupId: String="") = request(JSONObject().put("op","open").put("moduleId",module).put("inputPath",input.canonicalPath).put("dataDir",data.canonicalPath).put("backupId",backupId))
    fun console(op: String,arguments: JSONObject=JSONObject()): JSONObject = request(JSONObject(arguments.toString()).put("op",op))
    fun read(session: String) = request(JSONObject().put("op","document").put("sessionId",session))
    fun call(session: String,method: String,path: String,body: JSONObject?=null) = request(JSONObject().put("op","request").put("sessionId",session).put("method",method).put("path",path).put("body",body ?: JSONObject.NULL))
    fun close(session: String) = request(JSONObject().put("op","close").put("sessionId",session))
    fun export(session: String) = request(JSONObject().put("op","export").put("sessionId",session))
}

class NativeEditor(
    private val activity: MainActivity,private val ui: NativeDesign,opened: JSONObject,
    private val runner: (String,()->JSONObject,(JSONObject)->Unit)->Unit,
    private val share: (SaveDocument)->Unit,private val redraw: ()->Unit
) {
    private val session=opened.getString("sessionId")
    private val workspace=opened.getString("workspaceId")
    private var document=opened.getJSONObject("document")
    private var query=opened.optJSONObject("nativeQuery") ?: JSONObject().put("categoryId","").put("offset",0).put("limit",30)
    private var page: JSONObject?=opened.optJSONObject("nativePage")
    private val values=opened.optJSONObject("nativeValues") ?: JSONObject(document.optJSONObject("values")?.toString() ?: "{}")
    private var localDirty=opened.optBoolean("nativeDirty")
    private val past=java.util.ArrayDeque<String>().apply { val items=opened.optJSONArray("nativePast") ?: JSONArray(); for(i in 0 until items.length()) addLast(items.getString(i)) }
    private val future=java.util.ArrayDeque<String>().apply { val items=opened.optJSONArray("nativeFuture") ?: JSONArray(); for(i in 0 until items.length()) addLast(items.getString(i)) }
    private val rawDraft=opened.optJSONObject("nativeRaw") ?: JSONObject()
    private val invalid=linkedMapOf<String,String>()
    private var categoryIndex=opened.optInt("nativeCategory")
    private var v1Offset=0
    private var lastParent: LinearLayout?=null
    private val saveControls=mutableListOf<android.widget.Button>()
    private val undoControls=mutableListOf<android.widget.Button>()
    private val redoControls=mutableListOf<android.widget.Button>()
    fun snapshot() = JSONObject().put("sessionId",session).put("workspaceId",workspace).put("document",document)
        .put("nativeQuery",query).put("nativePage",page ?: JSONObject.NULL).put("nativeValues",values).put("nativeDirty",localDirty).put("nativeCategory",categoryIndex)
        .put("nativePast",JSONArray(past.toList())).put("nativeFuture",JSONArray(future.toList())).put("nativeRaw",rawDraft)
    private fun retain() { (activity.application as SaveApplication).activeEditor=snapshot() }
    private fun isV2() = document.optInt("schemaVersion")==2
    private fun state(): JSONObject = page?.optJSONObject("state") ?: document.optJSONObject("state") ?: JSONObject()
    private fun dirty() = localDirty || state().optBoolean("dirty")
    fun render(parent: LinearLayout) {
        saveControls.clear(); undoControls.clear(); redoControls.clear()
        lastParent=parent
        ui.label(parent,document.optString("title","存档编辑器"),25,ui.foreground,true)
        ui.space(parent,8); ui.label(parent,document.optString("description"),12,ui.muted); ui.space(parent,16)
        val state=state()
        ui.card(parent,ui.tint) { card ->
            ui.label(card,if(dirty()) "有未保存的修改" else "工作副本已就绪",17,ui.foreground,true)
            if(isV2()) ui.label(card,"${state.optInt("changeCount")} 项修改 · ${state.optInt("undoCount")} 步可撤销",12,ui.muted)
            saveControls.add(ui.button(card,"保存到工作副本",true) { confirmSave() }.apply { isEnabled=dirty() })
            if(isV2()) {
                ui.button(card,"撤销") { history("undo") }.isEnabled=state.optInt("undoCount")>0
                ui.button(card,"重做") { history("redo") }.isEnabled=state.optInt("redoCount")>0
                ui.button(card,"查看修改记录") { changes() }
            } else {
                undoControls.add(ui.button(card,"撤销") { localHistory(false) }.apply { isEnabled=past.isNotEmpty() })
                redoControls.add(ui.button(card,"重做") { localHistory(true) }.apply { isEnabled=future.isNotEmpty() })
                ui.button(card,"查看修改记录") { localChanges() }
                ui.button(card,"放弃全部未保存修改") {
                    AlertDialog.Builder(activity).setTitle("放弃当前修改？").setMessage("将恢复到最近保存的工作副本。").setNegativeButton("继续编辑",null).setPositiveButton("恢复") { _,_ ->
                        runner("重新读取工作副本",{ NativeEngine.read(session) }) { fresh -> document=fresh; replaceValues(fresh.optJSONObject("values") ?: JSONObject()); localDirty=false; past.clear(); future.clear(); clearRaw(); retain(); redraw() }
                    }.show()
                }.isEnabled=localDirty
            }
            ui.button(card,"导出工作区 ZIP") { export() }
        }
        val categories=document.optJSONArray("categories") ?: JSONArray()
        if(categories.length()==0) { ui.label(parent,document.optString("message","当前没有可编辑字段"),14,ui.muted); return }
        categoryIndex=categoryIndex.coerceIn(0,categories.length()-1)
        if(query.optString("categoryId").isBlank()) query.put("categoryId",categories.getJSONObject(categoryIndex).getString("id"))
        val choices=Spinner(activity)
        val labels=ArrayList<String>()
        for(i in 0 until categories.length()) {
            val cat=categories.getJSONObject(i)
            labels.add(listOf(cat.optString("slot"),cat.optString("group"),cat.optString("name")).filter { it.isNotBlank() }.joinToString(" · "))
        }
        choices.adapter=ArrayAdapter(activity,android.R.layout.simple_spinner_dropdown_item,labels)
        choices.setSelection(categoryIndex,false)
        parent.addView(choices,LinearLayout.LayoutParams(-1,ui.dp(52)))
        choices.onItemSelectedListener=object: AdapterView.OnItemSelectedListener {
            override fun onNothingSelected(parent: AdapterView<*>?) {}
            override fun onItemSelected(parentView: AdapterView<*>?,view: View?,position: Int,id: Long) {
                if(position==categoryIndex) return
                categoryIndex=position; v1Offset=0
                query=JSONObject().put("categoryId",categories.getJSONObject(position).getString("id")).put("offset",0).put("limit",30)
                page=null; retain()
                if(isV2()) loadPage() else redraw()
            }
        }
        ui.space(parent,16)
        if(isV2()) {
            if(page==null) { ui.button(parent,"读取此分类",true) { loadPage() }; loadPage() }
            else renderPage(parent,page!!)
        } else renderV1(parent,categories.getJSONObject(categoryIndex))
        retain()
    }
    private fun loadPage() {
        val q=JSONObject(query.toString())
        val parts=mutableListOf("categoryId="+url(q.optString("categoryId")),"offset="+q.optInt("offset"),"limit="+q.optInt("limit",30))
        if(q.optString("search").isNotBlank()) parts.add("q="+url(q.optString("search")))
        if(q.optString("filter").isNotBlank()) parts.add("filter="+url(q.optString("filter")))
        q.optJSONObject("params")?.let { parameters -> for(key in parameters.keys()) parts.add(url(key)+"="+url(parameters.optString(key))) }
        runner("读取模块分页",{ NativeEngine.call(session,"GET","/xcsave/editor/page?"+parts.joinToString("&")) }) { result ->
            page=result; document.put("state",result.optJSONObject("state")); retain(); redraw()
        }
    }
    private fun invocation(row: String="",action: String="") = JSONObject().put("workspaceId",workspace).put("revision",state().optString("revision"))
        .put("query",JSONObject(query.toString())).put("rowId",row).put("actionId",action).put("values",JSONObject())
    private fun renderPage(parent: LinearLayout,page: JSONObject) {
        val search=ui.field(parent,"搜索此分类",query.optString("search"))
        ui.button(parent,"搜索") { query.put("search",search.text.toString().take(512)).put("offset",0); loadPage() }
        val filters=page.optJSONArray("filters") ?: JSONArray()
        if(filters.length()>0) {
            val spinner=Spinner(activity); val names=mutableListOf("全部"); val ids=mutableListOf("")
            for(i in 0 until filters.length()) { names.add(filters.getJSONObject(i).getString("label")); ids.add(filters.getJSONObject(i).getString("value")) }
            spinner.adapter=ArrayAdapter(activity,android.R.layout.simple_spinner_dropdown_item,names)
            val selected=ids.indexOf(query.optString("filter")).coerceAtLeast(0); spinner.setSelection(selected,false)
            spinner.onItemSelectedListener=object: AdapterView.OnItemSelectedListener { override fun onNothingSelected(p: AdapterView<*>?) {}; override fun onItemSelected(p: AdapterView<*>?,v: View?,pos: Int,id: Long) { if(ids[pos]!=query.optString("filter")) { query.put("filter",ids[pos]).put("offset",0); loadPage() } } }
            parent.addView(spinner)
        }
        ui.space(parent,12)
        val note=page.optString("note"); if(note.isNotBlank()) { ui.label(parent,note,13,ui.muted); ui.space(parent,12) }
        commands(parent,page.optJSONArray("actions") ?: JSONArray(),"")
        val rows=page.optJSONArray("rows") ?: JSONArray()
        for(i in 0 until rows.length()) {
            val row=rows.getJSONObject(i)
            ui.card(parent) { card ->
                ui.label(card,row.optString("title"),18,ui.foreground,true)
                if(row.optString("description").isNotBlank()) ui.label(card,row.optString("description"),13,ui.muted)
                val properties=row.optJSONArray("properties") ?: JSONArray()
                for(j in 0 until properties.length()) { val prop=properties.getJSONObject(j); ui.label(card,prop.optString("label")+"  "+prop.optString("value"),13,ui.muted) }
                commands(card,row.optJSONArray("actions") ?: JSONArray(),row.optString("id"))
            }
        }
        if(rows.length()==0) ui.label(parent,"此分类当前没有数据",14,ui.muted)
        val offset=page.optInt("offset"); val total=page.optInt("total"); val limit=page.optInt("limit",30)
        ui.label(parent,"${if(total==0) 0 else offset+1}–${minOf(offset+rows.length(),total)} / $total",12,ui.muted)
        ui.button(parent,"上一页") { query.put("offset",maxOf(0,offset-limit)); loadPage() }.isEnabled=offset>0
        ui.button(parent,"下一页") { query.put("offset",offset+limit); loadPage() }.isEnabled=offset+rows.length()<total
    }
    private fun commands(parent: LinearLayout,actions: JSONArray,row: String) {
        for(i in 0 until actions.length()) {
            val command=actions.getJSONObject(i)
            val disabled=command.optString("disabled")
            ui.button(parent,command.optString("label")) {
                val target=command.optJSONObject("target")
                if(target!=null) { query=JSONObject(target.toString()); val cats=document.optJSONArray("categories") ?: JSONArray(); for(j in 0 until cats.length()) if(cats.getJSONObject(j).optString("id")==query.optString("categoryId")) categoryIndex=j; loadPage() }
                else commandDialog(command,row)
            }.isEnabled=disabled.isEmpty()
            if(disabled.isNotEmpty()) ui.label(parent,disabled,12,ui.muted)
        }
    }
    private fun commandDialog(command: JSONObject,row: String) {
        val container=ui.column(20)
        val draft=JSONObject(command.optJSONObject("values")?.toString() ?: "{}")
        val fields=command.optJSONArray("fields") ?: JSONArray()
        val validators=mutableListOf<()->Unit>()
        val readers=mutableMapOf<String,()->Any>()
        val confirm=command.optString("confirm")
        if(confirm.isNotBlank()) ui.label(container,confirm,14,ui.muted)
        for(i in 0 until fields.length()) {
            val field=fields.getJSONObject(i); val id=field.getString("id")
            if(field.optString("picker")=="catalog") {
                ui.label(container,field.optString("label"),14,ui.foreground,true)
                val chosen=ui.label(container,draft.optString(id,"尚未选择"),14,ui.muted)
                ui.button(container,"搜索目录并选择") { options(command,row,field.getString("id"),draft,chosen) }
                readers[id]={ draft.optString(id) }
                validators.add { require(draft.optString(id).isNotBlank()) { "请选择 ${field.optString("label")}" } }
            } else if(field.optString("picker") in setOf("file","open-file","directory","folder","save-file")) {
                ui.label(container,field.optString("label"),14,ui.foreground,true)
                val selected=ui.label(container,"尚未选择文件",12,ui.muted)
                ui.button(container,"通过系统文件选择器选择") {
                    activity.pickEditorResource(field.optString("picker")) { path -> draft.put(id,path); selected.text="已选择："+File(path).name }
                }
                readers[id]={ draft.optString(id) }
                validators.add { require(draft.optString(id).isNotBlank()) { "请选择 ${field.optString("label")}" } }
            } else {
                val reader=field(container,field,draft) { _,_ -> }
                readers[id]=reader
                validators.add { validate(field,reader()) }
            }
        }
        val scroll=android.widget.ScrollView(activity).apply { addView(container) }
        val dialog=AlertDialog.Builder(activity).setTitle(command.optString("label")).setView(scroll).setNegativeButton("取消",null).setPositiveButton("确认",null).create()
        dialog.setOnShowListener { dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
            try {
                validators.forEach { it() }
                val args=JSONObject(); for((id,read) in readers) args.put(id,read())
                val payload=invocation(row,command.getString("id")).put("values",args)
                dialog.dismiss()
                runner("应用编辑操作",{ NativeEngine.call(session,"POST","/xcsave/editor/action",payload) }) { result -> updateFrom(result); activity.flushEditorExports { loadPage() } }
            } catch(error: Exception) { activity.toast(error.message ?: "请检查输入") }
        } }
        dialog.show()
    }
    private fun options(command: JSONObject,row: String,id: String,draft: JSONObject,label: android.widget.TextView) {
        val column=ui.column(20); val search=ui.field(column,"搜索目录"); val results=ui.column(); column.addView(results)
        val dialog=AlertDialog.Builder(activity).setTitle("选择选项").setView(android.widget.ScrollView(activity).apply { addView(column) }).setNegativeButton("关闭",null).create()
        var offset=0
        fun fetch() {
            val input=invocation(row,command.getString("id")).put("fieldId",id).put("search",search.text.toString().take(512)).put("offset",offset).put("values",draft)
            runner("读取可选项目",{ NativeEngine.call(session,"POST","/xcsave/editor/options",input) }) { response ->
                results.removeAllViews(); val options=response.optJSONArray("options") ?: JSONArray()
                for(i in 0 until options.length()) { val value=options.getJSONObject(i); ui.button(results,value.optString("label")) { draft.put(id,value.getString("value")); label.text=value.optString("label"); dialog.dismiss() } }
                val total=response.optInt("total")
                ui.label(results,"${offset+options.length()} / $total",12,ui.muted)
                if(offset>0) ui.button(results,"上一页") { offset=maxOf(0,offset-50); fetch() }
                if(offset+options.length()<total) ui.button(results,"下一页") { offset+=options.length(); fetch() }
            }
        }
        ui.button(column,"搜索") { offset=0; fetch() }; dialog.show(); fetch()
    }
    private fun renderV1(parent: LinearLayout,category: JSONObject) {
        if(category.optString("description").isNotBlank()) ui.label(parent,category.optString("description"),14,ui.muted)
        val fields=category.optJSONArray("fields") ?: document.optJSONArray("fields") ?: JSONArray()
        val maximum=minOf(v1Offset+60,fields.length())
        for(i in v1Offset until maximum) {
            val field=fields.getJSONObject(i)
            if(!condition(field.optJSONObject("visibleWhen"))) continue
            val card=ui.card(parent) {}
            field(card,field,values) { id,value ->
                if(values.opt(id)?.toString()!=value.toString()) {
                    pushHistory(); values.put(id,value); localDirty=values.toString()!=document.optJSONObject("values")?.toString(); retain(); refreshControls()
                    if((field.optString("type") in listOf("boolean","select")) && hasDependent(id)) redraw()
                }
            }
        }
        if(v1Offset>0) ui.button(parent,"上一页字段") { v1Offset=maxOf(0,v1Offset-60); redraw() }
        if(maximum<fields.length()) ui.button(parent,"下一页字段") { v1Offset+=60; redraw() }
        val actions=category.optJSONArray("actions") ?: JSONArray()
        for(i in 0 until actions.length()) {
            val action=actions.getJSONObject(i)
            ui.button(parent,action.optString("label")) {
                fun apply() { pushHistory(); val changes=action.getJSONObject("set"); for(key in changes.keys()) values.put(key,changes.get(key)); localDirty=true; clearRaw(); retain(); redraw() }
                if(action.optString("confirm").isBlank()) apply() else AlertDialog.Builder(activity).setTitle(action.optString("label")).setMessage(action.optString("confirm")).setNegativeButton("取消",null).setPositiveButton("确认") { _,_ -> apply() }.show()
            }
        }
        ui.button(parent,"保存当前修改",true) { confirmSave() }
    }
    private fun condition(rule: JSONObject?): Boolean = rule==null || values.opt(rule.optString("field"))?.toString()==rule.opt("equals")?.toString()
    private fun field(parent: LinearLayout,field: JSONObject,data: JSONObject,changed: (String,Any)->Unit): ()->Any {
        val id=field.getString("id"); val initial=data.opt(id)
        val fieldLabel=ui.label(parent,field.optString("label",id)+if(field.optString("unit").isNotBlank()) " · "+field.optString("unit") else "",15,ui.foreground,true)
        if(field.optString("help").isNotBlank()) ui.label(parent,field.optString("help"),12,ui.muted)
        val writable=!field.optBoolean("readOnly") && condition(field.optJSONObject("enabledWhen"))
        when(field.optString("type")) {
            "boolean" -> {
                val check=CheckBox(activity).apply { text="启用"; setTextColor(ui.foreground); isChecked=data.optBoolean(id); isEnabled=writable }
                check.id=View.generateViewId(); fieldLabel.labelFor=check.id
                parent.addView(check); check.setOnCheckedChangeListener { _,value -> changed(id,value) }; return { check.isChecked }
            }
            "select" -> {
                val choices=field.optJSONArray("options") ?: JSONArray()
                val options=(0 until choices.length()).map { choices.getJSONObject(it) }
                val spinner=Spinner(activity); spinner.adapter=ArrayAdapter(activity,android.R.layout.simple_spinner_dropdown_item,options.map { it.optString("label") })
                spinner.id=View.generateViewId(); fieldLabel.labelFor=spinner.id
                spinner.setSelection(options.indexOfFirst { it.optString("value")==initial?.toString() }.coerceAtLeast(0),false); spinner.isEnabled=writable; parent.addView(spinner)
                spinner.onItemSelectedListener=object: AdapterView.OnItemSelectedListener { override fun onNothingSelected(p: AdapterView<*>?) {}; override fun onItemSelected(p: AdapterView<*>?,v: View?,position: Int,row: Long) { val value=options[position].optString("value"); if(writable && data.optString(id)!=value) changed(id,value) } }
                return { options.getOrNull(spinner.selectedItemPosition)?.optString("value").orEmpty() }
            }
            else -> {
                if(field.optString("control")=="multiselect") {
                    var selected=runCatching { val array=JSONArray(initial?.toString() ?: "[]"); (0 until array.length()).map { array.getString(it) }.toMutableSet() }.getOrDefault(mutableSetOf())
                    val label=ui.label(parent,selected.joinToString(", "),13,ui.muted)
                    ui.button(parent,"选择多个项目") {
                        val options=field.optJSONArray("options") ?: JSONArray(); val names=Array(options.length()) { options.getJSONObject(it).getString("label") }; val ids=Array(options.length()) { options.getJSONObject(it).getString("value") }
                        val checked=BooleanArray(ids.size) { ids[it] in selected }; val next=selected.toMutableSet()
                        AlertDialog.Builder(activity).setTitle(field.optString("label")).setMultiChoiceItems(names,checked) { _,which,isChecked -> if(isChecked) next.add(ids[which]) else next.remove(ids[which]) }.setNegativeButton("取消",null).setPositiveButton("确定") { _,_ -> selected=next; label.text=selected.joinToString(", "); changed(id,JSONArray(selected.toList()).toString()) }.show()
                    }.isEnabled=writable
                    return { JSONArray(selected.toList()).toString() }
                }
                val type=field.optString("type"); val numeric=type in listOf("integer","number")
                val nativeDraft=data===values
                val input=ui.field(parent,if(numeric) "输入数值" else "输入内容",if(nativeDraft && rawDraft.has(id)) rawDraft.getString(id) else initial?.takeUnless { it==JSONObject.NULL }?.toString().orEmpty(),if(numeric) InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_SIGNED or (if(type=="number") InputType.TYPE_NUMBER_FLAG_DECIMAL else 0) else InputType.TYPE_CLASS_TEXT)
                input.id=View.generateViewId(); fieldLabel.labelFor=input.id
                input.isEnabled=writable
                if(field.optInt("maxLength")>0) input.filters=arrayOf(InputFilter.LengthFilter(field.getInt("maxLength")))
                if(field.optString("control")=="textarea") { input.setSingleLine(false); input.maxLines=8; input.minLines=3 }
                fun read(): Any { val text=input.text.toString(); return when(type) { "integer" -> text.toLongOrNull() ?: throw IllegalArgumentException("${field.optString("label")} 需要整数"); "number" -> text.toDoubleOrNull()?.takeIf { it.isFinite() } ?: throw IllegalArgumentException("${field.optString("label")} 需要数值"); else -> text } }
                fun checkInput() {
                    if(nativeDraft) rawDraft.put(id,input.text.toString())
                    runCatching { read().also { validate(field,it) } }.onSuccess { value -> invalid.remove(id); input.error=null; if(writable) changed(id,value) }.onFailure { error -> input.error=error.message; if(nativeDraft) { invalid[id]=error.message.orEmpty(); localDirty=true; retain() } }
                }
                input.addTextChangedListener(object: TextWatcher { override fun beforeTextChanged(s: CharSequence?,start: Int,count: Int,after: Int) {}; override fun onTextChanged(s: CharSequence?,start: Int,before: Int,count: Int) { checkInput(); refreshControls() }; override fun afterTextChanged(s: Editable?) {} })
                if(field.optString("control")=="slider" && field.has("min") && field.has("max")) {
                    val minimum=field.getDouble("min"); val maximum=field.getDouble("max"); val step=field.optDouble("step",if(type=="integer") 1.0 else 0.01)
                    val count=((maximum-minimum)/step).toInt()
                    if(count in 1..100000) {
                        val slider=android.widget.SeekBar(activity).apply { max=count; progress=(((initial as? Number)?.toDouble()?.minus(minimum) ?: 0.0)/step).toInt().coerceIn(0,count); isEnabled=writable }
                        slider.setOnSeekBarChangeListener(object: android.widget.SeekBar.OnSeekBarChangeListener {
                            override fun onStartTrackingTouch(bar: android.widget.SeekBar?) {}
                            override fun onStopTrackingTouch(bar: android.widget.SeekBar?) {}
                            override fun onProgressChanged(bar: android.widget.SeekBar?,progress: Int,fromUser: Boolean) { if(fromUser) { val value=java.math.BigDecimal.valueOf(minimum).add(java.math.BigDecimal.valueOf(step).multiply(java.math.BigDecimal.valueOf(progress.toLong()))); input.setText(if(type=="integer") value.toLong().toString() else value.stripTrailingZeros().toPlainString()) } }
                        }); parent.addView(slider)
                    }
                }
                if(nativeDraft && rawDraft.has(id)) runCatching { read().also { validate(field,it) } }.onFailure { input.error=it.message; invalid[id]=it.message.orEmpty() }
                if(numeric && (field.has("min") || field.has("max"))) ui.label(parent,"范围：${field.opt("min") ?: "不限"} – ${field.opt("max") ?: "不限"}",11,ui.muted)
                return { read() }
            }
        }
    }
    private fun validate(field: JSONObject,value: Any) {
        if(field.optBoolean("required")) require(value.toString().isNotBlank()) { "请填写 ${field.optString("label")}" }
        if(value is Number) {
            if(field.has("min")) require(value.toDouble()>=field.getDouble("min")) { "${field.optString("label")} 低于最小值" }
            if(field.has("max")) require(value.toDouble()<=field.getDouble("max")) { "${field.optString("label")} 超过最大值" }
        }
    }
    private fun confirmSave() {
        AlertDialog.Builder(activity).setTitle("保存到工作副本？").setMessage("仅修改本次编辑的工作副本。原始导入文件不变，导出或传回由你确认。").setNegativeButton("继续编辑",null).setPositiveButton("保存") { _,_ ->
            if(isV2()) runner("保存工作副本",{ NativeEngine.call(session,"POST","/xcsave/editor/save",invocation()) }) { result -> updateFrom(result); loadPage(); activity.toast("工作副本已保存") }
            else {
                val fields=document.optJSONArray("fields") ?: JSONArray()
                try { require(invalid.isEmpty()) { invalid.values.firstOrNull() ?: "请先修正输入" }; for(i in 0 until fields.length()) { val f=fields.getJSONObject(i); if(!f.optBoolean("readOnly")) validate(f,values.opt(f.getString("id")) ?: "") } }
                catch(error: Exception) { activity.showError(error); return@setPositiveButton }
                runner("保存工作副本",{ NativeEngine.call(session,"POST","/xcsave/editor",JSONObject().put("workspaceId",workspace).put("values",values)) }) { result -> document=result; replaceValues(result.optJSONObject("values") ?: values); localDirty=false; past.clear(); future.clear(); clearRaw(); retain(); redraw(); activity.toast("工作副本已保存") }
            }
        }.show()
    }
    private fun history(operation: String) { runner("修改记录",{ NativeEngine.call(session,"POST","/xcsave/editor/history",invocation().put("operation",operation)) }) { result -> updateFrom(result); loadPage() } }
    private fun changes() { runner("读取修改清单",{ NativeEngine.call(session,"POST","/xcsave/editor/changes",invocation()) }) { result ->
        val changes=result.optJSONArray("changes") ?: JSONArray(); val text=StringBuilder()
        for(i in 0 until changes.length()) { val change=changes.getJSONObject(i); text.append(change.optString("title",change.optString("label"))).append("\n").append(change.optString("before")).append(" → ").append(change.optString("after")).append("\n\n") }
        AlertDialog.Builder(activity).setTitle("修改记录").setMessage(text.toString().ifBlank { result.optString("message","目前没有修改记录") }).setPositiveButton("关闭",null).show()
    } }
    private fun updateFrom(result: JSONObject) { result.optJSONObject("state")?.let { document.put("state",it); page?.put("state",it) }; retain() }
    private fun export() {
        if(dirty()) { AlertDialog.Builder(activity).setTitle("请先保存").setMessage("保存工作副本后再导出，可避免遗漏当前修改。").setPositiveButton("知道了",null).show(); return }
        runner("打包工作区",{
            val exported=NativeEngine.export(session); val file=File(exported.getString("path"))
            val imported=file.inputStream().use { activity.store().importStream(exported.optString("name","编辑后工作区.zip"),it) }
            JSONObject().put("id",imported.id)
        }) { result -> share(activity.store().read(result.getString("id"))) }
    }
    fun confirmClose(done: ()->Unit) {
        fun close() { runner("关闭编辑器",{ NativeEngine.close(session) }) { (activity.application as SaveApplication).activeEditor=null; done() } }
        if(dirty()) AlertDialog.Builder(activity).setTitle("放弃未保存的修改？").setMessage("已保存的工作副本仍在当前会话中。关闭后如需保留结果，请先导出。").setNegativeButton("继续编辑",null).setPositiveButton("关闭") { _,_ -> close() }.show() else close()
    }
    private fun replaceValues(next: JSONObject) { val source=JSONObject(next.toString()); val keys=values.keys().asSequence().toList(); keys.forEach { values.remove(it) }; for(key in source.keys()) values.put(key,source.get(key)) }
    private fun pushHistory() { past.addLast(values.toString()); while(past.size>100) past.removeFirst(); future.clear() }
    private fun refreshControls() { saveControls.forEach { it.isEnabled=dirty() && invalid.isEmpty() }; if(!isV2()) { undoControls.forEach { it.isEnabled=past.isNotEmpty() }; redoControls.forEach { it.isEnabled=future.isNotEmpty() } } }
    private fun clearRaw() { rawDraft.keys().asSequence().toList().forEach { rawDraft.remove(it) }; invalid.clear() }
    private fun localHistory(redo: Boolean) {
        val source=if(redo) future else past; val destination=if(redo) past else future
        if(source.isEmpty()) return
        destination.addLast(values.toString()); replaceValues(JSONObject(source.removeLast())); clearRaw()
        localDirty=values.toString()!=document.optJSONObject("values")?.toString(); retain(); redraw()
    }
    private fun localChanges() {
        val original=document.optJSONObject("values") ?: JSONObject()
        val fields=document.optJSONArray("fields") ?: JSONArray()
        val names=linkedMapOf<String,String>(); for(i in 0 until fields.length()) { val f=fields.getJSONObject(i); names[f.getString("id")]=f.optString("label") }
        val changed=values.keys().asSequence().filter { values.opt(it)?.toString()!=original.opt(it)?.toString() }.map { key -> "${names[key] ?: key}\n${original.opt(key)} → ${values.opt(key)}" }.toList()
        AlertDialog.Builder(activity).setTitle("未保存的修改").setMessage(changed.joinToString("\n\n").ifBlank { "当前没有修改" }).setPositiveButton("关闭",null).show()
    }
    private fun hasDependent(id: String): Boolean {
        val fields=document.optJSONArray("fields") ?: JSONArray()
        for(i in 0 until fields.length()) { val f=fields.getJSONObject(i); if(f.optJSONObject("visibleWhen")?.optString("field")==id || f.optJSONObject("enabledWhen")?.optString("field")==id) return true }
        return false
    }
    private fun url(value: String) = URLEncoder.encode(value,"UTF-8")
}

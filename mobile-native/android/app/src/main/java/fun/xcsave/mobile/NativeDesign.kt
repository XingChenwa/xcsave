package `fun`.xcsave.mobile

import android.app.Activity
import android.content.res.Configuration
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.view.Gravity
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView

class NativeDesign(val activity: Activity) {
    val dark = activity.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES
    val background = Color.parseColor(if(dark) "#101A19" else "#F5F7F4")
    val surface = Color.parseColor(if(dark) "#1A2825" else "#FFFFFF")
    val foreground = Color.parseColor(if(dark) "#EDF5EF" else "#173C34")
    val muted = Color.parseColor(if(dark) "#A6BEB4" else "#667970")
    val accent = Color.parseColor(if(dark) "#80DEC2" else "#167D69")
    val tint = Color.parseColor(if(dark) "#213D35" else "#E7F4ED")
    val border = Color.parseColor(if(dark) "#30413A" else "#E5EBE5")
    fun dp(value: Int) = (value*activity.resources.displayMetrics.density+0.5f).toInt()
    fun rounded(color: Int,radius: Int=20,stroke: Boolean=false) = GradientDrawable().apply {
        setColor(color); cornerRadius=dp(radius).toFloat(); if(stroke) setStroke(dp(1),border)
    }
    fun column(padding: Int=0) = LinearLayout(activity).apply { orientation=LinearLayout.VERTICAL; setPadding(dp(padding),dp(padding),dp(padding),dp(padding)) }
    fun row() = LinearLayout(activity).apply { orientation=LinearLayout.HORIZONTAL; gravity=Gravity.CENTER_VERTICAL }
    fun text(value: String,size: Int=15,color: Int=foreground,bold: Boolean=false) = TextView(activity).apply {
        text=value; textSize=size.toFloat(); setTextColor(color); setLineSpacing(dp(3).toFloat(),1f)
        if(bold) typeface=Typeface.create("sans-serif",Typeface.BOLD)
    }
    fun label(parent: LinearLayout,value: String,size: Int=15,color: Int=foreground,bold: Boolean=false): TextView {
        val view=text(value,size,color,bold); parent.addView(view); return view
    }
    fun space(parent: LinearLayout,height: Int=12) { parent.addView(View(activity),LinearLayout.LayoutParams(1,dp(height))) }
    fun card(parent: LinearLayout,color: Int=surface,block: (LinearLayout)->Unit): LinearLayout {
        val card=column(20); card.background=rounded(color,24,true)
        parent.addView(card,LinearLayout.LayoutParams(-1,-2).apply { bottomMargin=dp(14) })
        block(card); return card
    }
    fun button(parent: LinearLayout,title: String,primary: Boolean=false,action: ()->Unit): Button {
        val button=Button(activity).apply {
            text=title; textSize=14f; isAllCaps=false; minHeight=dp(48); minimumHeight=dp(48)
            setPadding(dp(15),dp(8),dp(15),dp(8)); background=rounded(if(primary) accent else tint,14)
            setTextColor(if(primary) if(dark) Color.parseColor("#0C3025") else Color.WHITE else accent)
            setOnClickListener { action() }
        }
        parent.addView(button,LinearLayout.LayoutParams(-1,-2).apply { topMargin=dp(10) })
        return button
    }
    fun field(parent: LinearLayout,hint: String,value: String="",input: Int=android.text.InputType.TYPE_CLASS_TEXT): EditText {
        val edit=EditText(activity).apply {
            this.hint=hint; setText(value); textSize=16f; setTextColor(this@NativeDesign.foreground); setHintTextColor(muted)
            inputType=input; maxLines=1; setSingleLine(true)
            setPadding(dp(14),dp(12),dp(14),dp(12)); background=rounded(this@NativeDesign.background,12,true)
        }
        parent.addView(edit,LinearLayout.LayoutParams(-1,-2).apply { topMargin=dp(10) })
        return edit
    }
}

class NativeGlyph(activity: Activity,private val kind: String,private val color: Int) : View(activity) {
    private val paint=Paint(Paint.ANTI_ALIAS_FLAG).apply { this.color=this@NativeGlyph.color; style=Paint.Style.STROKE; strokeWidth=1.8f; strokeCap=Paint.Cap.ROUND; strokeJoin=Paint.Join.ROUND }
    private val path=Path().apply {
        fun line(vararg points: Float) { moveTo(points[0],points[1]); for(i in 2 until points.size step 2) lineTo(points[i],points[i+1]) }
        when(kind) {
            "home" -> { line(3f,11f,12f,3f,21f,11f); line(5f,10f,5f,21f,10f,21f,10f,15f,14f,15f,14f,21f,19f,21f,19f,10f) }
            "saves" -> { line(3f,7f,3f,20f,21f,20f,21f,7f,12f,7f,10f,4f,3f,4f,3f,7f); line(8f,13f,16f,13f) }
            "modules" -> { addRoundRect(3f,3f,10f,10f,1f,1f,Path.Direction.CW); addRoundRect(14f,3f,21f,10f,1f,1f,Path.Direction.CW); addRoundRect(3f,14f,10f,21f,1f,1f,Path.Direction.CW); line(14f,17.5f,21f,17.5f); line(17.5f,14f,17.5f,21f) }
            "devices" -> { addRoundRect(3f,4f,21f,17f,2f,2f,Path.Direction.CW); line(8f,21f,16f,21f); line(12f,17f,12f,21f); addCircle(17f,13f,0.8f,Path.Direction.CW) }
            "account" -> { addCircle(12f,7f,4f,Path.Direction.CW); moveTo(4f,21f); cubicTo(4f,12f,20f,12f,20f,21f) }
            else -> { line(8f,5f,15f,12f,8f,19f) }
        }
    }
    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        canvas.save(); canvas.scale(width/24f,height/24f)
        canvas.drawPath(path,paint)
        canvas.restore()
    }
}

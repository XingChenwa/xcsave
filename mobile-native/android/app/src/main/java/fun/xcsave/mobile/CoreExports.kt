package `fun`.xcsave.mobile

import android.content.Context
import android.net.Uri
import org.json.JSONObject
import java.io.File
import java.util.UUID

/** Read-only sharing of already-created core exports, without a second copy. */
object CoreExports {
    fun validate(context: Context,path: String): File {
        val root=File(context.filesDir,"native-console/console/exports").canonicalFile
        val file=File(path).canonicalFile
        require(file.toPath().startsWith(root.toPath()) && file!=root && file.isFile && file.length()>0) { "导出文件不在已知主机导出目录中" }
        var component=File(path).absoluteFile
        while(true) { require(!java.nio.file.Files.isSymbolicLink(component.toPath())) { "导出文件不能使用符号链接" }; if(component.canonicalFile==root) break; component=component.parentFile ?: error("导出路径无效") }
        return file
    }
    fun register(context: Context,path: String,name: String): Uri {
        val file=validate(context,path)
        val id=UUID.randomUUID().toString().replace("-","")
        val safeName=name.replace(Regex("[\\\\/\\p{Cntrl}]"),"_").take(200).ifBlank { file.name }
        val data=JSONObject().put("path",file.canonicalPath).put("name",safeName).put("size",file.length()).put("modified",file.lastModified()).put("created",System.currentTimeMillis())
        check(context.getSharedPreferences("native-export-shares",Context.MODE_PRIVATE).edit().putString(id,data.toString()).commit())
        return Uri.Builder().scheme("content").authority(context.packageName+".share").appendPath("export").appendPath(id).appendPath(safeName).build()
    }
    fun resolve(context: Context,id: String): Pair<File,String> {
        require(id.matches(Regex("^[a-f0-9]{32}$")))
        val text=context.getSharedPreferences("native-export-shares",Context.MODE_PRIVATE).getString(id,null) ?: error("分享已失效，请重新导出")
        val data=JSONObject(text)
        require(System.currentTimeMillis()-data.getLong("created") in 0..24*60*60*1000L) { "分享已到期，请重新打开分享" }
        val file=validate(context,data.getString("path"))
        require(file.length()==data.getLong("size") && file.lastModified()==data.getLong("modified")) { "导出文件已变化，请重新生成" }
        return file to data.getString("name")
    }
}

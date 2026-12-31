package `fun`.xcsave.mobile

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import org.json.JSONObject
import java.io.File
import java.io.InputStream
import java.security.MessageDigest
import java.util.UUID

data class SaveDocument(val id: String,val name: String,val size: Long,val created: Long,val sha256: String) {
    fun json() = JSONObject().put("id",id).put("name",name).put("size",size).put("created",created).put("sha256",sha256)
}

class DocumentStore(private val context: Context) {
    val root = File(context.filesDir,"native-documents").apply { mkdirs() }
    val idPattern = Regex("^[a-f0-9]{32}$")
    private fun folder(id: String): File {
        require(idPattern.matches(id)) { "存档标识无效" }
        val folder = File(root,id)
        require(folder.canonicalFile.parentFile == root.canonicalFile) { "存档路径无效" }
        return folder
    }
    fun read(id: String): SaveDocument {
        val file = File(folder(id),"metadata.json")
        require(file.isFile && file.length() <= 8192) { "存档信息不可用" }
        val data = JSONObject(file.readText())
        require(data.getString("id") == id)
        val content = dataFile(id)
        return SaveDocument(id,data.getString("name"),content.length(),data.getLong("created"),data.optString("sha256"))
    }
    fun dataFile(id: String): File {
        val parent = folder(id)
        val file = File(parent,"data")
        require(file.isFile && file.canonicalFile.parentFile == parent.canonicalFile) { "存档文件不可用" }
        return file
    }
    @Synchronized fun list(): List<SaveDocument> = root.listFiles().orEmpty().filter { it.isDirectory && idPattern.matches(it.name) }
        .map { read(it.name) }.sortedByDescending { it.created }
    fun importUri(uri: Uri,operation: Operation? = null,onProgress: (Long)->Unit = {}): SaveDocument {
        require(uri.scheme == "content") { "请选择系统文件选择器提供的文件" }
        var name = "导入存档.bin"
        context.contentResolver.query(uri,arrayOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE),null,null,null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val n = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (n >= 0) name = cursor.getString(n).orEmpty().ifBlank { name }
                val size = cursor.getColumnIndex(OpenableColumns.SIZE)
                if (size >= 0 && !cursor.isNull(size)) require(cursor.getLong(size) <= LIMIT) { "请选择不超过 512 MB 的文件" }
            }
        }
        val input = context.contentResolver.openInputStream(uri) ?: error("无法打开所选文件")
        return input.use { importStream(name,it,operation,onProgress) }
    }
    @Synchronized fun importStream(name: String,input: InputStream,operation: Operation? = null,onProgress: (Long)->Unit = {}): SaveDocument {
        val safeName = name.replace(Regex("[\\\\/\\p{Cntrl}]"),"_").take(200).ifBlank { "存档.bin" }
        val id = UUID.randomUUID().toString().replace("-","")
        val pending = File(root,"$id.pending")
        check(pending.mkdir()) { "无法创建存档目录" }
        var committed = false
        try {
            var total = 0L
            val digest = MessageDigest.getInstance("SHA-256")
            File(pending,"data").outputStream().use { output ->
                val buffer = ByteArray(128*1024)
                while (true) {
                    operation?.check()
                    val count = input.read(buffer)
                    if (count < 0) break
                    total += count
                    require(total <= LIMIT) { "文件超过 512 MB" }
                    output.write(buffer,0,count); digest.update(buffer,0,count); onProgress(total)
                }
                output.fd.sync()
            }
            require(total > 0) { "所选文件为空" }
            val doc = SaveDocument(id,safeName,total,System.currentTimeMillis(),digest.digest().joinToString("") { "%02x".format(it) })
            File(pending,"metadata.json").writeText(doc.json().toString())
            check(pending.renameTo(folder(id))) { "无法保存导入文件" }
            committed = true
            return doc
        } finally {
            if (!committed) { File(pending,"data").delete(); File(pending,"metadata.json").delete(); pending.delete() }
        }
    }
    @Synchronized fun rename(id: String,name: String): SaveDocument {
        val old = read(id)
        val clean = name.trim()
        require(clean.isNotEmpty() && clean.length <= 200 && !clean.contains(Regex("[\\\\/\\p{Cntrl}]"))) { "文件名无效" }
        val updated = old.copy(name=clean)
        val temp = File(folder(id),"metadata.pending")
        temp.writeText(updated.json().toString())
        check(temp.renameTo(File(folder(id),"metadata.json"))) { "重命名失败" }
        return updated
    }
    @Synchronized fun delete(id: String) {
        read(id)
        val directory = folder(id)
        check(File(directory,"data").delete()) { "无法删除存档文件" }
        File(directory,"metadata.json").delete()
        check(directory.delete()) { "存档目录仍有额外文件，请检查" }
    }
    fun shareUri(doc: SaveDocument): Uri = Uri.Builder().scheme("content").authority(context.packageName+".share")
        .appendPath("document").appendPath(doc.id).appendPath(doc.name).build()
    private fun legacy(): List<File> {
        val legacy=File(context.filesDir,"profile/mobile-documents")
        if(!legacy.isDirectory || !legacy.canonicalFile.toPath().startsWith(context.filesDir.canonicalFile.toPath()) || java.nio.file.Files.isSymbolicLink(legacy.toPath()) || java.nio.file.Files.isSymbolicLink(legacy.parentFile!!.toPath())) return emptyList()
        val migrated=context.getSharedPreferences("native-legacy-imports",Context.MODE_PRIVATE).getStringSet("ids",emptySet()).orEmpty()
        return legacy.listFiles().orEmpty().filter { folder ->
            folder.isDirectory && idPattern.matches(folder.name) && folder.name !in migrated && folder.canonicalFile.parentFile==legacy.canonicalFile &&
                !java.nio.file.Files.isSymbolicLink(folder.toPath()) &&
                File(folder,"metadata.json").let { it.isFile && it.length()<=8192 && !java.nio.file.Files.isSymbolicLink(it.toPath()) } &&
                File(folder,"data").let { it.isFile && it.length() in 1..LIMIT && !java.nio.file.Files.isSymbolicLink(it.toPath()) }
        }
    }
    fun legacyCount() = legacy().size
    @Synchronized fun importLegacy(operation: Operation?): Int {
        val prefs=context.getSharedPreferences("native-legacy-imports",Context.MODE_PRIVATE)
        val copied=prefs.getStringSet("ids",emptySet()).orEmpty().toMutableSet()
        var count=0
        for(legacyFolder in legacy()) {
            operation?.check()
            val metadata=JSONObject(File(legacyFolder,"metadata.json").readText())
            require(metadata.getString("id")==legacyFolder.name) { "旧版存档信息无效" }
            val doc=File(legacyFolder,"data").inputStream().use { importStream(metadata.getString("name"),it,operation) }
            val seconds=metadata.optLong("createdAt")
            if(seconds>0 && seconds<Long.MAX_VALUE/1000) File(folder(doc.id),"metadata.json").writeText(doc.copy(created=seconds*1000).json().toString())
            copied.add(legacyFolder.name)
            check(prefs.edit().putStringSet("ids",copied).commit()) { "旧版文件已复制，但迁移记录无法保存" }
            count++
        }
        return count
    }
    companion object { const val LIMIT = 512L*1024*1024 }
}

class DocumentShareProvider : ContentProvider() {
    override fun onCreate() = true
    private fun store() = (context!!.applicationContext as SaveApplication).documents
    private fun payload(uri: Uri): Pair<File,String> {
        require(uri.pathSegments.size==3) { "无效的分享链接" }
        if(uri.pathSegments[0]=="export") return CoreExports.resolve(context!!,uri.pathSegments[1])
        require(uri.pathSegments[0]=="document") { "无效的分享链接" }
        val document=store().read(uri.pathSegments[1])
        return store().dataFile(document.id) to document.name
    }
    override fun getType(uri: Uri) = if (payload(uri).second.endsWith(".zip",true)) "application/zip" else "application/octet-stream"
    override fun openFile(uri: Uri,mode: String): ParcelFileDescriptor {
        require(mode == "r") { "分享文件只读" }
        return ParcelFileDescriptor.open(payload(uri).first,ParcelFileDescriptor.MODE_READ_ONLY)
    }
    override fun query(uri: Uri,projection: Array<out String>?,selection: String?,selectionArgs: Array<out String>?,sortOrder: String?): Cursor {
        val (file,name)=payload(uri)
        val columns = projection ?: arrayOf(OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE)
        val cursor = MatrixCursor(columns)
        cursor.addRow(columns.map<String,Any?> { when(it) { OpenableColumns.DISPLAY_NAME -> name; OpenableColumns.SIZE -> file.length(); else -> null } }.toTypedArray())
        return cursor
    }
    override fun insert(uri: Uri,values: ContentValues?): Uri? = throw UnsupportedOperationException()
    override fun update(uri: Uri,values: ContentValues?,selection: String?,selectionArgs: Array<out String>?) = throw UnsupportedOperationException()
    override fun delete(uri: Uri,selection: String?,selectionArgs: Array<out String>?) = throw UnsupportedOperationException()
}

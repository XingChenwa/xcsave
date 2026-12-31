package `fun`.xcsave.mobile

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import java.io.File
import java.util.UUID

/** Copies only a user-granted document tree into a private bounded workspace. */
object NativeFileAccess {
    fun copyTree(context: Context,tree: Uri,operation: Operation): File {
        require(tree.scheme=="content")
        val destination=File(context.filesDir,"native-picker/"+UUID.randomUUID().toString()).apply { mkdirs() }
        var files=0; var bytes=0L
        fun walk(documentId: String,parent: File,depth: Int) {
            require(depth<=16) { "所选目录层级过深" }
            val children=DocumentsContract.buildChildDocumentsUriUsingTree(tree,documentId)
            context.contentResolver.query(children,arrayOf(DocumentsContract.Document.COLUMN_DOCUMENT_ID,DocumentsContract.Document.COLUMN_DISPLAY_NAME,DocumentsContract.Document.COLUMN_MIME_TYPE),null,null,null)?.use { cursor ->
                while(cursor.moveToNext()) {
                    operation.check(); require(++files<=8192) { "所选目录文件过多" }
                    val id=cursor.getString(0); val name=cursor.getString(1)
                    require(name.isNotBlank() && name.length<=240 && !name.contains(Regex("[\\\\/\\p{Cntrl}]")) && name !in setOf(".","..")) { "目录包含无效文件名" }
                    val target=File(parent,name)
                    require(target.canonicalFile.parentFile==parent.canonicalFile && !target.exists()) { "目录包含重复路径" }
                    if(cursor.getString(2)==DocumentsContract.Document.MIME_TYPE_DIR) {
                        check(target.mkdir()); walk(id,target,depth+1)
                    } else {
                        val source=DocumentsContract.buildDocumentUriUsingTree(tree,id)
                        context.contentResolver.openInputStream(source)?.use { input -> target.outputStream().use { out ->
                            val buffer=ByteArray(131072)
                            while(true) { operation.check(); val n=input.read(buffer); if(n<0) break; bytes+=n; require(bytes<=DocumentStore.LIMIT) { "所选目录超过 512 MB" }; out.write(buffer,0,n) }
                        } } ?: error("无法读取所选目录中的文件")
                    }
                }
            } ?: error("无法读取所选目录")
        }
        walk(DocumentsContract.getTreeDocumentId(tree),destination,0)
        return destination
    }
}

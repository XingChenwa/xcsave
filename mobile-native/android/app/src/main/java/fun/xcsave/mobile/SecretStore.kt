package `fun`.xcsave.mobile

interface SecretStore {
    fun read(name: String): String?
    fun write(name: String,value: String)
    fun remove(name: String)
}

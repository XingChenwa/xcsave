package `fun`.xcsave.mobile

import java.util.concurrent.ConcurrentHashMap

/** One PS5 operation can have several concurrent native cloud requests. */
class OperationGroup {
    private val active=ConcurrentHashMap<String,MutableSet<Operation>>()
    private val cancelled=ConcurrentHashMap.newKeySet<String>()
    fun register(id: String,operation: Operation) {
        if(cancelled.contains(id)) { operation.cancel(); throw Cancelled() }
        active.compute(id) { _,set -> (set ?: ConcurrentHashMap.newKeySet<Operation>()).apply { add(operation) } }
        if(cancelled.contains(id)) operation.cancel()
        operation.check()
    }
    fun cancel(id: String) { cancelled.add(id); active[id]?.forEach { it.cancel() } }
    fun finish(id: String,operation: Operation) { active.computeIfPresent(id) { _,set -> set.remove(operation); if(set.isEmpty()) null else set } }
}

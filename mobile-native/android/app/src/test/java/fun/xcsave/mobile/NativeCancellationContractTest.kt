package `fun`.xcsave.mobile

import org.junit.Assert.*
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

class NativeCancellationContractTest {
    @Test fun cancellingConsoleOperationCancelsAllConcurrentRequestsAndRejectsNewOnes() {
        val group=OperationGroup(); val a=Operation(); val b=Operation()
        group.register("console-1",a); group.register("console-1",b)
        group.cancel("console-1")
        assertTrue(a.cancelled.get()); assertTrue(b.cancelled.get())
        val late=Operation()
        assertThrows(Cancelled::class.java) { group.register("console-1",late) }
        assertTrue(late.cancelled.get())
    }
    @Test fun finishingOneParallelRequestCannotUntrackOtherRequestsDuringCancellation() {
        val group=OperationGroup(); val operations=List(24) { Operation() }
        val ready=CountDownLatch(24); val release=CountDownLatch(1)
        val workers=Executors.newFixedThreadPool(24)
        try {
            val tasks=operations.mapIndexed { index,operation -> workers.submit {
                group.register("console-2",operation); ready.countDown(); release.await()
                if(index==0) group.finish("console-2",operation)
            } }
            assertTrue(ready.await(3,TimeUnit.SECONDS)); release.countDown(); tasks.forEach { it.get(3,TimeUnit.SECONDS) }
            group.cancel("console-2")
            assertFalse(operations[0].cancelled.get())
            assertTrue(operations.drop(1).all { it.cancelled.get() })
        } finally { release.countDown(); workers.shutdownNow() }
    }
}

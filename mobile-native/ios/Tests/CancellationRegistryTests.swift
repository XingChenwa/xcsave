import Foundation
import XCTest
#if canImport(XCSave)
@testable import XCSave
#else
@testable import OperationRegistry
#endif

final class CancellationRegistryTests: XCTestCase {
    private func parked() -> Task<Void, Never> {
        Task<Void, Never> {
            do { try await Task.sleep(nanoseconds: 3_600_000_000_000) }
            catch {}
        }
    }

    func testCancelBeforeRegisterDoesNotStartFactory() {
        let registry = CancelledOperationRegistry()
        registry.cancel(operation: "cancelled-before-registration")
        var started = false
        let registration = registry.register(operation: "cancelled-before-registration") { _ in
            started = true
            return parked()
        }
        XCTAssertNil(registration)
        XCTAssertFalse(started, "A pre-cancelled operation must not create its network task")
    }

    func testCancelReachesEveryTaskOfTheOperation() async throws {
        let registry = CancelledOperationRegistry()
        let first = try XCTUnwrap(registry.register(operation: "shared") { _ in parked() })
        let second = try XCTUnwrap(registry.register(operation: "shared") { _ in parked() })
        let unrelated = try XCTUnwrap(registry.register(operation: "unrelated") { _ in parked() })
        defer { unrelated.task.cancel() }
        registry.cancel(operation: "shared")
        XCTAssertTrue(first.task.isCancelled)
        XCTAssertTrue(second.task.isCancelled)
        XCTAssertFalse(unrelated.task.isCancelled)
        await first.task.value
        await second.task.value
    }

    func testTaskCleanupDoesNotEraseCancellation() async throws {
        let registry = CancelledOperationRegistry()
        let original = try XCTUnwrap(registry.register(operation: "operation") { _ in parked() })
        registry.cancel(operation: "operation")
        registry.remove(operation: "operation", id: original.id)
        await original.task.value
        var restarted = false
        XCTAssertNil(registry.register(operation: "operation") { _ in restarted = true; return parked() })
        XCTAssertFalse(restarted)
    }

    func testCancellationHistoryIsBoundedWithoutDuplicateEviction() {
        let registry = CancelledOperationRegistry(capacity: 2)
        registry.cancel(operation: "oldest")
        registry.cancel(operation: "retained")
        registry.cancel(operation: "retained")
        registry.cancel(operation: "newest")
        XCTAssertEqual(registry.retainedCancellationCount, 2)
        XCTAssertFalse(registry.isCancelled(operation: "oldest"))
        XCTAssertTrue(registry.isCancelled(operation: "retained"))
        XCTAssertTrue(registry.isCancelled(operation: "newest"))
    }
}

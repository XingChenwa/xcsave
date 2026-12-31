import Foundation

/// Linearizes cancellation with task creation. A cancel that arrives before
/// registration leaves a bounded tombstone, so its task factory is not run.
final class CancelledOperationRegistry: @unchecked Sendable {
    struct Registration {
        let id: UUID
        let task: Task<Void, Never>
    }

    private let lock = NSLock()
    private let capacity: Int
    private var tasks: [String: [UUID: Task<Void, Never>]] = [:]
    private var cancelled = Set<String>()
    private var cancellationOrder: [String] = []

    init(capacity: Int = 256) {
        precondition(capacity > 0)
        self.capacity = capacity
    }

    func register(operation: String, makeTask: (UUID) -> Task<Void, Never>) -> Registration? {
        lock.lock()
        defer { lock.unlock() }
        guard !cancelled.contains(operation) else { return nil }
        let id = UUID()
        let task = makeTask(id)
        tasks[operation, default: [:]][id] = task
        return Registration(id: id, task: task)
    }

    func cancel(operation: String) {
        lock.lock()
        if cancelled.insert(operation).inserted {
            cancellationOrder.append(operation)
            if cancellationOrder.count > capacity {
                cancelled.remove(cancellationOrder.removeFirst())
            }
        }
        let pending = tasks[operation].map { Array($0.values) } ?? []
        lock.unlock()
        // A cancellation handler may complete and remove itself. Never call
        // it while holding the registry lock.
        for task in pending { task.cancel() }
    }

    func remove(operation: String, id: UUID) {
        lock.lock()
        defer { lock.unlock() }
        tasks[operation]?.removeValue(forKey: id)
        if tasks[operation]?.isEmpty == true { tasks.removeValue(forKey: operation) }
        // Removing the last task must not undo an earlier cancellation.
    }

    func isCancelled(operation: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return cancelled.contains(operation)
    }

    var retainedCancellationCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return cancelled.count
    }
}

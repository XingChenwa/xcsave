import Foundation

private final class LockedServiceResult: @unchecked Sendable {
    private let lock = NSLock()
    private var value: String?
    func set(_ value: String) { lock.lock(); self.value = value; lock.unlock() }
    func get() -> String? { lock.lock(); defer { lock.unlock() }; return value }
}

final class ConsoleServiceAdapter: @unchecked Sendable {
    private let service: SaveNexusStore
    private let operations = CancelledOperationRegistry()
    init(service: SaveNexusStore) { self.service = service }

    func install() throws {
        guard XCSaveRegisterNativeService({ [self] request in execute(request) }) else {
            throw NativeError.message("此构建未包含主机服务桥接，请先构建完整 XCSaveEngine 库。")
        }
    }

    private func envelope(_ value: JSONValue?, error: String? = nil) -> String {
        var result: [String: JSONValue] = ["ok": .boolean(error == nil), "status": .integer(error == nil ? 200 : 400)]
        if let error { result["error"] = .string(String(error.prefix(500))) }
        else { result["data"] = value ?? .null }
        return (try? String(data: JSONEncoder().encode(result), encoding: .utf8)) ?? "{\"ok\":false,\"status\":500,\"error\":\"服务响应无法编码\"}"
    }

    func execute(_ request: String) -> String {
        guard !Thread.isMainThread else { return envelope(nil, error: "主机服务回调必须运行在后台线程。") }
        guard request.utf8.count <= 1_048_576, let data = request.data(using: .utf8),
              let input = try? JSONDecoder().decode(JSONValue.self, from: data) else { return envelope(nil, error: "主机服务请求无效。") }
        let operationID = input["operationId"].text
        guard !operationID.isEmpty, operationID.count <= 128 else { return envelope(nil, error: "主机服务操作编号无效。") }
        if input["op"].text == "console.service.cancel" {
            operations.cancel(operation: operationID)
            return envelope(.object(["cancelled": .boolean(true)]))
        }
        let completed = DispatchSemaphore(value: 0)
        let result = LockedServiceResult()
        let registration = operations.register(operation: operationID) { id in
            Task { [self] in
                defer { completed.signal(); operations.remove(operation: operationID, id: id) }
                do {
                    try Task.checkCancellation()
                    let value = try await service.executeConsoleService(input)
                    try Task.checkCancellation()
                    result.set(envelope(value))
                } catch {
                    result.set(envelope(nil, error: Task.isCancelled ? "主机服务操作已取消。" : error.localizedDescription))
                }
            }
        }
        guard let registration else { return envelope(nil, error: "主机服务操作已取消。") }
        guard completed.wait(timeout: .now() + 3600) == .success else {
            operations.cancel(operation: operationID)
            operations.remove(operation: operationID, id: registration.id)
            return envelope(nil, error: "主机服务操作等待超时，预占和恢复记录由协议库保留。")
        }
        return result.get() ?? envelope(nil, error: "主机服务操作未返回结果。")
    }

}


import Foundation
import Combine
#if canImport(XCSaveEngine)
import XCSaveEngine
#endif

enum JSONValue: Codable, Hashable, Sendable {
    case string(String), integer(Int64), unsigned(UInt64), number(Double), boolean(Bool), array([JSONValue]), object([String: JSONValue]), null

    init(from decoder: Decoder) throws {
        let value = try decoder.singleValueContainer()
        if value.decodeNil() { self = .null }
        else if let bool = try? value.decode(Bool.self) { self = .boolean(bool) }
        else if let integer = try? value.decode(Int64.self) { self = .integer(integer) }
        else if let integer = try? value.decode(UInt64.self) { self = .unsigned(integer) }
        else if let number = try? value.decode(Double.self) { self = .number(number) }
        else if let string = try? value.decode(String.self) { self = .string(string) }
        else if let list = try? value.decode([JSONValue].self) { self = .array(list) }
        else { self = .object(try value.decode([String: JSONValue].self)) }
    }

    func encode(to encoder: Encoder) throws {
        var value = encoder.singleValueContainer()
        switch self {
        case .null: try value.encodeNil()
        case .string(let v): try value.encode(v)
        case .integer(let v): try value.encode(v)
        case .unsigned(let v): try value.encode(v)
        case .number(let v): try value.encode(v)
        case .boolean(let v): try value.encode(v)
        case .array(let v): try value.encode(v)
        case .object(let v): try value.encode(v)
        }
    }

    var text: String {
        switch self {
        case .string(let v): return v
        case .integer(let v): return String(v)
        case .unsigned(let v): return String(v)
        case .number(let v): return v.rounded() == v && abs(v) < 9e15 ? String(Int64(v)) : String(v)
        case .boolean(let v): return v ? "true" : "false"
        case .null: return ""
        default: return ""
        }
    }
    var object: [String: JSONValue] { if case .object(let v) = self { return v }; return [:] }
    var array: [JSONValue] { if case .array(let v) = self { return v }; return [] }
    var bool: Bool { if case .boolean(let v) = self { return v }; return false }
    var number: Double? {
        switch self { case .number(let v): return v; case .integer(let v): return Double(v); case .unsigned(let v): return Double(v); default: return nil }
    }
    subscript(_ key: String) -> JSONValue { object[key] ?? .null }

    func scalarEquals(_ other: JSONValue) -> Bool {
        switch (self, other) {
        case (.integer(let a), .number(let b)), (.number(let b), .integer(let a)): return Int64(exactly: b) == a
        case (.unsigned(let a), .number(let b)), (.number(let b), .unsigned(let a)): return UInt64(exactly: b) == a
        case (.integer(let a), .unsigned(let b)), (.unsigned(let b), .integer(let a)): return a >= 0 && UInt64(a) == b
        default: return self == other
        }
    }

    func hash(into hasher: inout Hasher) {
        switch self {
        case .null: hasher.combine(0)
        case .string(let v): hasher.combine(1); hasher.combine(v)
        case .integer(let v): hasher.combine(2); hasher.combine(v)
        case .unsigned(let v): hasher.combine(3); hasher.combine(v)
        case .number(let v): hasher.combine(4); hasher.combine(v)
        case .boolean(let v): hasher.combine(5); hasher.combine(v)
        case .array(let v): hasher.combine(6); for item in v { hasher.combine(item) }
        case .object(let v): hasher.combine(7); for key in v.keys.sorted() { hasher.combine(key); hasher.combine(v[key]) }
        }
    }
}

actor EngineBridge {
    static var available: Bool {
        #if canImport(XCSaveEngine)
        return true
        #else
        return false
        #endif
    }

    func call(_ request: [String: JSONValue]) throws -> JSONValue {
        #if canImport(XCSaveEngine)
        let bytes = try JSONEncoder().encode(request)
        guard let payload = String(data: bytes, encoding: .utf8) else { throw NativeError.message("模块请求无法编码。") }
        let raw: String? = XCSaveEnginebridgeRequest(payload)
        guard let raw, raw.utf8.count <= 16 * 1024 * 1024, let result = raw.data(using: .utf8) else {
            throw NativeError.message("模块返回了无效响应。")
        }
        let envelope = try JSONDecoder().decode(JSONValue.self, from: result)
        guard envelope["ok"].bool else { throw NativeError.message(envelope["error"].text.isEmpty ? "模块操作失败。" : envelope["error"].text) }
        return envelope["data"]
        #else
        throw NativeError.message("此构建未编入游戏引擎。请使用完整构建脚本先生成 XCSaveEngine.xcframework。")
        #endif
    }
}

struct EditorField: Identifiable {
    let data: JSONValue
    var id: String { data["id"].text }
    var title: String { data["label"].text }
    var type: String { data["type"].text }
    var control: String { data["control"].text }
    var readOnly: Bool { data["readOnly"].bool }
    var options: [JSONValue] { data["options"].array }
    var picker: String { data["picker"].text }

    func shown(_ values: [String: JSONValue]) -> Bool {
        let rule = data["visibleWhen"]
        return rule == .null || values[rule["field"].text]?.scalarEquals(rule["equals"]) == true
    }
    func enabled(_ values: [String: JSONValue]) -> Bool {
        let rule = data["enabledWhen"]
        return !readOnly && (rule == .null || values[rule["field"].text]?.scalarEquals(rule["equals"]) == true)
    }
}

struct EditorCommandSelection: Identifiable {
    let id = UUID()
    let rowID: String
    let command: JSONValue
}

@MainActor
final class NativeEditorStore: ObservableObject {
    @Published var document: JSONValue = .null
    @Published var page: JSONValue = .null
    @Published var values: [String: JSONValue] = [:]
    @Published var categoryID = ""
    @Published var search = ""
    @Published var filter = ""
    @Published var offset = 0
    @Published var busy = false
    @Published var error = ""
    @Published var message = ""
    @Published var share: ShareItem?
    @Published var changes: String?
    private let engine = EngineBridge()
    private var sessionID = ""
    private var workspaceID = ""
    private var baseline: [String: JSONValue] = [:]
    private var past: [[String: JSONValue]] = []
    private var future: [[String: JSONValue]] = []
    private var params: JSONValue = .object([:])
    let moduleID: String
    let backupID: String?

    init(moduleID: String, backupID: String? = nil) { self.moduleID = moduleID; self.backupID = backupID }
    var isPaged: Bool { document["schemaVersion"].number == 2 }
    var categories: [JSONValue] { document["categories"].array }
    var state: JSONValue { page["state"] == .null ? document["state"] : page["state"] }
    var dirty: Bool {
        isPaged ? state["dirty"].bool : values.count != baseline.count || values.contains { key, value in baseline[key]?.scalarEquals(value) != true }
    }
    var canUndo: Bool { isPaged ? (state["undoCount"].number ?? 0) > 0 : !past.isEmpty }
    var canRedo: Bool { isPaged ? (state["redoCount"].number ?? 0) > 0 : !future.isEmpty }
    var revision: String { state["revision"].text }
    var activeCategory: JSONValue { categories.first { $0["id"].text == categoryID } ?? .null }
    var fields: [EditorField] {
        let list = activeCategory == .null ? document["fields"].array : activeCategory["fields"].array
        return list.map(EditorField.init).filter { field in
            field.shown(values) && (search.isEmpty || [field.title, field.id, field.data["help"].text, field.data["section"].text].joined(separator: " ").localizedCaseInsensitiveContains(search))
        }
    }
    var query: JSONValue { .object(["categoryId": .string(categoryID), "offset": .number(Double(offset)), "limit": .number(30), "search": .string(search), "filter": .string(filter), "params": params]) }

    func open(path: URL) async {
        guard sessionID.isEmpty else { return }
        await perform {
            let data = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("NativeEngine", isDirectory: true)
            try FileManager.default.createDirectory(at: data, withIntermediateDirectories: true)
            var request: [String: JSONValue] = ["op": .string("open"), "moduleId": .string(self.moduleID),
                                                "inputPath": .string(path.path), "dataDir": .string(data.path)]
            if let backupID = self.backupID { request["backupId"] = .string(backupID) }
            let result = try await self.engine.call(request)
            self.sessionID = result["sessionId"].text
            self.workspaceID = result["workspaceId"].text
            guard !self.sessionID.isEmpty, !self.workspaceID.isEmpty else { throw NativeError.message("模块未创建有效工作副本。") }
            self.applyDocument(result["document"])
            try await self.readPage()
        }
    }

    private func applyDocument(_ result: JSONValue) {
        document = result
        if !categories.contains(where: { $0["id"].text == categoryID }) { categoryID = categories.first?["id"].text ?? "" }
        if !isPaged { values = result["values"].object; baseline = values; past = []; future = [] }
    }

    func reload() async { await perform { try await self.refresh() } }
    private func refresh() async throws {
        let result = try await engine.call(["op": .string("document"), "sessionId": .string(sessionID)])
        applyDocument(result)
        try await readPage()
    }

    private func readPage() async throws {
        guard isPaged, !categoryID.isEmpty else { return }
        var components = URLComponents()
        components.queryItems = [URLQueryItem(name: "categoryId", value: categoryID), URLQueryItem(name: "offset", value: String(offset)),
                                 URLQueryItem(name: "limit", value: "30"), URLQueryItem(name: "q", value: search),
                                 URLQueryItem(name: "filter", value: filter),
                                 URLQueryItem(name: "params", value: String(data: try JSONEncoder().encode(params), encoding: .utf8))]
        page = try await request(method: "GET", path: "/xcsave/editor/page?" + (components.percentEncodedQuery ?? ""))
    }

    func selectCategory(_ value: String) async { categoryID = value; offset = 0; params = .object([:]); await loadPage() }
    func loadPage() async { await perform { try await self.readPage() } }

    func edit(_ id: String, _ value: JSONValue) {
        guard !busy, values[id] != value else { return }
        past.append(values)
        if past.count > 60 { past.removeFirst() }
        future = []
        values[id] = value
    }

    func applyPreset(_ action: JSONValue) {
        let edits = action["set"].object
        guard !busy, !edits.isEmpty else { return }
        past.append(values); if past.count > 60 { past.removeFirst() }
        future = []
        for (key, value) in edits { values[key] = value }
    }

    private func invocation() -> [String: JSONValue] {
        ["workspaceId": .string(workspaceID), "revision": .string(revision), "query": query,
         "rowId": .string(""), "actionId": .string(""), "values": .object([:])]
    }

    func save() async {
        await perform {
            if self.isPaged {
                _ = try await self.request(method: "POST", path: "/xcsave/editor/save", body: self.invocation())
                try await self.refresh()
            } else {
                let result = try await self.request(method: "POST", path: "/xcsave/editor", body: ["workspaceId": .string(self.workspaceID), "values": .object(self.values)])
                self.applyDocument(result)
            }
            self.message = "已保存到独立工作副本。使用导出分享后，再确认是否替换原存档。"
        }
    }

    func history(redo: Bool) async {
        if !isPaged {
            if redo, let next = future.popLast() { past.append(values); values = next }
            else if !redo, let previous = past.popLast() { future.append(values); values = previous }
            return
        }
        await perform {
            var body = self.invocation(); body["operation"] = .string(redo ? "redo" : "undo")
            _ = try await self.request(method: "POST", path: "/xcsave/editor/history", body: body)
            try await self.refresh()
        }
    }

    func invoke(_ selection: EditorCommandSelection, values: [String: JSONValue]) async throws {
        guard !busy else { return }
        busy = true; error = ""
        defer { busy = false }
        let target = selection.command["target"]
        if target != .null {
            categoryID = target["categoryId"].text
            offset = Int(target["offset"].number ?? 0)
            search = target["search"].text; filter = target["filter"].text
            params = target["params"] == .null ? .object([:]) : target["params"]
            try await readPage()
            return
        }
        var body = invocation()
        body["rowId"] = .string(selection.rowID)
        body["actionId"] = selection.command["id"]
        body["values"] = .object(values)
        _ = try await request(method: "POST", path: "/xcsave/editor/action", body: body)
        try await refresh()
    }

    func options(_ selection: EditorCommandSelection, field: String, search: String, offset: Int) async throws -> JSONValue {
        var body = invocation()
        body["rowId"] = .string(selection.rowID); body["actionId"] = selection.command["id"]
        body["fieldId"] = .string(field); body["search"] = .string(search); body["offset"] = .number(Double(offset))
        return try await request(method: "POST", path: "/xcsave/editor/options", body: body)
    }

    func export() async {
        guard !dirty else { error = "请先保存修改，再导出工作副本。"; return }
        await perform {
            let result = try await self.engine.call(["op": .string("export"), "sessionId": .string(self.sessionID)])
            let path = result["path"].text
            guard !path.isEmpty, FileManager.default.fileExists(atPath: path) else { throw NativeError.message("模块未生成导出文件。") }
            self.share = ShareItem(url: URL(fileURLWithPath: path))
        }
    }

    func loadChanges() async {
        if !isPaged {
            let descriptions = values.keys.sorted().filter { values[$0] != baseline[$0] }.map { key in
                let field = document["fields"].array.first { $0["id"].text == key }
                return (field?["label"].text ?? key) + "：" + (baseline[key]?.text ?? "") + " → " + (values[key]?.text ?? "")
            }
            changes = descriptions.isEmpty ? "还没有未保存修改。" : descriptions.joined(separator: "\n")
            return
        }
        await perform {
            let data = try await self.request(method: "POST", path: "/xcsave/editor/changes", body: self.invocation())
            let encoder = JSONEncoder(); encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            self.changes = String(data: try encoder.encode(data), encoding: .utf8) ?? ""
        }
    }

    func close() async {
        guard !sessionID.isEmpty else { return }
        _ = try? await engine.call(["op": .string("close"), "sessionId": .string(sessionID)])
        sessionID = ""; workspaceID = ""
    }

    private func request(method: String, path: String, body: [String: JSONValue] = [:]) async throws -> JSONValue {
        try await engine.call(["op": .string("request"), "sessionId": .string(sessionID), "method": .string(method),
                               "path": .string(path), "body": .object(body)])
    }

    private func perform(_ work: () async throws -> Void) async {
        guard !busy else { return }
        busy = true; error = ""
        defer { busy = false }
        do { try await work() }
        catch { self.error = error.localizedDescription }
    }
}

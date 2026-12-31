import Foundation
import Combine

@MainActor
final class NativeConsoleStore: ObservableObject {
    @Published private(set) var status: JSONValue = .null
    @Published private(set) var backups: [JSONValue] = []
    @Published private(set) var modules: [JSONValue] = []
    @Published private(set) var legacyBackups: [JSONValue] = []
    @Published private(set) var selectedConsole: JSONValue = .null
    @Published var selectedUser = ""
    @Published var selectedTitle = ""
    @Published var selectedEntries = Set<String>()
    @Published var error = ""
    @Published var commandBusy = false
    @Published var preview: JSONValue?
    @Published var editor: EditorLaunch?
    @Published var share: ShareItem?
    @Published private(set) var taskPresentation: ConsoleTaskPresentation?
    @Published private(set) var liveActivityNotice = ""
    private let engine = EngineBridge()
    private let service: SaveNexusStore
    private let adapter: ConsoleServiceAdapter
    private var configured = false
    private var configuration: Task<Void, Never>?
    private var poller: Task<Void, Never>?
    private var lastExportPath = ""
    private let liveActivity = ConsoleLiveActivityCoordinator()
    private var applicationActive = false
    private var resumeRefresh: Task<Void, Never>?
    private var taskOperationID = ""
    private var commandEpoch: UInt64 = 0
    private var catalogConsole: JSONValue = .null
    private var catalogOperationID = ""

    init(service: SaveNexusStore) {
        self.service = service; adapter = ConsoleServiceAdapter(service: service)
        liveActivity.onAvailabilityNotice = { [weak self] notice in
            guard let self, self.liveActivityNotice != notice else { return }
            self.liveActivityNotice = notice
        }
    }
    var busy: Bool { commandBusy || status["busy"].bool }
    var consoles: [JSONValue] { status["consoles"].array }
    var users: [JSONValue] { catalogConsole == selectedConsole && catalogConsole != .null ? status["users"].array : [] }
    var entries: [JSONValue] { catalogConsole == selectedConsole && catalogConsole != .null ? status["entries"].array : [] }
    var progress: Double? {
        let total = status["progress"]["bytesTotal"].number ?? 0
        return total > 0 ? min(1, max(0, (status["progress"]["bytesDone"].number ?? 0) / total)) : nil
    }
    var games: [JSONValue] {
        var seen = Set<String>()
        return entries.filter { $0["owner"].text == selectedUser && seen.insert($0["titleId"].text).inserted }
            .sorted { $0["title"].text < $1["title"].text }
    }
    var gameEntries: [JSONValue] { entries.filter { $0["owner"].text == selectedUser && $0["titleId"].text == selectedTitle } }

    func configure() async {
        if configured { return }
        if let configuration { await configuration.value; return }
        let task = Task { await self.configureOnce() }
        configuration = task
        await task.value
        configuration = nil
    }

    private func configureOnce() async {
        guard !configured, EngineBridge.available else { return }
        do {
            let root = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("native-console", isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                  attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
            service.configureConsoleRoot(root)
            try adapter.install()
            let state = try await engine.call(["op": .string("console.configure"), "dataDir": .string(root.path)])
            apply(state)
            modules = try await engine.call(["op": .string("catalog")])["modules"].array
            configured = true
            await refreshBackups()
            await refreshLegacyBackups()
            startPolling()
        } catch { self.error = error.localizedDescription }
    }

    private func apply(_ next: JSONValue, taskResponse: Bool = false) {
        if next != status { status = next }
        if !next["backups"].array.isEmpty || next["backups"] != .null { backups = next["backups"].array }
        if next["state"].text == "catalog_ready", !catalogOperationID.isEmpty,
           next["operationId"].text == catalogOperationID { catalogConsole = selectedConsole }
        if !users.contains(where: { $0["id"].text == selectedUser }) { selectedUser = users.first?["id"].text ?? "" }
        if !games.contains(where: { $0["titleId"].text == selectedTitle }) { selectedTitle = games.first?["titleId"].text ?? ""; selectedEntries = [] }
        if !next["error"].text.isEmpty { error = next["error"].text }
        let exported = next["exportPath"].text
        if next["state"].text == "legacy_exported", !exported.isEmpty, exported != lastExportPath,
           FileManager.default.fileExists(atPath: exported) {
            lastExportPath = exported
            share = ShareItem(url: URL(fileURLWithPath: exported))
        }
        if taskResponse || !commandBusy { updateTaskPresentation(next) }
    }

    /// The activity is optional UI. Its permission or start failure never changes
    /// the result of a PS5 operation or grants background execution time.
    func setApplicationActive(_ active: Bool) {
        let becameActive = active && !applicationActive
        applicationActive = active
        liveActivity.synchronize(taskPresentation, foreground: active)
        guard becameActive, configured, resumeRefresh == nil else { return }
        resumeRefresh = Task { [weak self] in
            guard let self else { return }
            defer { self.resumeRefresh = nil }
            let epoch = self.commandEpoch
            do {
                let next = try await self.engine.call(["op": .string("console.status")])
                guard epoch == self.commandEpoch else { return }
                self.apply(next)
                self.startPolling()
            } catch {
                guard epoch == self.commandEpoch else { return }
                self.error = error.localizedDescription
                if self.taskPresentation?.phase.isRunning == true { self.finishTaskPresentation(.needsAttention) }
            }
        }
    }

    private func beginTaskPresentation(_ phase: ConsoleTaskPhase) {
        taskOperationID = ""
        taskPresentation = ConsoleTaskPresentation(id: UUID().uuidString, phase: phase, percent: nil)
        liveActivityNotice = ""
        liveActivity.synchronize(taskPresentation, foreground: applicationActive)
    }

    private func finishTaskPresentation(_ phase: ConsoleTaskPhase) {
        guard var presentation = taskPresentation else { return }
        presentation.phase = phase; presentation.percent = nil
        if taskPresentation != presentation { taskPresentation = presentation }
        liveActivity.synchronize(presentation, foreground: applicationActive)
    }

    private func updateTaskPresentation(_ next: JSONValue) {
        let state = next["state"].text
        if next["busy"].bool {
            if taskPresentation?.phase.isRunning != true { beginTaskPresentation(.preparing) }
            guard var presentation = taskPresentation else { return }
            let operationID = next["operationId"].text
            if taskOperationID.isEmpty { taskOperationID = operationID }
            guard taskOperationID.isEmpty || taskOperationID == operationID else { return }
            switch state {
            case "discovering": presentation.phase = .discovering
            case "preparing": presentation.phase = .preparing
            case "pairing", "reading", "paired": presentation.phase = .pairing
            case "checking_console", "connecting", "reading_list", "catalog_ready": presentation.phase = .connecting
            case "downloading": presentation.phase = .downloading
            case "decrypting", "encrypting", "preparing_return": presentation.phase = .processing
            case "waiting_console", "waiting", "need_power": presentation.phase = .waitingConsole
            case "settling", "returned_pending_receipt", "returned": presentation.phase = .settling
            case "exporting_legacy": presentation.phase = .exporting
            default:
                if next["progress"]["phase"].text == "return" { presentation.phase = .returning }
                else if presentation.phase != .cancelling { presentation.phase = .processing }
            }
            let total = next["progress"]["bytesTotal"].number ?? 0
            let done = next["progress"]["bytesDone"].number ?? 0
            presentation.percent = total > 0 && total.isFinite && done.isFinite
                ? Int(min(100, max(0, (done / total * 100).rounded(.down)))) : nil
            if taskPresentation != presentation { taskPresentation = presentation }
            liveActivity.synchronize(presentation, foreground: applicationActive)
        } else if taskPresentation?.phase.isRunning == true {
            // A result from an older poll must not finish a newly started task.
            let operationID = next["operationId"].text
            guard taskOperationID.isEmpty || taskOperationID == operationID || state == "cancelled" else { return }
            let phase: ConsoleTaskPhase
            switch state {
            case "discovered": phase = .discoveryComplete
            case "paired": phase = .paired
            case "catalog_ready": phase = .catalogReady
            case "downloaded": phase = .downloaded
            case "returned": phase = .returned
            case "legacy_exported": phase = .exported
            case "receipts_settled": phase = .complete
            case "returned_pending_receipt": phase = .pendingReceipt
            case "cancelled": phase = .cancelled
            case "failed": phase = .failed
            default: phase = .needsAttention
            }
            finishTaskPresentation(phase)
        }
    }

    private func startPolling() {
        guard poller == nil, status["busy"].bool else { return }
        poller = Task { [weak self] in
            defer { self?.poller = nil }
            while !Task.isCancelled {
                guard let self else { return }
                do {
                    try await Task.sleep(nanoseconds: 500_000_000)
                    let epoch = self.commandEpoch
                    let next = try await self.engine.call(["op": .string("console.status")])
                    if epoch != self.commandEpoch { continue }
                    self.apply(next)
                    if !next["busy"].bool { return }
                } catch is CancellationError { return }
                catch {
                    self.error = error.localizedDescription
                    if !self.commandBusy { self.finishTaskPresentation(.needsAttention) }
                    return
                }
            }
        }
    }

    func selectConsole(_ console: JSONValue) {
        guard !busy, console != selectedConsole else { return }
        selectedConsole = console
        catalogConsole = .null; catalogOperationID = ""
        selectedUser = ""; selectedTitle = ""; selectedEntries = []; preview = nil
    }

    func discover(target: String = "") async {
        guard !busy else { return }
        if target.isEmpty && !ConsoleNetworkAccess.fullLANEnabled {
            error = ConsoleNetworkAccess.fullLANRequiredMessage; return
        }
        if !target.isEmpty {
            do { _ = try ConsoleNetworkAccess.validatedUnicastTarget(target) }
            catch { self.error = error.localizedDescription; return }
        }
        selectConsole(.null)
        await command(["op": .string("console.discover"), "target": .string(target), "timeoutMs": .integer(4000)])
    }
    func pair() async { await hostCommand("console.pair") }
    func catalog() async { await hostCommand("console.catalog") }
    func cancel() async { await command(["op": .string("console.cancel")], allowWhileBusy: true) }
    func closeConnection() async {
        await command(["op": .string("console.close")], allowWhileBusy: true)
        if !busy { selectConsole(.null) }
    }
    func retryReceipts() async { await command(["op": .string("console.retryReceipts")]) }
    func abandonReturn(_ backupID: String) async { await command(["op": .string("console.abandonReturn"), "backupId": .string(backupID)]) }
    func exportLegacy(_ backupID: String) async { await command(["op": .string("console.exportLegacyBackup"), "backupId": .string(backupID)]) }

    func refreshLegacyBackups() async {
        guard configured else { return }
        do { legacyBackups = try await engine.call(["op": .string("console.legacyBackups")])["backups"].array }
        catch { self.error = error.localizedDescription }
    }

    private func hostCommand(_ operation: String) async {
        guard !busy else { error = "请先完成或取消当前主机任务。"; return }
        guard selectedConsole != .null else { error = "请先发现或填写主机信息。"; return }
        if operation == "console.catalog" { catalogConsole = .null; catalogOperationID = "" }
        var request = selectedConsole.object
        request["op"] = .string(operation)
        await command(request)
    }

    func download() async {
        guard catalogConsole == selectedConsole, catalogConsole != .null else {
            error = "主机已更换，请先读取这台 PS5 的存档列表。"; return
        }
        guard !selectedUser.isEmpty, !selectedTitle.isEmpty else { error = "请选择主机用户和游戏。"; return }
        // Keep the complete game directory represented by the original
        // metadata; partial directories cannot safely be returned as a game.
        let selected = gameEntries.map { $0["id"] }
        guard !selected.isEmpty else { error = "请先读取主机目录并选择存档。"; return }
        await command(["op": .string("console.download"), "owner": .string(selectedUser), "titleId": .string(selectedTitle), "entryIds": .array(selected)])
    }

    func refreshBackups() async {
        do {
            let result = try await engine.call(["op": .string("console.backups")])
            backups = result.array.isEmpty && result["backups"] != .null ? result["backups"].array : result.array
        } catch { self.error = error.localizedDescription }
    }

    func matchingModules(_ backup: JSONValue) -> [JSONValue] {
        modules.filter { $0["titleIds"].array.contains(.string(backup["titleId"].text)) }
    }

    func openEditor(_ module: JSONValue, backup: JSONValue) {
        guard !busy, !backup["workspacePath"].text.isEmpty else { error = "当前工作区不可用，或主机任务尚未完成。"; return }
        editor = EditorLaunch(moduleID: module["id"].text, source: URL(fileURLWithPath: backup["workspacePath"].text), backupID: backup["id"].text)
    }

    func prepareReturn(_ backup: JSONValue) async {
        guard editor == nil, !busy else { error = "请先保存并关闭编辑器，再检查传回副本。"; return }
        commandBusy = true; error = ""
        defer { commandBusy = false }
        do {
            let result = try await engine.call(["op": .string("console.preview"), "backupId": backup["id"]])
            let candidate = result["confirmationToken"].text.isEmpty ? result["preview"] : result
            guard candidate["backupId"] == backup["id"], !candidate["confirmationToken"].text.isEmpty,
                  (candidate["expiresAt"].number ?? 0) > Date().timeIntervalSince1970 else { throw NativeError.message("传回预览无效或已过期，请重新检查。") }
            preview = candidate
        } catch { self.error = error.localizedDescription }
    }

    func confirmReturn() async {
        guard let preview, (preview["expiresAt"].number ?? 0) > Date().timeIntervalSince1970 else { error = "传回预览已过期，请重新检查。"; return }
        await command(["op": .string("console.return"), "backupId": preview["backupId"], "confirmationToken": preview["confirmationToken"]])
        self.preview = nil
    }

    func export(_ backup: JSONValue) {
        guard !busy else { error = "请先完成当前主机任务。"; return }
        let path = backup["packPath"].text
        guard !path.isEmpty, FileManager.default.fileExists(atPath: path) else { error = "原始备份包不可用。"; return }
        share = ShareItem(url: URL(fileURLWithPath: path))
    }

    private func command(_ request: [String: JSONValue], allowWhileBusy: Bool = false) async {
        var request = request
        let operation = request["op"]?.text ?? ""
        // The Standard profile intentionally has no restricted multicast
        // entitlement. Permit one validated LAN unicast diagnostic, not the
        // full PS5 workflow that can involve broadcast traffic later on.
        if !ConsoleNetworkAccess.fullLANEnabled {
            if operation == "console.discover" {
                do { request["target"] = .string(try ConsoleNetworkAccess.validatedUnicastTarget(request["target"]?.text ?? "")) }
                catch { self.error = error.localizedDescription; return }
            } else if ["console.pair", "console.catalog", "console.download", "console.return"].contains(operation) {
                error = ConsoleNetworkAccess.fullLANRequiredMessage
                return
            }
        }
        if !configured { await configure() }
        guard configured else { if error.isEmpty { error = "此构建未包含主机协议库。" }; return }
        guard !busy || allowWhileBusy else { error = "请先完成或取消当前主机任务。"; return }
        let hadRunningTask = status["busy"].bool || taskPresentation?.phase.isRunning == true
        commandEpoch &+= 1
        let epoch = commandEpoch
        commandBusy = true; error = ""
        defer { if epoch == commandEpoch { commandBusy = false } }
        let continuesTask = ["console.cancel", "console.close"].contains(operation)
        if !continuesTask { beginTaskPresentation(.preparing) }
        else if hadRunningTask, var presentation = taskPresentation {
            presentation.phase = .cancelling; presentation.percent = nil
            taskPresentation = presentation
            liveActivity.synchronize(presentation, foreground: applicationActive)
        }
        do {
            let next = try await engine.call(request)
            guard epoch == commandEpoch else { return }
            if operation == "console.catalog" { catalogOperationID = next["operationId"].text }
            apply(next, taskResponse: true); startPolling()
        }
        catch {
            guard epoch == commandEpoch else { return }
            self.error = error.localizedDescription
            if !continuesTask { finishTaskPresentation(.failed) }
        }
    }
}

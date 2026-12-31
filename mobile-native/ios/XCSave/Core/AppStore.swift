import Foundation
import Combine

struct AppNotice: Identifiable { let id = UUID(); let message: String }
struct ShareItem: Identifiable { let id = UUID(); let url: URL }

@MainActor
final class AppStore: ObservableObject {
    @Published var selectedTab: AppTab = .home
    @Published var saves: [LocalSave] = []
    @Published var community: [CommunitySave] = []
    @Published var account: HubUser?
    @Published var notice: AppNotice?
    @Published var error: AppNotice?
    @Published var busy = false
    @Published var isImporting = false
    @Published var isLoadingCommunity = false
    @Published var downloadProgress: Double?
    @Published var showAuth = false
    @Published var share: ShareItem?
    @Published var pendingSaveID: String?
    @Published var selectedModuleID: String?
    @Published var acceptedTerms: Bool

    let api: HTTPClient
    let library: SaveLibrary
    let vault: KeychainStore
    private var session: AccountSession?
    private var transferTask: Task<Void, Never>?

    init(api: HTTPClient = HTTPClient(), library: SaveLibrary = SaveLibrary(), vault: KeychainStore = KeychainStore()) {
        self.api = api
        self.library = library
        self.vault = vault
        acceptedTerms = UserDefaults.standard.bool(forKey: "native.acceptedTerms.2026-12")
        do {
            if let saved = try vault.read(AccountSession.self, key: "xcsave.account") {
                session = try saved.validated()
                account = saved.user
            }
        } catch { self.error = AppNotice(message: "无法恢复账号，请重新登录。") }
    }

    var storageBytes: Int64 { saves.reduce(0) { $0 + $1.bytes } }
    var favorites: [LocalSave] { saves.filter(\.favorite) }

    func acceptTerms() {
        UserDefaults.standard.set(true, forKey: "native.acceptedTerms.2026-12")
        acceptedTerms = true
    }

    func start() async {
        await reloadLibrary()
        guard let token = session?.token else { return }
        do {
            let profile: AccountProfile = try await api.request("/auth/me", token: token)
            guard session?.token == token else { return }
            let updated = AccountSession(token: token, user: profile.user, permissions: profile.permissions ?? [])
            try vault.write(updated, key: "xcsave.account")
            session = updated
            account = updated.user
        } catch NativeError.unauthorized {
            guard session?.token == token else { return }
            try? vault.remove(key: "xcsave.account")
            session = nil
            account = nil
            self.error = AppNotice(message: "登录已过期；本地存档仍可正常使用。")
        } catch { self.error = AppNotice(message: "账号暂时无法验证：" + error.localizedDescription) }
    }

    func reloadLibrary() async {
        do { saves = try await library.list() }
        catch { self.error = AppNotice(message: error.localizedDescription) }
    }

    func migrateLegacy() async {
        guard !isImporting else { return }
        isImporting = true
        defer { isImporting = false }
        do {
            let result = try await library.migrateLegacy()
            await reloadLibrary()
            notice = AppNotice(message: "已复制旧版存档 \(result.imported) 个，跳过已复制 \(result.skipped) 个。旧版原件保持不变。")
            if !result.warnings.isEmpty { error = AppNotice(message: result.warnings.prefix(5).joined(separator: "\n")) }
        } catch { self.error = AppNotice(message: error.localizedDescription) }
    }

    private func handleRequestError(_ failure: Error, token: String?) {
        if case NativeError.unauthorized = failure, let token, token == session?.token {
            try? vault.remove(key: "xcsave.account")
            session = nil; account = nil
        }
        error = AppNotice(message: failure.localizedDescription)
    }

    func importFiles(_ urls: [URL]) async {
        guard !isImporting else { return }
        isImporting = true
        defer { isImporting = false }
        var imported = 0
        var failures: [String] = []
        for source in urls {
            let access = source.startAccessingSecurityScopedResource()
            do { _ = try await library.add(source: source); imported += 1 }
            catch { failures.append(source.lastPathComponent + "：" + error.localizedDescription) }
            if access { source.stopAccessingSecurityScopedResource() }
        }
        await reloadLibrary()
        if imported > 0 { notice = AppNotice(message: "已导入 \(imported) 个文件，原文件保持不变。") }
        if !failures.isEmpty { error = AppNotice(message: failures.prefix(4).joined(separator: "\n")) }
    }

    func export(_ save: LocalSave) async {
        do { share = ShareItem(url: try await library.export(save)) }
        catch { self.error = AppNotice(message: error.localizedDescription) }
    }

    func update(_ save: LocalSave) async {
        do { try await library.update(save); await reloadLibrary() }
        catch { self.error = AppNotice(message: error.localizedDescription) }
    }

    func delete(_ save: LocalSave) async {
        do { try await library.delete(save.id); await reloadLibrary() }
        catch { self.error = AppNotice(message: error.localizedDescription) }
    }

    func requestCode(email: String, purpose: String) async throws -> EmailChallenge {
        let address = email.trimmingCharacters(in: .whitespacesAndNewlines)
        guard address.contains("@"), address.count <= 254 else { throw NativeError.message("请输入有效邮箱。") }
        return try await api.request("/auth/email/code", method: "POST", body: ["email": address, "purpose": purpose], token: purpose == "delete" ? session?.token : nil)
    }

    func authenticate(mode: AuthMode, email: String, password: String, challenge: EmailChallenge?, code: String, name: String, terms: Bool) async throws {
        guard !busy else { return }
        busy = true
        defer { busy = false }
        let path: String
        let body: [String: Any]
        switch mode {
        case .password:
            path = "/auth/password/login"
            body = ["email": email.trimmingCharacters(in: .whitespacesAndNewlines), "password": password]
        case .emailCode:
            guard let challenge else { throw NativeError.message("请先发送验证码。") }
            path = "/auth/email/verify"
            body = ["challengeId": challenge.challengeId, "code": code, "purpose": "login", "name": "", "acceptedTerms": false]
        case .register:
            guard let challenge, terms, (12...128).contains(password.count), !name.trimmingCharacters(in: .whitespaces).isEmpty else {
                throw NativeError.message("请填写昵称、12–128 位密码并同意条款。")
            }
            path = "/auth/password/register"
            body = ["challengeId": challenge.challengeId, "code": code, "name": name, "password": password, "acceptedTerms": true]
        case .reset:
            guard let challenge, (12...128).contains(password.count) else { throw NativeError.message("请填写验证码和 12–128 位新密码。") }
            let result: AccountChangeResult = try await api.request("/auth/password/reset", method: "POST", body: ["challengeId": challenge.challengeId, "code": code, "password": password])
            guard result.updated == true else { throw NativeError.message("密码尚未更新，请重试。") }
            notice = AppNotice(message: "密码已更新，请用新密码登录。")
            return
        }
        let result: AccountSession = try await api.request(path, method: "POST", body: body)
        _ = try result.validated()
        do { try vault.write(result, key: "xcsave.account") }
        catch {
            let _: AccountChangeResult? = try? await api.request("/auth/logout", method: "POST", token: result.token)
            throw error
        }
        session = result
        account = result.user
        showAuth = false
        notice = AppNotice(message: "已登录 " + result.user.name)
    }

    func logout() async {
        guard !busy else { return }
        busy = true
        defer { busy = false }
        var remoteFailure = false
        if let token = session?.token {
            do { let _: AccountChangeResult = try await api.request("/auth/logout", method: "POST", token: token) }
            catch NativeError.unauthorized {}
            catch { remoteFailure = true }
        }
        do { try vault.remove(key: "xcsave.account") }
        catch { self.error = AppNotice(message: error.localizedDescription); return }
        session = nil
        account = nil
        notice = AppNotice(message: remoteFailure ? "本机已退出。网络不可用，服务器会话未能确认注销。" : "已退出登录，本地存档保留。")
    }

    func deleteAccount(challenge: EmailChallenge, code: String) async throws {
        guard let token = session?.token else { throw NativeError.unauthorized }
        let result: AccountChangeResult = try await api.request("/auth/account", method: "DELETE", body: ["challengeId": challenge.challengeId, "code": code, "confirm": true], token: token)
        guard result.deleted == true else { throw NativeError.message("账号尚未删除。") }
        try vault.remove(key: "xcsave.account")
        session = nil
        account = nil
        community = []
        notice = AppNotice(message: "账号已删除，本机存档保留。")
    }

    func loadCommunity() async {
        guard !isLoadingCommunity else { return }
        isLoadingCommunity = true
        defer { isLoadingCommunity = false }
        let token = session?.token
        do { community = try await api.request("/saves", token: token) }
        catch { handleRequestError(error, token: token) }
    }

    func download(_ save: CommunitySave) {
        guard let token = session?.token else { showAuth = true; return }
        guard transferTask == nil else { error = AppNotice(message: "请先完成或取消当前下载。"); return }
        guard save.id.range(of: "^[a-f0-9]{48}$", options: .regularExpression) != nil,
              save.size >= 0, save.size <= AppConfig.documentLimit,
              save.digest.range(of: "^[a-fA-F0-9]{64}$", options: .regularExpression) != nil else {
            error = AppNotice(message: "存档信息无效或大小超过本机限制。"); return
        }
        downloadProgress = 0
        transferTask = Task {
            defer { transferTask = nil; downloadProgress = nil }
            do {
                let temporary = try await api.download("/saves/" + save.id + "/download", token: token) { [weak self] received, total in
                    Task { @MainActor in self?.downloadProgress = total > 0 ? min(1, Double(received) / Double(total)) : 0 }
                }
                defer { try? FileManager.default.removeItem(at: temporary) }
                try Task.checkCancellation()
                let size = (try FileManager.default.attributesOfItem(atPath: temporary.path)[.size] as? NSNumber)?.int64Value
                guard size == save.size else { throw NativeError.message("下载文件的长度与服务器记录不一致，未导入。") }
                _ = try await library.add(source: temporary, name: save.titleId + "-" + String(save.id.prefix(8)) + ".zip", expectedDigest: save.digest, origin: "社区 · " + save.title)
                await reloadLibrary()
                notice = AppNotice(message: "已下载并校验存档，原始文件保存到本机存档库。")
            } catch is CancellationError { notice = AppNotice(message: "下载已取消。") }
            catch { handleRequestError(error, token: token) }
        }
    }

    func cancelDownload() { transferTask?.cancel() }

    func handle(_ url: URL) {
        if url.isFileURL {
            selectedTab = .library
            Task { await importFiles([url]) }
            return
        }
        guard let link = DeepLink(url: url) else { return }
        switch link {
        case .save(let id): pendingSaveID = id; selectedTab = .library
        case .module(let id): selectedModuleID = id; selectedTab = .modules
        case .devices: selectedTab = .devices
        }
    }
}

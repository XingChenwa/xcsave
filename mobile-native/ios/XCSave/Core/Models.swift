import Foundation

enum AppConfig {
    static let api = URL(string: "https://api.xcsave.fun/v2")!
    static let website = URL(string: "https://xcsave.fun")!
    static var version: String { Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "development" }
    static var build: String { Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "0" }
    static let documentLimit: Int64 = 512 * 1024 * 1024
}

enum NativeError: LocalizedError {
    case message(String)
    case unauthorized
    var errorDescription: String? {
        switch self {
        case .message(let message): return message
        case .unauthorized: return "登录已过期，请重新登录。"
        }
    }
}

struct HubUser: Codable, Equatable, Identifiable {
    let id: String
    let name: String
    let email: String
    let avatar: String?
}

struct AccountSession: Codable {
    let token: String
    let user: HubUser
    let permissions: [String]

    func validated() throws -> AccountSession {
        guard token.range(of: "^[A-Za-z0-9_-]{43}$", options: .regularExpression) != nil,
              !user.id.isEmpty, user.id.count <= 20, !user.email.isEmpty,
              !user.name.isEmpty else { throw NativeError.message("服务器返回了无效的登录信息。") }
        return self
    }
}

struct AccountProfile: Decodable {
    let user: HubUser
    let permissions: [String]?
}

struct EmailChallenge: Decodable {
    let challengeId: String
    let expiresAt: Int64
    let retryAfter: Int
}

struct AccountChangeResult: Decodable {
    let updated: Bool?
    let deleted: Bool?
    let signedIn: Bool?
}

struct LocalSave: Codable, Identifiable, Hashable {
    let id: UUID
    var name: String
    let bytes: Int64
    let importedAt: Date
    let digest: String
    let source: String
    var note: String
    var favorite: Bool
    var fileType: String { URL(fileURLWithPath: name).pathExtension.uppercased() }
    var byteDescription: String { ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file) }
}

struct CommunitySave: Decodable, Identifiable {
    let id: String
    let title: String
    let titleId: String
    let description: String
    let size: Int64
    let digest: String
    let author: String?
    let platform: String?
    let downloads: Int?
}

struct LocalModule: Identifiable {
    let id: String
    let title: String
    let detail: String
    let symbol: String
    let supported: Bool

    static let catalog = [
        LocalModule(id: "gta6-standard-editor", title: "GTA VI 标准编辑器", detail: "内置引擎 · 分类分页 · 修改记录", symbol: "car.side.fill", supported: EngineBridge.available),
        LocalModule(id: "nioh3-save-editor", title: "仁王 3 存档编辑器", detail: "内置引擎 · 原生表单 · 独立副本", symbol: "flame.fill", supported: EngineBridge.available),
        LocalModule(id: "gta6-story-editor", title: "剧情存档编辑器", detail: "Save Garage Python 模块当前仅提供桌面端", symbol: "person.crop.square.fill", supported: false),
    ]
}

enum DeepLink: Equatable {
    case save(String)
    case module(String)
    case devices

    init?(url: URL) {
        guard url.scheme?.lowercased() == "xcsave", url.user == nil,
              url.password == nil, url.query == nil, url.fragment == nil,
              url.port == nil else { return nil }
        let components = url.pathComponents.filter { $0 != "/" }
        if url.host?.lowercased() == "devices", components.isEmpty {
            self = .devices
            return
        }
        guard components.count == 1 else { return nil }
        let value = components[0]
        switch url.host?.lowercased() {
        case "saves" where value.range(of: "^[a-f0-9]{48}$", options: .regularExpression) != nil:
            self = .save(value)
        case "modules" where value.range(of: "^[a-z0-9][a-z0-9._-]{1,47}$", options: .regularExpression) != nil:
            self = .module(value)
        default: return nil
        }
    }
}

enum AppTab: Hashable { case home, library, devices, modules, account }

enum AuthMode: String, CaseIterable, Identifiable {
    case password = "密码登录", emailCode = "验证码登录", register = "注册", reset = "忘记密码"
    var id: String { rawValue }
    var purpose: String {
        switch self { case .register: return "register"; case .reset: return "password-reset"; default: return "login" }
    }
}

struct ServerError: Decodable { let error: String?; let detail: String?; let message: String? }


import SwiftUI

struct AuthView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State private var mode = AuthMode.password
    @State private var email = ""
    @State private var password = ""
    @State private var name = ""
    @State private var code = ""
    @State private var accepted = false
    @State private var challenge: EmailChallenge?
    @State private var sending = false
    @State private var retryAt = Date.distantPast
    @State private var error = ""

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    VStack(alignment: .leading, spacing: 12) {
                        XCSymbol(symbol: "person.crop.circle.badge.checkmark", size: 58)
                        Text(mode == .reset ? "重新设置登录密码" : "把存档，与自己的账号连接。").font(.title2.bold())
                        Text("本地文件无需登录。账号用于社区下载和个人内容，密码不会保存在本机。") .font(.subheadline).foregroundStyle(.secondary)
                    }.padding(.vertical, 10).fixedSize(horizontal: false, vertical: true)
                    Picker("登录方式", selection: $mode) { ForEach(AuthMode.allCases) { Text($0.rawValue).tag($0) } }
                }
                Section {
                    TextField("邮箱", text: $email).keyboardType(.emailAddress).textContentType(.emailAddress).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .disabled(challenge != nil)
                    if mode != .emailCode {
                        SecureField(mode == .password ? "登录密码" : "12–128 位新密码", text: $password)
                            .textContentType(mode == .password ? .password : .newPassword)
                    }
                    if mode == .register { TextField("昵称", text: $name).textContentType(.nickname) }
                }
                if mode != .password {
                    Section {
                        TextField("邮箱验证码", text: $code).keyboardType(.numberPad).textContentType(.oneTimeCode)
                        TimelineView(.periodic(from: .now, by: 1)) { context in
                            let remaining = max(0, Int(ceil(retryAt.timeIntervalSince(context.date))))
                            Button(remaining > 0 ? "\(remaining) 秒后重新发送" : "发送验证码") { sendCode() }.disabled(sending || remaining > 0 || email.isEmpty)
                        }
                        if challenge != nil { Button("更换邮箱") { challenge = nil; code = "" } }
                    } footer: { if let challenge { Text("验证码有效至 " + Date(timeIntervalSince1970: Double(challenge.expiresAt)).formatted(date: .omitted, time: .shortened)) } }
                }
                if mode == .register {
                    Section {
                        Toggle("同意服务条款与隐私政策", isOn: $accepted)
                        Link("阅读服务条款", destination: AppConfig.website.appendingPathComponent("terms"))
                        Link("阅读隐私政策", destination: AppConfig.website.appendingPathComponent("privacy"))
                    }
                }
                if !error.isEmpty { Section { InlineStatus(message: error, symbol: "exclamationmark.circle.fill", color: .red) } }
                Section {
                    Button {
                        Task {
                            error = ""
                            do {
                                try await store.authenticate(mode: mode, email: email, password: password, challenge: challenge, code: code, name: name, terms: accepted)
                                password = ""; code = ""
                                if mode == .reset { mode = .password; challenge = nil }
                            } catch { self.error = error.localizedDescription }
                        }
                    } label: {
                        HStack { Spacer(); if store.busy { ProgressView() } else { Text(mode == .reset ? "更新密码" : mode.rawValue).font(.headline) }; Spacer() }
                    }.buttonStyle(PrimaryActionStyle()).disabled(store.busy || sending)
                        .listRowInsets(EdgeInsets()).listRowBackground(Color.clear)
                }
                if mode == .password { Section { Button("忘记密码") { mode = .reset }; Button("使用邮箱验证码登录") { mode = .emailCode } } }
            }.nativeForm().navigationTitle("xcsave 账号").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("取消") { password = ""; dismiss() }.disabled(store.busy) } }
                .onChange(of: mode) { _ in challenge = nil; code = ""; password = ""; error = "" }
                .interactiveDismissDisabled(store.busy)
        }
    }
    private func sendCode() {
        sending = true; error = ""
        Task {
            defer { sending = false }
            do {
                let result = try await store.requestCode(email: email, purpose: mode.purpose)
                challenge = result; retryAt = Date().addingTimeInterval(Double(max(1, result.retryAfter)))
            } catch { self.error = error.localizedDescription }
        }
    }
}

struct AccountView: View {
    @EnvironmentObject private var store: AppStore
    @AppStorage("native.theme") private var theme = "system"
    @State private var logout = false
    @State private var deleteAccount = false
    @State private var legacy = false
    var body: some View {
        NavigationStack {
            List {
                Section {
                    HStack(spacing: 18) {
                        XCSymbol(symbol: store.account == nil ? "person.crop.circle" : "person.crop.circle.fill", size: 58)
                        VStack(alignment: .leading, spacing: 7) {
                            Text(store.account?.name ?? "你的随身存档库").font(.title3.bold())
                            Text(store.account?.email ?? "本地文件无需登录，在线内容按需连接。") .font(.subheadline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                            StatusBadge(title: store.account == nil ? "本地模式" : "账号已连接", symbol: store.account == nil ? "internaldrive" : "checkmark.circle.fill")
                        }
                    }.padding(.vertical, 14)
                    if store.account == nil { Button { store.showAuth = true } label: { Label("登录或注册", systemImage: "person.badge.plus") } }
                    else { DetailValue(title: "账号 ID", value: store.account?.id ?? "").font(.subheadline) }
                }
                Section("偏好") {
                    Picker("外观", selection: $theme) { Text("跟随系统").tag("system"); Text("浅色").tag("light"); Text("深色").tag("dark") }
                    NavigationLink { DevicesView() } label: { Label("主机与工作区", systemImage: "gamecontroller") }
                    NavigationLink { ServicesView() } label: { Label("个人存档服务", systemImage: "cloud") }
                }
                Section("本地数据") {
                    DetailValue(title: "文件数量", value: String(store.saves.count))
                    DetailValue(title: "存档占用", value: ByteCountFormatter.string(fromByteCount: store.storageBytes, countStyle: .file))
                    Button { legacy = true } label: { Label("复制旧版导入文件", systemImage: "doc.on.doc") }.disabled(store.isImporting)
                    Text("新版复制独立副本；不会搬动旧版文件或读取旧版钥匙串引用。升级后请重新登录。") .font(.caption).foregroundStyle(.secondary)
                }
                Section("关于") {
                    DetailValue(title: "版本", value: AppConfig.version + " / " + AppConfig.build)
                    Link(destination: URL(string: "https://github.com/XingChenwa/xcsave/releases")!) { Label("GitHub 版本与构建", systemImage: "arrow.down.circle") }
                    Link(destination: AppConfig.website) { Label("官网与帮助", systemImage: "questionmark.circle") }
                    Link(destination: AppConfig.website.appendingPathComponent("privacy")) { Label("隐私政策", systemImage: "hand.raised") }
                    Link(destination: AppConfig.website.appendingPathComponent("terms")) { Label("服务条款", systemImage: "doc.text") }
                    NavigationLink { LicensesView() } label: { Label("开源与致谢", systemImage: "heart.text.square") }
                }
                if store.account != nil {
                    Section {
                        Button("退出登录", role: .destructive) { logout = true }.disabled(store.busy)
                        Button("注销 xcsave 账号", role: .destructive) { deleteAccount = true }.disabled(store.busy)
                    }
                }
            }.nativeForm().navigationTitle("我的")
                .confirmationDialog("退出 xcsave 账号？", isPresented: $logout, titleVisibility: .visible) { Button("退出登录", role: .destructive) { Task { await store.logout() } } } message: { Text("本机存档与存档服务授权会保留。") }
                .confirmationDialog("复制旧版导入文件？", isPresented: $legacy, titleVisibility: .visible) { Button("复制到新版存档库") { Task { await store.migrateLegacy() } } } message: { Text("只从已知旧版目录复制普通导入文件，重复项跳过；不会自动迁移主机备份或移动原件。") }
                .sheet(isPresented: $deleteAccount) { DeleteAccountView() }
        }
    }
}

struct DeleteAccountView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State private var challenge: EmailChallenge?
    @State private var code = ""
    @State private var sending = false
    @State private var deleting = false
    @State private var confirmed = false
    @State private var error = ""
    var body: some View {
        NavigationStack {
            Form {
                Section { Text("注销账号是不可撤销的操作。请先保存你需要的在线内容。此操作不删除本机导入的存档，也不注销独立的 SaveNexus 账号。") .foregroundStyle(.secondary) }
                Section("验证当前邮箱") {
                    Text(store.account?.email ?? "")
                    TextField("邮箱验证码", text: $code).keyboardType(.numberPad).textContentType(.oneTimeCode)
                    Button(challenge == nil ? "发送注销验证码" : "验证码已发送") {
                        guard let account = store.account else { return }
                        sending = true
                        Task {
                            defer { sending = false }
                            do { challenge = try await store.requestCode(email: account.email, purpose: "delete") }
                            catch { self.error = error.localizedDescription }
                        }
                    }.disabled(sending || challenge != nil)
                }
                if !error.isEmpty { Section { InlineStatus(message: error, symbol: "exclamationmark.circle.fill", color: .red) } }
                Section { Button("永久注销账号", role: .destructive) { confirmed = true }.disabled(deleting || challenge == nil || code.isEmpty) }
            }.nativeForm().navigationTitle("注销账号").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() }.disabled(deleting) } }
                .interactiveDismissDisabled(deleting)
                .confirmationDialog("永久注销这个 xcsave 账号？", isPresented: $confirmed, titleVisibility: .visible) {
                    Button("确认永久注销", role: .destructive) {
                        guard let challenge else { return }
                        deleting = true
                        Task {
                            defer { deleting = false }
                            do { try await store.deleteAccount(challenge: challenge, code: code); dismiss() }
                            catch { self.error = error.localizedDescription }
                        }
                    }
                }
        }
    }
}

struct LicensesView: View {
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                Text("xcsave 原生移动端").font(.title2.bold())
                Text("界面、网络、文件与账号管理使用 Swift 和系统框架。游戏编辑通过随应用编译的 XCSaveEngine 库调用现有引擎，保留各引擎原有许可证与作者声明。")
                Text("原始备份、未知数据和未修改字段由现有引擎处理，客户端不研究或重写加密算法。")
                ForEach(["LICENSE", "NOTICE"], id: \.self) { name in
                    if let url = Bundle.main.url(forResource: name, withExtension: "txt"), let text = try? String(contentsOf: url, encoding: .utf8) {
                        DisclosureGroup(name) { Text(text).font(.system(.caption, design: .monospaced)).textSelection(.enabled) }
                    }
                }
            }.padding(20).frame(maxWidth: 820, alignment: .leading).frame(maxWidth: .infinity)
        }.nativePage().navigationTitle("开源与致谢").navigationBarTitleDisplayMode(.inline)
    }
}


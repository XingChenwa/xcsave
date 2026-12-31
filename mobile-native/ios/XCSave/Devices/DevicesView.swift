import SwiftUI
import UIKit

struct DevicesView: View {
    @EnvironmentObject private var console: NativeConsoleStore
    @EnvironmentObject private var service: SaveNexusStore
    @Environment(\.openURL) private var openURL
    @State private var target = ""
    @State private var manual = false
    @State private var downloadConfirm = false
    @State private var pairConfirm = false
    @State private var exportLegacy = false
    @State private var legacyID = ""
    @State private var didSearch = false
    @State private var choosingConsole = true
    @State private var buildHelp = false
    @State private var showAddress = false

    private var fullLAN: Bool { ConsoleNetworkAccess.fullLANEnabled }
    private var hasConsole: Bool { console.selectedConsole != .null }
    private var discovering: Bool { console.status["state"].text == "discovering" }
    private var selectedName: String {
        let name = console.selectedConsole["name"].text
        return name.isEmpty ? "我的 PS5" : name
    }

    var body: some View {
        List {
            introduction
            if console.busy || !console.status["message"].text.isEmpty { taskStatus }
            if !console.error.isEmpty { errorSection }
            if !hasConsole || choosingConsole { discoverySection }
            if hasConsole {
                selectedConsoleSection
                if !choosingConsole { pairingSection }
                if !choosingConsole && !console.users.isEmpty { gamesSection }
                if !choosingConsole && !console.gameEntries.isEmpty { downloadSection }
            }
            backupsSection
            if !console.legacyBackups.isEmpty { legacySection }
            advancedSection
        }
        .listStyle(.insetGrouped).scrollContentBackground(.hidden).background(Palette.canvas)
        .navigationTitle("连接 PS5").navigationBarTitleDisplayMode(.large)
        .task { await console.configure(); choosingConsole = !hasConsole }
        .sheet(isPresented: $manual) { ManualConsoleView() }
        .alert("此版本未启用附近搜索", isPresented: $buildHelp) {
            Button("使用 IP 诊断") { showAddress = true }
            Button("知道了", role: .cancel) {}
        } message: {
            Text("附近搜索与完整主机传输需要安装已获 Apple 多播授权的主机连接版本。当前版本可诊断指定 IP、管理本机备份。打开本地网络开关不能代替签名授权。")
        }
        .onChange(of: console.selectedConsole) { value in if value != .null { choosingConsole = false } }
        .confirmationDialog("导出这份旧版主机备份？", isPresented: $exportLegacy, titleVisibility: .visible) {
            Button("创建完整 ZIP 并分享") { Task { await console.exportLegacy(legacyID) } }
        } message: { Text("在新目录生成导出包，保留旧文件。旧备份不会自动获得主机传回权限。") }
        .confirmationDialog("为选定主机建立配对？", isPresented: $pairConfirm, titleVisibility: .visible) {
            Button("开始配对") { if fullLAN { Task { await console.pair() } } }
        } message: { Text("确认目标为你的 PS5，并按主机屏幕提示完成操作。") }
        .confirmationDialog("下载此游戏的存档副本？", isPresented: $downloadConfirm, titleVisibility: .visible) {
            Button("下载并准备工作区") { if fullLAN { Task { await console.download() } } }
        } message: { Text("会使用已连接的存档服务处理副本。不会自动传回或覆盖主机存档。") }
    }

    private var introduction: some View {
        Section {
            HStack(alignment: .top, spacing: 14) {
                XCSymbol(symbol: "gamecontroller.fill", size: 48)
                VStack(alignment: .leading, spacing: 7) {
                    Text(hasConsole ? "已选好主机，继续下一步" : "先找到你的 PS5").font(.headline)
                    Text("iPhone 和 PS5 连接同一路由器，在 PS5 开启数据传输后搜索。")
                        .font(.subheadline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }.padding(.vertical, 5)
        }
    }

    private var discoverySection: some View {
        Section {
            Button(action: searchNearby) {
                HStack(spacing: 10) {
                    if discovering { ProgressView().tint(Color(uiColor: .systemBackground)) }
                    else { Image(systemName: "dot.radiowaves.left.and.right") }
                    Text(discovering ? "正在搜索附近 PS5…" : "搜索附近 PS5")
                }
            }.buttonStyle(PrimaryActionStyle()).disabled(console.busy)
            if !fullLAN {
                Label("当前版本仅支持 IP 诊断", systemImage: "info.circle")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if discovering {
                Text("正在等待同一局域网内的主机响应，请保持应用在前台。")
                    .font(.subheadline).foregroundStyle(.secondary)
            } else if !console.consoles.isEmpty {
                Text("找到 \(console.consoles.count) 台主机，点选要连接的一台。")
                    .font(.subheadline).foregroundStyle(.secondary)
                ForEach(console.consoles, id: \.self) { item in
                    consoleRow(item)
                }
            } else if didSearch {
                VStack(alignment: .leading, spacing: 9) {
                    Label("暂未找到 PS5", systemImage: "wifi.exclamationmark").font(.headline)
                    Text("确认主机已开启数据传输、手机与主机在同一路由器。无响应不一定代表主机离线或权限被拒绝。")
                        .font(.subheadline).foregroundStyle(.secondary)
                    Button("再搜索一次", action: searchNearby).frame(minHeight: 44).disabled(console.busy)
                    Button("打开应用设置，检查本地网络", action: openAppSettings).frame(minHeight: 44)
                }.padding(.vertical, 6)
            }
            DisclosureGroup(isExpanded: $showAddress) { addressLookup } label: {
                Label(fullLAN ? "知道主机 IP？直接查找" : "使用指定 IP 诊断", systemImage: "scope")
            }
        } header: { Text("1 · 搜索并选择主机") }
    }

    private func consoleRow(_ item: JSONValue) -> some View {
        Button {
            console.selectConsole(item)
            choosingConsole = false
        } label: {
            HStack(spacing: 12) {
                XCSymbol(symbol: "gamecontroller", size: 42)
                VStack(alignment: .leading, spacing: 5) {
                    Text(item["name"].text.isEmpty ? "PS5" : item["name"].text)
                        .font(.headline).foregroundStyle(.primary)
                    Text(item["host"].text).font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer(minLength: 8)
                Image(systemName: item["hostId"] == console.selectedConsole["hostId"] ? "checkmark.circle.fill" : "chevron.right")
                    .foregroundStyle(Palette.accent)
            }.frame(minHeight: 54).contentShape(Rectangle())
        }.disabled(console.busy)
    }

    private var selectedConsoleSection: some View {
        Section {
            HStack(alignment: .top, spacing: 12) {
                XCSymbol(symbol: "checkmark.circle.fill", size: 42)
                VStack(alignment: .leading, spacing: 5) {
                    Text(selectedName).font(.headline)
                    Text(console.selectedConsole["host"].text).font(.subheadline).foregroundStyle(.secondary)
                    Text("已选择此主机").font(.caption).foregroundStyle(Palette.accent)
                }
            }.padding(.vertical, 4)
            Button(choosingConsole ? "继续使用此主机" : "更换主机") { choosingConsole.toggle() }
                .frame(minHeight: 44).disabled(console.busy)
        } header: { Text("目标主机") }
    }

    private var pairingSection: some View {
        Section {
            if !fullLAN {
                Label("当前版本无法进行主机配对与传输", systemImage: "lock").font(.subheadline)
                Button("查看所需版本与权限") { buildHelp = true }.frame(minHeight: 44)
            } else if service.grant == nil {
                VStack(alignment: .leading, spacing: 8) {
                    Text("下一步：连接你的存档服务").font(.headline)
                    Text("主机配对与存档处理会使用你的服务授权。搜索主机无需连接服务。")
                        .font(.subheadline).foregroundStyle(.secondary)
                }.padding(.vertical, 4)
                NavigationLink { ServicesView() } label: { Label("连接存档服务", systemImage: "cloud") }
                    .frame(minHeight: 44)
            } else {
                Button { pairConfirm = true } label: { Label("配对此 PS5", systemImage: "link") }
                    .buttonStyle(PrimaryActionStyle()).disabled(console.busy)
                Button { Task { await console.catalog() } } label: { Label("读取主机用户与游戏", systemImage: "list.bullet.rectangle") }
                    .frame(minHeight: 44).disabled(console.busy)
                Text("首次使用先配对；已有配对信息时可直接读取游戏。按 PS5 屏幕提示继续。")
                    .font(.caption).foregroundStyle(.secondary)
            }
        } header: { Text("2 · 配对与读取存档") }
    }

    private var gamesSection: some View {
        Section {
            Picker("主机用户", selection: $console.selectedUser) {
                ForEach(console.users, id: \.self) { user in
                    Text(user["name"].text.isEmpty ? user["id"].text : user["name"].text).tag(user["id"].text)
                }
            }.onChange(of: console.selectedUser) { _ in
                console.selectedTitle = console.games.first?["titleId"].text ?? ""; console.selectedEntries = []
            }.disabled(console.busy)
            if console.games.isEmpty {
                Text("此用户暂无可读取的游戏存档。可切换用户，或重新读取主机列表。")
                    .font(.subheadline).foregroundStyle(.secondary)
            } else {
                Picker("游戏", selection: $console.selectedTitle) {
                    ForEach(console.games, id: \.self) { game in
                        Text(game["title"].text.isEmpty ? game["titleId"].text : game["title"].text).tag(game["titleId"].text)
                    }
                }.onChange(of: console.selectedTitle) { _ in console.selectedEntries = [] }.disabled(console.busy)
            }
        } header: { Text("3 · 选择用户与游戏") }
    }

    private var downloadSection: some View {
        Section {
            Label("\(console.gameEntries.count) 个存档文件", systemImage: "folder.fill").font(.headline)
            Button { downloadConfirm = true } label: { Label("下载此游戏的存档", systemImage: "square.and.arrow.down") }
                .buttonStyle(PrimaryActionStyle()).disabled(!fullLAN || console.busy || service.grant == nil)
            DisclosureGroup("查看将下载的文件") {
                ForEach(console.gameEntries, id: \.self) { entry in
                    VStack(alignment: .leading, spacing: 5) {
                        Text(entry["path"].text.components(separatedBy: "/").last(where: { !$0.isEmpty }) ?? entry["path"].text).font(.subheadline)
                        Text(ByteCountFormatter.string(fromByteCount: Int64(entry["size"].number ?? 0), countStyle: .file))
                            .font(.caption).foregroundStyle(.secondary)
                    }.padding(.vertical, 4)
                }
            }
        } header: { Text("4 · 保存到本机") } footer: {
            Text("下载完整游戏目录并创建工作副本。完成后在下方“本机备份”继续编辑或导出。")
        }
    }

    private var backupsSection: some View {
        Section {
            if console.backups.isEmpty {
                Label("下载完成后，备份会显示在这里", systemImage: "externaldrive")
                    .font(.subheadline).foregroundStyle(.secondary).padding(.vertical, 8)
            }
            ForEach(console.backups, id: \.self) { backup in
                NavigationLink { ConsoleBackupView(backupID: backup["id"].text) } label: {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(backup["title"].text.isEmpty ? backup["titleId"].text : backup["title"].text).font(.headline)
                        Text(backup["titleId"].text + " · 用户 " + backup["owner"].text).font(.caption).foregroundStyle(.secondary)
                        Text(Date(timeIntervalSince1970: backup["createdAt"].number ?? 0), format: .dateTime.month().day().hour().minute()).font(.caption).foregroundStyle(.secondary)
                        if backup["pendingReceipt"].bool {
                            Label("主机已确认，服务回执待重试", systemImage: "clock.arrow.circlepath").font(.caption).foregroundStyle(.orange)
                        }
                    }.padding(.vertical, 5)
                }
            }
            if !console.backups.isEmpty {
                Text("点开备份即可编辑、导出，或检查修改后传回 PS5。")
                    .font(.caption).foregroundStyle(.secondary)
            }
        } header: { Text("本机备份") }
    }

    private var legacySection: some View {
        Section {
            DisclosureGroup("旧版备份 · 只读导出") {
                ForEach(console.legacyBackups, id: \.self) { backup in
                    Button {
                        legacyID = backup["id"].text; exportLegacy = true
                    } label: {
                        VStack(alignment: .leading, spacing: 7) {
                            Text(backup["title"].text.isEmpty ? backup["titleId"].text : backup["title"].text).font(.headline).foregroundStyle(.primary)
                            Text(backup["titleId"].text + " · " + backup["images"].text + " 个镜像").font(.caption).foregroundStyle(.secondary)
                            Label("导出完整备份 ZIP", systemImage: "square.and.arrow.up").font(.subheadline)
                        }.padding(.vertical, 5)
                    }.disabled(console.busy)
                }
                Text("保留旧文件。未重新验证来源与基线的旧备份不能直接传回主机。")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private var taskStatus: some View {
        Section {
            if !console.status["message"].text.isEmpty { Text(console.status["message"].text).font(.subheadline) }
            if console.busy {
                if let fraction = console.progress { ProgressView(value: fraction) } else { ProgressView() }
                Label("请保持应用在前台，并留意 PS5 屏幕提示", systemImage: "iphone").font(.caption).foregroundStyle(.secondary)
                Button("取消当前操作", role: .cancel) { Task { await console.cancel() } }.frame(minHeight: 44)
            }
        } header: { Text("当前进度") }
    }

    private var errorSection: some View {
        Section {
            Label("操作未完成", systemImage: "exclamationmark.triangle.fill").font(.headline).foregroundStyle(.red)
            Text(console.error).font(.subheadline).textSelection(.enabled)
            Button("打开应用设置，检查本地网络", action: openAppSettings).frame(minHeight: 44)
            Text("已有本机备份不受影响。可在下方高级选项查看实际收发结果。")
                .font(.caption).foregroundStyle(.secondary)
        }
    }

    private var advancedSection: some View {
        Section {
            DisclosureGroup("更多选项与连接诊断") {
                Label(ConsoleNetworkAccess.modeTitle, systemImage: fullLAN ? "network" : "checkmark.shield")
                    .font(.subheadline.weight(.semibold)).foregroundStyle(Palette.accent)
                Text(ConsoleNetworkAccess.modeDetail).font(.caption).foregroundStyle(.secondary)
                Text("本地网络访问与多播签名授权缺一不可。指定 IP 诊断不会解除配对与传输限制。")
                    .font(.caption).foregroundStyle(.secondary)
                Button("打开应用设置", action: openAppSettings).frame(minHeight: 44)
                Button("手动填写主机信息") { manual = true }.frame(minHeight: 44).disabled(console.busy)
                connectionDiagnostics
                Button("重新读取本机备份") { Task { await console.refreshBackups() } }.frame(minHeight: 44).disabled(console.busy)
                Button("重试已确认的服务回执") { Task { await console.retryReceipts() } }.frame(minHeight: 44).disabled(console.busy || service.grant == nil)
                NavigationLink { ServicesView() } label: { Label("管理存档服务", systemImage: "cloud") }.frame(minHeight: 44)
                Button("关闭当前主机连接", role: .destructive) { Task { await console.closeConnection() } }
                    .frame(minHeight: 44).disabled(!console.busy && console.users.isEmpty)
            }
        }
    }

    private func searchNearby() {
        guard !console.busy else { return }
        guard fullLAN else { buildHelp = true; return }
        choosingConsole = true; didSearch = true
        Task { await console.discover() }
    }

    private func openAppSettings() {
        guard let url = URL(string: UIApplication.openSettingsURLString) else { return }
        openURL(url)
    }

    private var addressLookup: some View {
        VStack(alignment: .leading, spacing: 12) {
            TextField("PS5 的 IP，例如 192.168.1.20", text: $target)
                .keyboardType(.numbersAndPunctuation).textInputAutocapitalization(.never).autocorrectionDisabled()
                .textFieldStyle(.roundedBorder).accessibilityLabel("PS5 局域网 IPv4 地址")
            Button {
                do {
                    let address = try ConsoleNetworkAccess.validatedUnicastTarget(target)
                    didSearch = true
                    Task { await console.discover(target: address) }
                } catch { console.error = error.localizedDescription }
            } label: { Label(fullLAN ? "查找此 PS5" : "诊断此 IP", systemImage: "scope") }
                .disabled(console.busy || target.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty).frame(minHeight: 44)
            if !fullLAN { Text("IP 诊断仅用于检查此地址的响应，不能完成主机配对或传输。") .font(.caption).foregroundStyle(.secondary) }
        }.padding(.vertical, 6)
    }

    private var connectionDiagnostics: some View {
        DisclosureGroup {
            let report = console.status["discoveryDiagnostics"]
            VStack(alignment: .leading, spacing: 12) {
                Text("无响应不能直接判断为本地网络权限已拒绝。允许系统提示后，可再次搜索或诊断。")
                    .font(.caption).foregroundStyle(.secondary)
                if report == .null {
                    Text("完成一次搜索后显示发送、接收与解析结果。").font(.caption).foregroundStyle(.secondary)
                } else {
                    Text("发送 \(report["sendSuccess"].text) · 发送失败 \(report["sendFailed"].text) · 接收 \(report["received"].text) · 解析 \(report["parsed"].text)")
                        .font(.caption.monospacedDigit()).textSelection(.enabled)
                    ForEach(Array(report["routes"].array.prefix(8).enumerated()), id: \.offset) { _, route in
                        Text(route["interfaceName"].text + " · " + route["localAddress"].text + " → " + route["broadcastAddress"].text)
                            .font(.system(.caption2, design: .monospaced)).foregroundStyle(.secondary).textSelection(.enabled)
                    }
                    ForEach(Array(report["errors"].array.prefix(6).enumerated()), id: \.offset) { _, failure in
                        Text(failure["stage"].text + " · " + String(failure["error"].text.prefix(240)))
                            .font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
                    }
                }
            }.padding(.vertical, 8)
        } label: { Label("查看搜索收发记录", systemImage: "waveform.path.ecg") }
    }
}

struct ManualConsoleView: View {
    @EnvironmentObject private var console: NativeConsoleStore
    @Environment(\.dismiss) private var dismiss
    @State private var host = ""
    @State private var hostID = ""
    @State private var firmware = ""
    @State private var name = "PS5"
    @State private var error = ""
    var body: some View {
        NavigationStack {
            Form {
                Section("目标主机") {
                    TextField("IPv4 地址", text: $host).keyboardType(.numbersAndPunctuation)
                    TextField("12 位主机 ID", text: $hostID)
                    TextField("8 位固件版本值", text: $firmware)
                    TextField("名称", text: $name)
                }.textInputAutocapitalization(.never).autocorrectionDisabled()
                Section {
                    Text("优先使用发现结果。手动信息应来自你自己的主机；主机 ID 和固件必须准确，不能用用户编号替代。") .font(.footnote).foregroundStyle(.secondary)
                    if !ConsoleNetworkAccess.fullLANEnabled { Text(ConsoleNetworkAccess.fullLANRequiredMessage).font(.footnote).foregroundStyle(.secondary) }
                }
                if !error.isEmpty { Section { Text(error).foregroundStyle(.red) } }
            }.navigationTitle("手动主机信息").navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("使用") {
                            let address = host.trimmingCharacters(in: .whitespacesAndNewlines)
                            guard (try? ConsoleNetworkAccess.validatedUnicastTarget(address)) != nil,
                                  hostID.range(of: "^[a-fA-F0-9]{12}$", options: .regularExpression) != nil,
                                  firmware.range(of: "^[a-fA-F0-9]{8}$", options: .regularExpression) != nil else { error = "请填写有效 IPv4、12 位主机 ID 和 8 位固件值。"; return }
                            console.selectConsole(.object(["host": .string(address), "hostId": .string(hostID.lowercased()), "firmware": .string(firmware.lowercased()), "name": .string(name.isEmpty ? "PS5" : name)]))
                            dismiss()
                        }
                    }
                }
        }
    }
}

struct ConsoleBackupView: View {
    @EnvironmentObject private var console: NativeConsoleStore
    let backupID: String
    @State private var abandon = false
    private var backup: JSONValue { console.backups.first { $0["id"].text == backupID } ?? .null }
    var body: some View {
        List {
            Section {
                Text(backup["title"].text.isEmpty ? backup["titleId"].text : backup["title"].text).font(.title3.bold())
                detail("游戏", backup["titleId"].text)
                detail("主机", backup["console"]["name"].text + " · " + backup["console"]["host"].text)
                detail("用户", backup["owner"].text)
                detail("镜像", backup["images"].text)
                detail("文件", backup["files"].text)
                detail("大小", ByteCountFormatter.string(fromByteCount: Int64(backup["bytes"].number ?? 0), countStyle: .file))
            }
            if !console.error.isEmpty { Section { Text(console.error).font(.subheadline).foregroundStyle(.red) } }
            Section {
                let matching = console.matchingModules(backup)
                if matching.isEmpty { Text("当前内置编辑器尚未支持这个游戏。原始备份仍可导出。").foregroundStyle(.secondary) }
                ForEach(matching, id: \.self) { module in
                    Button {
                        console.openEditor(module, backup: backup)
                    } label: { Label(module["name"].text.isEmpty ? (module["name"]["zh"].text.isEmpty ? module["id"].text : module["name"]["zh"].text) : module["name"].text, systemImage: "slider.horizontal.3") }.disabled(console.busy)
                }
            } header: { Text("编辑工作副本") } footer: { Text("只修改当前备份的已注册工作副本，保留原加密镜像。保存并关闭编辑器后，主机传回预览才会读取修改结果。") }
            Section("导出与传回") {
                Button { console.export(backup) } label: { Label("导出原始工作区包", systemImage: "square.and.arrow.up") }.disabled(console.busy)
                Button { Task { await console.prepareReturn(backup) } } label: { Label(ConsoleNetworkAccess.fullLANEnabled ? "检查修改并预览传回" : "检查本机修改", systemImage: "arrow.triangle.2.circlepath") }.disabled(console.busy || console.editor != nil)
                if !ConsoleNetworkAccess.fullLANEnabled { Text("可先预览本机改动。实际传回需要完整局域网构建及已授权的多播签名。") .font(.caption).foregroundStyle(.secondary) }
                if backup["pendingReceipt"].bool { Button("重试主机已确认的回执") { Task { await console.retryReceipts() } }.disabled(console.busy) }
                Button("放弃尚未确认的服务预占", role: .destructive) { abandon = true }.disabled(console.busy)
            }
            Section { Text("本机备份编号：" + backupID).font(.system(.caption, design: .monospaced)).textSelection(.enabled) }
        }.navigationTitle("主机备份").navigationBarTitleDisplayMode(.inline)
            .sheet(item: $console.editor, onDismiss: { Task { await console.refreshBackups() } }) { launch in
                NativeEditorView(moduleID: launch.moduleID, input: launch.source, backupID: launch.backupID)
            }
            .sheet(isPresented: Binding(get: { console.preview != nil }, set: { if !$0 { console.preview = nil } })) { ReturnPreviewView() }
            .confirmationDialog("放弃未获主机确认的传回预占？", isPresented: $abandon, titleVisibility: .visible) {
                Button("确认放弃并释放", role: .destructive) { Task { await console.abandonReturn(backupID) } }
            } message: { Text("仅释放本次尚未确认的服务预占。已由主机确认的传回只能重试回执，不会被此操作取消。") }
    }
    private func detail(_ name: String, _ value: String) -> some View { HStack(alignment: .top) { Text(name).foregroundStyle(.secondary); Spacer(); Text(value).multilineTextAlignment(.trailing).textSelection(.enabled) } }
}

struct ReturnPreviewView: View {
    @EnvironmentObject private var console: NativeConsoleStore
    @Environment(\.dismiss) private var dismiss
    @State private var confirm = false
    private var preview: JSONValue { console.preview ?? .null }
    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Label("确认修改后，再传回自己的主机", systemImage: "checkmark.shield").font(.headline)
                    Text("只传输预览列出的改动镜像。文件、原备份或工作区发生变化后，旧的确认令牌会失效，必须重新检查。") .font(.subheadline).foregroundStyle(.secondary)
                }
                Section("改动镜像") {
                    ForEach(preview["changedImages"].array, id: \.self) { image in
                        VStack(alignment: .leading, spacing: 6) {
                            Text(image["name"].text).font(.headline)
                            Text(ByteCountFormatter.string(fromByteCount: Int64(image["beforeSize"].number ?? 0), countStyle: .file) + " → " + ByteCountFormatter.string(fromByteCount: Int64(image["size"].number ?? 0), countStyle: .file)).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    if preview["changedImages"].array.isEmpty { Text("没有可传回的修改。").foregroundStyle(.secondary) }
                }
                Section {
                    Text("备份编号：" + preview["backupId"].text).font(.caption).textSelection(.enabled)
                    Text("预览有效至 " + Date(timeIntervalSince1970: preview["expiresAt"].number ?? 0).formatted(date: .omitted, time: .shortened)).font(.caption).foregroundStyle(.secondary)
                    Button("确认传回主机") { confirm = true }.disabled(!ConsoleNetworkAccess.fullLANEnabled || console.busy || preview["changedImages"].array.isEmpty)
                } footer: { Text("操作会使用你的存档服务配额。主机实际确认完成后才提交服务回执，失败与待回执记录保留用于恢复。") }
            }.navigationTitle("传回预览").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("返回") { console.preview = nil; dismiss() } } }
                .confirmationDialog("把这些修改传回对应 PS5？", isPresented: $confirm, titleVisibility: .visible) {
                    Button("确认传回") { Task { await console.confirmReturn(); dismiss() } }
                } message: { Text("确认目标主机、用户与游戏正确，按主机提示完成接收。原加密备份保留。") }
        }
    }
}

import SwiftUI

struct ServicesView: View {
    @EnvironmentObject private var store: AppStore
    @EnvironmentObject private var service: SaveNexusStore
    @Environment(\.openURL) private var openURL
    @State private var selection = Set<UUID>()
    @State private var submit = false
    @State private var job = ""
    @State private var share: ShareItem?
    @State private var connecting = false
    @State private var error = ""
    private var selectedFiles: [LocalSave] { store.saves.filter { selection.contains($0.id) } }
    private var selectedBytes: Int64 { selectedFiles.reduce(0) { $0 + $1.bytes } }

    var body: some View {
            Form {
                Section {
                    VStack(alignment: .leading, spacing: 14) {
                        HStack(alignment: .top) {
                            XCSymbol(symbol: "cloud.fill", size: 56, color: .blue)
                            Spacer(minLength: 12)
                            StatusBadge(title: service.grant == nil ? "尚未连接" : "已授权", symbol: service.grant == nil ? "link" : "checkmark.circle.fill", color: service.grant == nil ? .secondary : Palette.accent)
                        }
                        Text("SaveNexus(CN)").font(.title2.bold())
                        Text("连接个人服务账号，提交存档副本并取回处理结果。授权在系统浏览器中完成。") .font(.subheadline).foregroundStyle(.secondary).lineSpacing(3).fixedSize(horizontal: false, vertical: true)
                    }.padding(.vertical, 8)
                    if let grant = service.grant {
                        Text(grant.username.isEmpty ? "已授权，等待验证账号" : grant.username).font(.headline)
                        Button("重新验证服务账号") { Task { do { try await service.refreshIdentity() } catch { self.error = error.localizedDescription } } }.disabled(service.processing || service.consoleBusy)
                        DetailValue(title: "授权有效至", value: grant.expiresAt.formatted(date: .abbreviated, time: .shortened)).font(.subheadline)
                        Button("断开本机授权", role: .destructive) { Task { await service.disconnect() } }.disabled(service.processing || service.consoleBusy)
                    } else if service.waiting {
                        VStack(alignment: .leading, spacing: 7) {
                            Text("在浏览器输入授权码").font(.caption).foregroundStyle(.secondary)
                            Text(service.userCode).font(.system(.title2, design: .monospaced).weight(.semibold)).textSelection(.enabled).accessibilityLabel("授权码，" + service.userCode)
                        }.padding(.vertical, 8)
                        ProgressView("在系统浏览器确认后，会自动返回授权状态。")
                        Link("在浏览器继续授权", destination: URL(string: "https://notgot.xyz/device#user_code=" + service.userCode)!)
                        Button("取消授权") { service.cancelAuthorization() }
                    } else {
                        Toggle("在本机记住授权", isOn: $service.remember)
                        Button(connecting ? "正在请求授权…" : "连接个人存档服务") {
                            connecting = true; error = ""
                            Task {
                                defer { connecting = false }
                                do { openURL(try await service.startAuthorization()) }
                                catch { self.error = error.localizedDescription }
                            }
                        }.disabled(connecting)
                    }
                    Toggle("使用服务 CDN 加速传输", isOn: $service.useCDN).disabled(service.processing || service.consoleBusy)
                }
                if !error.isEmpty || !service.error.isEmpty { Section { InlineStatus(message: error.isEmpty ? service.error : error, symbol: "exclamationmark.circle.fill", color: .red) } }
                if service.processing || service.consoleBusy || !service.phase.isEmpty {
                    Section("当前任务") {
                        Label(service.phase.isEmpty ? "正在准备任务" : service.phase, systemImage: service.processing || service.consoleBusy ? "arrow.triangle.2.circlepath" : "checkmark.circle").font(.headline).fixedSize(horizontal: false, vertical: true)
                        if service.processing || service.consoleBusy { ProgressView(value: service.fraction).accessibilityLabel("存档服务处理进度") }
                        if service.consoleBusy { Text("主机流程正在使用存档服务。取消与恢复请到“设备”页操作。").font(.caption).foregroundStyle(.secondary) }
                        if !service.jobID.isEmpty { Text("任务编号：" + service.jobID).font(.system(.caption, design: .monospaced)).textSelection(.enabled) }
                        if service.processing { Button("停止本机等待", role: .cancel) { service.cancelTask() } }
                        if let result = service.result {
                            Button { share = ShareItem(url: result) } label: { Label("导出或分享服务结果", systemImage: "square.and.arrow.up") }
                            Button("复制结果到我的存档") {
                                Task {
                                    do { _ = try await store.library.add(source: result, origin: "SaveNexus(CN)"); await store.reloadLibrary(); store.notice = AppNotice(message: "服务结果已复制到本机存档库。") }
                                    catch { self.error = error.localizedDescription }
                                }
                            }
                        }
                    }
                }
                if service.grant != nil {
                    Section {
                        if store.saves.isEmpty { EmptyState(symbol: "tray.and.arrow.down", title: "先准备一份存档", detail: "在“存档”页导入文件后，回来选择需要处理的副本。") }
                        ForEach(store.saves) { record in
                            Button {
                                if selection.contains(record.id) { selection.remove(record.id) } else { selection.insert(record.id) }
                            } label: {
                                HStack(spacing: 12) {
                                    SaveRow(save: record).foregroundStyle(.primary)
                                    Image(systemName: selection.contains(record.id) ? "checkmark.circle.fill" : "circle").foregroundStyle(selection.contains(record.id) ? Palette.accent : Color.secondary.opacity(0.5))
                                }
                            }.disabled(service.processing || service.consoleBusy).accessibilityValue(selection.contains(record.id) ? "已选择" : "未选择")
                        }
                        if !selectedFiles.isEmpty { DetailValue(title: "已选择 \(selectedFiles.count) 个文件", value: ByteCountFormatter.string(fromByteCount: selectedBytes, countStyle: .file)).font(.subheadline) }
                        Button { submit = true } label: { Label("发送副本到服务", systemImage: "paperplane") }.disabled(selectedFiles.isEmpty || service.processing || service.consoleBusy)
                    } header: { Text("选择要处理的本机文件") } footer: { Text("只调用已有服务的 PS5 解密操作。文件合计最多 512 MB，原始本机文件保持不变；结果导出由你确认。此操作不会将结果自动传回主机。") }
                    Section("检查已有任务") {
                        TextField("32 位任务编号", text: $job).textInputAutocapitalization(.never).autocorrectionDisabled().font(.system(.body, design: .monospaced))
                        Button("查看状态并下载结果") { service.monitor(job: job.trimmingCharacters(in: .whitespacesAndNewlines)) }.disabled(service.processing || service.consoleBusy || job.isEmpty)
                    }
                }
                Section {
                    Link("打开 SaveNexus(CN)", destination: SaveNexusStore.origin)
                    Text("任务只在你提交后发送文件。CDN 请求使用一次性票据，不携带账号或存档服务密钥；异常会为当前分片或结果回源。") .font(.caption).foregroundStyle(.secondary)
                }
            }.nativeForm().navigationTitle("存档服务")
                .confirmationDialog("把所选文件副本发送到 SaveNexus(CN)？", isPresented: $submit, titleVisibility: .visible) {
                    Button("发送 \(selectedFiles.count) 个文件") { service.submit(files: selectedFiles, library: store.library) }
                } message: { Text("这会使用你自己的服务授权与配额。原文件保留，处理结果需由你导出。") }
                .sheet(item: $share) { ShareSheet(url: $0.url) }
                .task { service.refreshLocalStatus() }
    }
}

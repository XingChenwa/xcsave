import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct RootView: View {
    @EnvironmentObject private var store: AppStore
    @EnvironmentObject private var console: NativeConsoleStore
    @Environment(\.scenePhase) private var scenePhase
    @State private var importer = false

    var body: some View {
        Group {
            if store.acceptedTerms {
                TabView(selection: $store.selectedTab) {
                    HomeView(importer: $importer).tabItem { Label("首页", systemImage: "square.grid.2x2.fill") }.tag(AppTab.home)
                    LibraryView(importer: $importer).tabItem { Label("存档", systemImage: "folder.fill") }.tag(AppTab.library)
                    NavigationStack { DevicesView() }.tabItem { Label("设备", systemImage: "gamecontroller.fill") }.tag(AppTab.devices)
                    ModulesView().tabItem { Label("模块", systemImage: "slider.horizontal.3") }.tag(AppTab.modules)
                    AccountView().tabItem { Label("我的", systemImage: "person.crop.circle.fill") }.tag(AppTab.account)
                }
            } else { WelcomeView() }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if store.acceptedTerms { ConsoleTaskCapsule(store: console) }
        }
        .task { console.setApplicationActive(scenePhase == .active); await store.start() }
        .onChange(of: scenePhase) { console.setApplicationActive($0 == .active) }
        .fileImporter(isPresented: $importer, allowedContentTypes: [.data], allowsMultipleSelection: true) { result in
            switch result {
            case .success(let urls): Task { await store.importFiles(urls) }
            case .failure(let error): store.error = AppNotice(message: error.localizedDescription)
            }
        }
        .sheet(isPresented: $store.showAuth) { AuthView() }
        .sheet(item: $store.share) { ShareSheet(url: $0.url) }
        .sheet(item: $console.share) { ShareSheet(url: $0.url) }
        .alert(item: $store.error) { notice in Alert(title: Text("操作未完成"), message: Text(notice.message), dismissButton: .default(Text("知道了"))) }
        .overlay(alignment: .bottom) {
            if let notice = store.notice {
                HStack(alignment: .top, spacing: 12) {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(Palette.accent)
                    Text(notice.message).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                    Button { store.notice = nil } label: { Image(systemName: "xmark").font(.caption) }.accessibilityLabel("关闭提示")
                }.padding(16).background(.regularMaterial, in: RoundedRectangle(cornerRadius: 20))
                    .shadow(color: .black.opacity(0.08), radius: 20, y: 6).padding(.horizontal, 18).padding(.bottom, 78)
                    .task(id: notice.id) {
                        await MainActor.run { UIAccessibility.post(notification: .announcement, argument: notice.message) }
                        try? await Task.sleep(nanoseconds: 6_000_000_000)
                        if !Task.isCancelled, store.notice?.id == notice.id { store.notice = nil }
                    }
            }
        }
    }
}

struct WelcomeView: View {
    @EnvironmentObject private var store: AppStore
    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(alignment: .leading, spacing: 25) {
                    HStack { Image("BrandIcon").resizable().frame(width: 36, height: 36).clipShape(RoundedRectangle(cornerRadius: 10)); Text("xcsave").font(.title3.weight(.semibold)); Spacer(); Text("iOS").font(.caption.weight(.medium)).padding(8).background(Palette.accent.opacity(0.08), in: Capsule()) }
                    Spacer(minLength: 12)
                    ZStack {
                        RoundedRectangle(cornerRadius: 32).fill(Palette.mint).frame(width: 120, height: 120)
                        Image(systemName: "folder.fill.badge.plus").font(.system(size: 54, weight: .medium)).foregroundStyle(Palette.accent)
                    }.frame(maxWidth: .infinity).padding(.vertical, 10).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 14) {
                        Text("存档管理，简单一点。").font(.system(.largeTitle, design: .rounded).weight(.bold)).tracking(-0.5)
                        Text("从导入到编辑、分享，常用操作一步找到。").font(.body).foregroundStyle(.secondary).lineSpacing(5)
                    }
                    VStack(alignment: .leading, spacing: 14) {
                        Label("导入文件，或连接你的 PS5", systemImage: "tray.and.arrow.down")
                        Label("使用模块编辑独立工作副本", systemImage: "slider.horizontal.3")
                        Label("一键导出，通过系统分享", systemImage: "square.and.arrow.up")
                    }.font(.subheadline).foregroundStyle(.secondary)
                    Text("本地文件无需登录。仅访问你选择的文件与本应用资料。").font(.caption).foregroundStyle(.secondary)
                    Spacer(minLength: 12)
                    Button { store.acceptTerms() } label: { HStack { Text("同意并开始使用"); Spacer(); Image(systemName: "arrow.right") } }.buttonStyle(PrimaryActionStyle())
                    VStack(spacing: 10) {
                        Text("继续即表示同意").foregroundStyle(.secondary)
                        HStack(spacing: 22) {
                            Link("服务条款", destination: AppConfig.website.appendingPathComponent("terms"))
                            Link("隐私政策", destination: AppConfig.website.appendingPathComponent("privacy"))
                        }
                    }.font(.caption).frame(maxWidth: .infinity)
                }.padding(28).frame(maxWidth: 620).frame(minHeight: geometry.size.height).frame(maxWidth: .infinity)
            }.background(Palette.canvas)
        }
    }
}

struct HomeView: View {
    @EnvironmentObject private var store: AppStore
    @EnvironmentObject private var services: SaveNexusStore
    @Binding var importer: Bool
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var metricColumns: [GridItem] { [GridItem(.adaptive(minimum: typeSize.isAccessibilitySize ? 240 : 108), spacing: 12)] }
    private var featureColumns: [GridItem] {
        Array(repeating: GridItem(.flexible(minimum: 0), spacing: 12), count: typeSize.isAccessibilitySize ? 1 : (sizeClass == .regular ? 4 : 2))
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    greeting
                    quickActions
                    recentSaves
                    Text("存档概览").font(.title3.weight(.bold))
                    LazyVGrid(columns: metricColumns, alignment: .leading, spacing: 12) {
                        Metric(title: "本地文件", value: String(store.saves.count), symbol: "folder")
                        Metric(title: "已收藏", value: String(store.favorites.count), symbol: "star")
                        Metric(title: "本机占用", value: ByteCountFormatter.string(fromByteCount: store.storageBytes, countStyle: .file), symbol: "internaldrive")
                    }
                }.padding(20).frame(maxWidth: 940).frame(maxWidth: .infinity)
            }.background(Palette.canvas).navigationTitle("工作台").navigationBarTitleDisplayMode(.inline)
                .refreshable { await store.reloadLibrary() }
        }
    }

    private var greeting: some View {
        HStack(alignment: .top, spacing: 16) {
            VStack(alignment: .leading, spacing: 7) {
                Text("XCSAVE").font(.caption.weight(.semibold)).tracking(2).foregroundStyle(Palette.accent)
                Text(store.account.map { "你好，" + $0.name } ?? "继续你的游戏进度")
                    .font(.title2.weight(.bold)).fixedSize(horizontal: false, vertical: true)
                Text("导入、连接、编辑，随手就能完成。").font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            Button { store.selectedTab = .account } label: { XCSymbol(symbol: "person.crop.circle.fill", size: 46) }
                .buttonStyle(.plain).accessibilityLabel("打开我的账号")
        }
    }

    private var quickActions: some View {
        LazyVGrid(columns: featureColumns, alignment: .leading, spacing: 12) {
            Button { importer = true } label: {
                DashboardFeature(symbol: "plus", title: store.isImporting ? "正在导入…" : "导入存档", detail: "从文件或 iCloud 选择", color: Palette.accent, emphasized: true)
            }.buttonStyle(.plain).disabled(store.isImporting)
            Button { store.selectedTab = .devices } label: {
                DashboardFeature(symbol: "gamecontroller.fill", title: "连接 PS5", detail: "主机、备份与工作区", color: .indigo)
            }.buttonStyle(.plain)
            Button { store.selectedTab = .modules } label: {
                DashboardFeature(symbol: "slider.horizontal.3", title: "模块编辑", detail: "修改独立工作副本", color: Palette.accent)
            }.buttonStyle(.plain)
            NavigationLink { ServicesView() } label: {
                DashboardFeature(symbol: "cloud.fill", title: "存档服务", detail: services.grant == nil ? "连接 SaveNexus" : "SaveNexus 已连接", color: .blue)
            }.buttonStyle(.plain)
        }
    }

    private var recentSaves: some View {
        VStack(alignment: .leading, spacing: 13) {
            HStack(alignment: .firstTextBaseline) {
                Text("最近导入").font(.title3.weight(.bold))
                Spacer()
                Button("查看全部") { store.selectedTab = .library }.font(.subheadline).frame(minHeight: 44)
            }
            if store.saves.isEmpty {
                Card {
                    HStack(alignment: .top, spacing: 14) {
                        XCSymbol(symbol: "tray", size: 44)
                        VStack(alignment: .leading, spacing: 5) {
                            Text("还没有存档").font(.headline)
                            Text("点上方“导入存档”，或连接 PS5 创建备份。").font(.subheadline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
            } else {
                Card {
                    ForEach(Array(store.saves.prefix(3))) { save in
                        NavigationLink { SaveDetailView(save: save) } label: {
                            HStack {
                                SaveRow(save: save).foregroundStyle(.primary)
                                Image(systemName: "chevron.right").font(.caption.weight(.medium)).foregroundStyle(.tertiary)
                            }
                        }
                        if save.id != store.saves.prefix(3).last?.id { Divider() }
                    }
                }
            }
        }
    }
}

private struct DashboardFeature: View {
    let symbol: String
    let title: String
    let detail: String
    let color: Color
    var emphasized = false
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            XCSymbol(symbol: symbol, size: 40, color: color)
            VStack(alignment: .leading, spacing: 5) {
                Text(title).font(.headline).foregroundStyle(.primary).fixedSize(horizontal: false, vertical: true)
                Text(detail).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
        }.padding(17).frame(maxWidth: .infinity, minHeight: 136, alignment: .topLeading)
            .background(emphasized ? Palette.mint : Palette.card, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 22, style: .continuous).strokeBorder(emphasized ? Palette.accent.opacity(0.18) : Palette.border, lineWidth: 1))
            .contentShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
    }
}

struct LibraryView: View {
    @EnvironmentObject private var store: AppStore
    @EnvironmentObject private var console: NativeConsoleStore
    @Binding var importer: Bool
    @State private var query = ""
    @State private var favoritesOnly = false
    @State private var community = false
    @State private var legacyWarning = false
    private var filtered: [LocalSave] {
        store.saves.filter { (!favoritesOnly || $0.favorite) && (query.isEmpty || ($0.name + " " + $0.note).localizedCaseInsensitiveContains(query)) }
    }
    private var filteredBackups: [JSONValue] {
        console.backups.filter { query.isEmpty || ($0["title"].text + " " + $0["titleId"].text).localizedCaseInsensitiveContains(query) }
    }
    var body: some View {
        NavigationStack {
            List {
                if let fraction = store.downloadProgress {
                    Section("社区下载") {
                        Label("正在下载并校验文件", systemImage: "arrow.down.circle").font(.subheadline)
                        ProgressView(value: fraction).accessibilityLabel("社区存档下载进度")
                        Button("取消下载", role: .cancel) { store.cancelDownload() }
                    }
                }
                Section {
                    Picker("存档范围", selection: $favoritesOnly) {
                        Text("全部存档").tag(false)
                        Text("我的收藏").tag(true)
                    }.pickerStyle(.segmented).listRowSeparator(.hidden)
                    HStack {
                        Label("\(filtered.count) 份本地存档", systemImage: "folder")
                            .font(.subheadline).foregroundStyle(.secondary)
                        Spacer()
                        Button { community = true } label: { Label("社区", systemImage: "globe.asia.australia") }
                            .font(.subheadline.weight(.semibold)).frame(minHeight: 44)
                    }
                }
                if store.isImporting { Section { ProgressView("正在复制与校验文件…") } }
                if filtered.isEmpty && (favoritesOnly || filteredBackups.isEmpty) {
                    Section {
                        EmptyState(symbol: favoritesOnly ? "star" : "folder", title: !query.isEmpty ? "没有匹配存档" : favoritesOnly ? "还没有收藏存档" : "存档库还是空的", detail: !query.isEmpty ? "换一个关键词，或关闭收藏筛选。" : favoritesOnly ? "在文件列表向右轻扫，收藏常用的存档。" : "导入文件后即可收藏、备注、编辑工作副本并通过系统分享导出。")
                        if query.isEmpty && !favoritesOnly {
                            Button { importer = true } label: { Label("导入第一份存档", systemImage: "plus") }
                                .buttonStyle(PrimaryActionStyle()).disabled(store.isImporting)
                        }
                    }.listRowBackground(Color.clear)
                }
                Section {
                    ForEach(filtered) { save in
                        NavigationLink { SaveDetailView(save: save) } label: { SaveRow(save: save) }
                            .swipeActions(edge: .leading, allowsFullSwipe: false) { Button { var copy = save; copy.favorite.toggle(); Task { await store.update(copy) } } label: { Label(save.favorite ? "取消收藏" : "收藏", systemImage: save.favorite ? "star.slash" : "star") }.tint(.orange) }
                            .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                                Button { Task { await store.export(save) } } label: { Label("分享", systemImage: "square.and.arrow.up") }.tint(Palette.accent)
                            }
                            .contextMenu {
                                Button { Task { await store.export(save) } } label: { Label("导出或分享", systemImage: "square.and.arrow.up") }
                                Button { var copy = save; copy.favorite.toggle(); Task { await store.update(copy) } } label: { Label(save.favorite ? "取消收藏" : "收藏", systemImage: "star") }
                            }
                    }
                } footer: { if !store.saves.isEmpty { Text("\(store.saves.count) 个文件 · " + ByteCountFormatter.string(fromByteCount: store.storageBytes, countStyle: .file)) } }
                if !favoritesOnly, !filteredBackups.isEmpty {
                    Section("主机备份与工作区") {
                        ForEach(filteredBackups, id: \.self) { backup in
                            NavigationLink { ConsoleBackupView(backupID: backup["id"].text) } label: {
                                VStack(alignment: .leading, spacing: 6) {
                                    Label(backup["title"].text.isEmpty ? backup["titleId"].text : backup["title"].text, systemImage: "gamecontroller")
                                    Text(backup["titleId"].text + " · " + backup["images"].text + " 个镜像").font(.caption).foregroundStyle(.secondary)
                                }.padding(.vertical, 5)
                            }
                        }
                    }
                }
            }.nativeForm().searchable(text: $query, prompt: "搜索文件名或备注")
                .navigationTitle("我的存档")
                .toolbar {
                    ToolbarItem(placement: .primaryAction) { Button { importer = true } label: { Label("导入", systemImage: "plus") }.disabled(store.isImporting) }
                    ToolbarItem(placement: .navigationBarLeading) {
                        Menu {
                            Button("刷新") { Task { await store.reloadLibrary() } }
                            Button("复制旧版存档") { legacyWarning = true }
                        } label: { Image(systemName: "ellipsis.circle") }.accessibilityLabel("存档库更多操作")
                    }
                }
                .refreshable { await store.reloadLibrary(); await console.refreshBackups() }
                .task { await console.configure() }
                .sheet(isPresented: $community) { CommunityView() }
                .confirmationDialog("复制旧版客户端的导入文件？", isPresented: $legacyWarning, titleVisibility: .visible) {
                    Button("复制旧版副本") { Task { await store.migrateLegacy() } }
                } message: { Text("仅检查本应用旧版的 mobile-documents 目录。已复制的文件会跳过，原件不移动或删除。旧账号需重新登录。") }
                .onChange(of: store.pendingSaveID) { id in if id != nil { community = true } }
        }
    }
}

struct SaveDetailView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State var save: LocalSave
    @State private var deletion = false
    @State private var editor: EditorLaunch?
    var body: some View {
        Form {
            Section {
                SaveRow(save: save)
                Button { Task { await store.export(save) } } label: { Label("导出或分享", systemImage: "square.and.arrow.up") }
                    .buttonStyle(PrimaryActionStyle())
                ForEach(LocalModule.catalog.filter(\.supported)) { module in
                    Button {
                        Task {
                            do { editor = EditorLaunch(moduleID: module.id, source: try await store.library.export(save)) }
                            catch { store.error = AppNotice(message: error.localizedDescription) }
                        }
                    } label: { Label("用" + module.title + "编辑", systemImage: module.symbol).frame(minHeight: 44) }
                }
            } header: { Text("快速操作") } footer: { Text("模块编辑需要工作区 ZIP；修改保存在独立副本中。") }
            Section {
                Label(save.fileType.isEmpty ? "存档文件" : save.fileType + " 文件", systemImage: "doc.fill").font(.headline).foregroundStyle(Palette.accent)
                TextField("文件名", text: $save.name).textInputAutocapitalization(.never).autocorrectionDisabled()
                Toggle("收藏", isOn: $save.favorite)
                TextField("添加备注", text: $save.note, axis: .vertical).lineLimit(3...8)
                Button("保存名称与备注") { Task { await store.update(save) } }
            }
            Section {
                DisclosureGroup("文件信息与校验值") {
                info("大小", save.byteDescription)
                info("导入时间", save.importedAt.formatted(date: .abbreviated, time: .shortened))
                info("来源", save.source)
                VStack(alignment: .leading, spacing: 6) { Text("SHA-256").foregroundStyle(.secondary); Text(save.digest).font(.system(.caption, design: .monospaced)).textSelection(.enabled) }
                }
            }
            Section { Button("从本机存档库删除", role: .destructive) { deletion = true } }
        }.nativeForm().navigationTitle("存档详情").navigationBarTitleDisplayMode(.inline)
            .confirmationDialog("删除本机这份副本？", isPresented: $deletion, titleVisibility: .visible) {
                Button("删除副本", role: .destructive) { Task { await store.delete(save); dismiss() } }
            } message: { Text("不会删除系统文件中导入前的原文件。") }
            .sheet(item: $editor) { NativeEditorView(moduleID: $0.moduleID, input: $0.source) }
    }
    private func info(_ name: String, _ value: String) -> some View { DetailValue(title: name, value: value) }
}

struct CommunityView: View {
    @EnvironmentObject private var store: AppStore
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var selected: CommunitySave?
    private var filtered: [CommunitySave] {
        store.community.filter { query.isEmpty || ($0.title + " " + $0.titleId).localizedCaseInsensitiveContains(query) }
    }
    var body: some View {
        NavigationStack {
            List {
                if store.isLoadingCommunity { ProgressView("正在读取社区存档…") }
                ForEach(filtered) { save in
                    Button { selected = save } label: {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(save.title).font(.headline).foregroundStyle(.primary)
                            Text(save.titleId + " · " + (save.platform ?? "PS5").uppercased() + " · " + ByteCountFormatter.string(fromByteCount: save.size, countStyle: .file)).font(.caption).foregroundStyle(.secondary)
                            Text(save.description).font(.subheadline).lineLimit(3).foregroundStyle(.secondary)
                            Label("下载并校验 SHA-256", systemImage: "arrow.down.circle").font(.subheadline)
                        }.padding(.vertical, 8)
                    }
                }
                if filtered.isEmpty, !store.isLoadingCommunity {
                    EmptyState(symbol: query.isEmpty ? "globe" : "magnifyingglass", title: query.isEmpty ? "暂无社区存档" : "没有匹配的存档", detail: query.isEmpty ? "可以下拉刷新；本地存档功能不受网络影响。" : "试试游戏名称或标题 ID。")
                        .listRowBackground(Color.clear)
                }
            }.nativeForm().navigationTitle("社区存档").searchable(text: $query, prompt: "搜索游戏或标题")
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("完成") { store.pendingSaveID = nil; dismiss() } } }
                .task { await store.loadCommunity(); if let id = store.pendingSaveID { selected = store.community.first { $0.id == id } } }
                .refreshable { await store.loadCommunity() }
                .confirmationDialog("下载这份社区存档？", isPresented: Binding(get: { selected != nil }, set: { if !$0 { selected = nil } }), titleVisibility: .visible) {
                    Button("下载到本机") { if let save = selected { store.download(save) }; selected = nil; dismiss() }
                } message: { Text((selected?.title ?? "") + "\n下载后会验证长度与 SHA-256，不自动覆盖已有存档。") }
        }
    }
}

struct ModulesView: View {
    @EnvironmentObject private var store: AppStore
    @State private var chosen: LocalModule?
    @State private var editor: EditorLaunch?
    @State private var importer = false
    @State private var chooseLocal = false
    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    PageIntro(title: "为游戏进度，多一点可能。", detail: "选择游戏，打开存档工作副本。每一次修改，都保留原始导入文件。")
                    ForEach(LocalModule.catalog) { module in
                        Card {
                            HStack(alignment: .top, spacing: 15) {
                                XCSymbol(symbol: module.symbol, size: 58)
                                VStack(alignment: .leading, spacing: 7) { Text(module.title).font(.headline); Text(module.detail).font(.subheadline).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
                            }
                            if module.supported {
                                Menu {
                                    Button("从我的存档选择") { chosen = module; chooseLocal = true }
                                    Button("从“文件”选择工作区 ZIP") { chosen = module; importer = true }
                                } label: { Label("打开工作副本", systemImage: "folder.badge.plus") }.buttonStyle(PrimaryActionStyle())
                            } else { StatusBadge(title: module.id == "gta6-story-editor" ? "此模块仅桌面端可用" : "此构建未包含引擎库", symbol: "desktopcomputer", color: .secondary) }
                        }
                    }
                    Card { Label("原文件，始终留一份", systemImage: "doc.on.doc").font(.headline); Text("模块会先建立独立工作副本。修改保存后，通过系统分享导出，再由你确认后续替换。") .font(.subheadline).foregroundStyle(.secondary).lineSpacing(4) }
                }.padding(20).frame(maxWidth: 820).frame(maxWidth: .infinity)
            }.background(Palette.canvas).navigationTitle("游戏模块")
                .fileImporter(isPresented: $importer, allowedContentTypes: [.zip, .folder], allowsMultipleSelection: false) { result in
                    do { if let source = try result.get().first, let chosen { editor = EditorLaunch(moduleID: chosen.id, source: source) } }
                    catch { store.error = AppNotice(message: error.localizedDescription) }
                }
                .sheet(item: $editor) { NativeEditorView(moduleID: $0.moduleID, input: $0.source) }
                .sheet(isPresented: $chooseLocal) {
                    NavigationStack {
                        List {
                            if store.saves.isEmpty { EmptyState(symbol: "folder", title: "尚未导入文件", detail: "先到存档页导入工作区 ZIP，或直接从系统“文件”选择。") }
                            ForEach(store.saves) { save in
                                Button { Task {
                                    guard let chosen else { return }
                                    do { let source = try await store.library.export(save); chooseLocal = false; editor = EditorLaunch(moduleID: chosen.id, source: source) }
                                    catch { store.error = AppNotice(message: error.localizedDescription) }
                                } } label: { SaveRow(save: save).foregroundStyle(.primary) }
                            }
                        }.navigationTitle("选择存档").toolbar { ToolbarItem(placement: .cancellationAction) { Button("取消") { chooseLocal = false } } }
                    }
                }
                .onChange(of: store.selectedModuleID) { id in if let id { chosen = LocalModule.catalog.first { $0.id == id }; store.selectedModuleID = nil } }
        }
    }
}


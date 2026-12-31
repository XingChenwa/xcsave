import SwiftUI
import UniformTypeIdentifiers

struct EditorLaunch: Identifiable {
    let id = UUID()
    let moduleID: String
    let source: URL
    var backupID: String? = nil
}

struct NativeEditorView: View {
    @Environment(\.dismiss) private var dismiss
    @StateObject private var model: NativeEditorStore
    let input: URL
    @State private var closeWarning = false
    @State private var saveWarning = false
    @State private var command: EditorCommandSelection?
    @State private var preset: JSONValue?
    @State private var pageIndex = 0

    init(moduleID: String, input: URL, backupID: String? = nil) {
        self.input = input
        _model = StateObject(wrappedValue: NativeEditorStore(moduleID: moduleID, backupID: backupID))
    }

    var body: some View {
        NavigationStack {
            Group {
                if model.document == .null {
                    VStack(spacing: 18) {
                        if model.busy { ProgressView("正在准备独立工作副本…") }
                        else { EmptyState(symbol: "doc.badge.gearshape", title: "无法打开编辑器", detail: model.error.isEmpty ? "请确认所选文件是这个模块支持的完整工作区。" : model.error) }
                    }.frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    Form {
                        Section {
                            HStack(alignment: .top, spacing: 14) {
                                XCSymbol(symbol: "slider.horizontal.3")
                                VStack(alignment: .leading, spacing: 7) {
                                    Text(model.document["title"].text).font(.title3.bold()).fixedSize(horizontal: false, vertical: true)
                                    StatusBadge(title: model.dirty ? "有未保存修改" : "工作副本已保存", symbol: model.dirty ? "pencil.circle.fill" : "checkmark.circle.fill", color: model.dirty ? .orange : Palette.accent)
                                }
                            }.padding(.vertical, 4)
                            Text(model.dirty ? "检查修改后保存，再导出工作副本。" : "选择下方分类开始编辑，修改后可撤销。")
                                .font(.subheadline).foregroundStyle(.secondary)
                            DisclosureGroup("关于此工作副本") {
                                if !model.document["description"].text.isEmpty { Text(model.document["description"].text).font(.footnote).foregroundStyle(.secondary) }
                                Label("原始导入文件保持不变", systemImage: "doc.on.doc").font(.caption).foregroundStyle(Palette.accent)
                            }.font(.subheadline)
                        }
                        if !model.error.isEmpty { Section { InlineStatus(message: model.error, symbol: "exclamationmark.circle.fill", color: .red) } }
                        if !model.message.isEmpty { Section { InlineStatus(message: model.message, symbol: "checkmark.circle.fill") } }
                        if !model.categories.isEmpty {
                            Section {
                                Picker("编辑分类", selection: Binding(get: { model.categoryID }, set: { value in
                                    pageIndex = 0
                                    Task { await model.selectCategory(value) }
                                })) {
                                    ForEach(model.categories, id: \.self) { category in
                                        Text(category["name"].text).tag(category["id"].text)
                                    }
                                }
                            }
                        }
                        if model.isPaged { pagedContent } else { formContent }
                    }.nativeForm().disabled(model.busy).searchable(text: $model.search, prompt: "搜索当前分类")
                        .onSubmit(of: .search) { model.offset = 0; Task { await model.loadPage() } }
                        .onChange(of: model.search) { value in if value.isEmpty { model.offset = 0; Task { await model.loadPage() } } }
                }
            }
            .navigationTitle("存档编辑器").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { if model.dirty { closeWarning = true } else { Task { await model.close(); dismiss() } } }.disabled(model.busy)
                }
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        Button { saveWarning = true } label: { Label("保存工作副本", systemImage: "checkmark.circle") }.disabled(!model.dirty)
                        Button { Task { await model.history(redo: false) } } label: { Label("撤销", systemImage: "arrow.uturn.backward") }.disabled(!model.canUndo)
                        Button { Task { await model.history(redo: true) } } label: { Label("重做", systemImage: "arrow.uturn.forward") }.disabled(!model.canRedo)
                        Button { Task { await model.loadChanges() } } label: { Label("修改记录", systemImage: "list.bullet.rectangle") }
                        Button { Task { await model.export() } } label: { Label("导出工作副本", systemImage: "square.and.arrow.up") }.disabled(model.dirty)
                        Button { if model.dirty { model.error = "请先保存或撤销修改。" } else { Task { await model.reload() } } } label: { Label("重新读取", systemImage: "arrow.clockwise") }
                    } label: { Image(systemName: "ellipsis.circle") }.disabled(model.busy || model.document == .null).accessibilityLabel("编辑器操作")
                }
                ToolbarItem(placement: .bottomBar) {
                    HStack(spacing: 12) {
                        Button { Task { await model.history(redo: false) } } label: { Image(systemName: "arrow.uturn.backward").frame(minWidth: 44, minHeight: 44) }
                            .disabled(!model.canUndo || model.busy).accessibilityLabel("撤销修改")
                        Button { Task { await model.history(redo: true) } } label: { Image(systemName: "arrow.uturn.forward").frame(minWidth: 44, minHeight: 44) }
                            .disabled(!model.canRedo || model.busy).accessibilityLabel("重做修改")
                        Spacer(minLength: 0)
                        if model.busy { ProgressView().controlSize(.small).accessibilityLabel("正在处理") }
                        Button("保存") { saveWarning = true }.buttonStyle(.borderedProminent).frame(minHeight: 44)
                            .disabled(!model.dirty || model.busy).accessibilityLabel("保存到独立工作副本")
                        Button { Task { await model.export() } } label: { Image(systemName: "square.and.arrow.up").frame(minWidth: 44, minHeight: 44) }
                            .disabled(model.dirty || model.busy || model.document == .null).accessibilityLabel("导出工作副本")
                    }.frame(maxWidth: .infinity)
                }
            }
            // Only the explicit close button releases the engine session.
            // Temporary sheets, pickers and app backgrounding keep drafts.
            .interactiveDismissDisabled(true)
            .task {
                let access = input.startAccessingSecurityScopedResource()
                await model.open(path: input)
                if access { input.stopAccessingSecurityScopedResource() }
            }
            .sheet(item: $model.share) { ShareSheet(url: $0.url) }
            .sheet(item: $command) { NativeCommandSheet(model: model, selection: $0) }
            .sheet(isPresented: Binding(get: { model.changes != nil }, set: { if !$0 { model.changes = nil } })) {
                NavigationStack {
                    ScrollView { Text(model.changes ?? "").font(.system(.footnote, design: .monospaced)).textSelection(.enabled).padding().frame(maxWidth: .infinity, alignment: .leading) }
                        .navigationTitle("修改记录").toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { model.changes = nil } } }
                }
            }
            .confirmationDialog("关闭并放弃未保存修改？", isPresented: $closeWarning, titleVisibility: .visible) {
                Button("放弃并关闭", role: .destructive) { Task { await model.close(); dismiss() } }
                Button("继续编辑", role: .cancel) {}
            } message: { Text("原始导入文件保持不变，当前工作副本的未保存修改将丢失。") }
            .confirmationDialog("保存到工作副本？", isPresented: $saveWarning, titleVisibility: .visible) {
                Button("确认保存") { Task { await model.save() } }
            } message: { Text("保存后可导出分享。不会自动传回主机或覆盖原始文件。") }
            .confirmationDialog(preset?["label"].text ?? "应用预设", isPresented: Binding(get: { preset != nil }, set: { if !$0 { preset = nil } }), titleVisibility: .visible) {
                Button("应用到工作副本") { if let action = preset { model.applyPreset(action) }; preset = nil }
            } message: { Text(preset?["confirm"].text ?? "预设将更改本分类中的字段，保存前可撤销。") }
        }.tint(Palette.accent)
    }

    @ViewBuilder private var formContent: some View {
        let fields = model.fields
        let index = min(pageIndex, max(0, (fields.count - 1) / 40))
        Section {
            if fields.isEmpty { EmptyState(symbol: "magnifyingglass", title: "没有匹配字段", detail: model.search.isEmpty ? "当前分类没有可编辑字段。" : "试试字段名称，或清空搜索内容。") }
            ForEach(Array(fields.dropFirst(index * 40).prefix(40))) { field in
                NativeField(field: field, values: model.values, value: Binding(get: { model.values[field.id] ?? .null }, set: { model.edit(field.id, $0) }))
            }
        } header: { Text(model.activeCategory["name"].text.isEmpty ? "字段" : model.activeCategory["name"].text) }
        if fields.count > 40 {
            Section {
                EditorPagination(status: "第 \(index + 1) / \((fields.count + 39) / 40) 页", previousEnabled: index > 0, nextEnabled: (index + 1) * 40 < fields.count,
                                 previous: { pageIndex = max(0, index - 1) }, next: { pageIndex = index + 1 })
            }
        }
        if !model.activeCategory["actions"].array.isEmpty {
            Section("预设") {
                ForEach(model.activeCategory["actions"].array, id: \.self) { action in
                    Button(action["label"].text) { preset = action }
                }
            }
        }
    }

    @ViewBuilder private var pagedContent: some View {
        if !model.page["note"].text.isEmpty { Section { Text(model.page["note"].text).font(.footnote).foregroundStyle(.secondary) } }
        if !model.page["filters"].array.isEmpty {
            Section {
                Picker("筛选", selection: $model.filter) {
                    Text("全部").tag("")
                    ForEach(model.page["filters"].array, id: \.self) { option in Text(option["label"].text).tag(option["value"].text) }
                }.onChange(of: model.filter) { _ in model.offset = 0; Task { await model.loadPage() } }
            }
        }
        if !model.page["actions"].array.isEmpty {
            Section("分类操作") { commandButtons(model.page["actions"].array, row: "") }
        }
        ForEach(model.page["rows"].array, id: \.self) { row in
            Section {
                if !row["description"].text.isEmpty { Text(row["description"].text).font(.footnote).foregroundStyle(.secondary) }
                ForEach(row["properties"].array, id: \.self) { property in
                    DetailValue(title: property["label"].text, value: property["value"].text).font(.subheadline)
                }
                commandButtons(row["actions"].array, row: row["id"].text)
            } header: { Text(row["title"].text) }
        }
        if model.page["rows"].array.isEmpty { Section { if model.busy { ProgressView("正在读取…") } else { EmptyState(symbol: "line.3.horizontal.decrease.circle", title: "没有匹配内容", detail: "调整当前分类、筛选条件或搜索关键词。") } } }
        let total = Int(model.page["total"].number ?? 0)
        Section {
            EditorPagination(status: "\(min(total, model.offset + 1))–\(min(total, model.offset + 30)) / \(total)", previousEnabled: model.offset > 0, nextEnabled: model.offset + 30 < total,
                             previous: { model.offset = max(0, model.offset - 30); Task { await model.loadPage() } },
                             next: { model.offset += 30; Task { await model.loadPage() } }).disabled(model.busy)
        }
    }

    @ViewBuilder private func commandButtons(_ actions: [JSONValue], row: String) -> some View {
        ForEach(actions, id: \.self) { action in
            Button { command = EditorCommandSelection(rowID: row, command: action) } label: {
                HStack { Text(action["label"].text); Spacer(); Image(systemName: action["target"] == .null ? "slider.horizontal.3" : "chevron.right").font(.caption) }
            }.frame(minHeight: 44).disabled(!action["disabled"].text.isEmpty || model.busy)
            if !action["disabled"].text.isEmpty { Text(action["disabled"].text).font(.caption).foregroundStyle(.secondary) }
        }
    }
}

struct NativeField: View {
    let field: EditorField
    let values: [String: JSONValue]
    @Binding var value: JSONValue

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if field.type == "boolean" {
                Toggle(field.title, isOn: Binding(get: { value.bool }, set: { value = .boolean($0) }))
            } else if field.control == "multiselect" {
                NavigationLink(field.title) { multiSelect }
            } else if field.type == "select", !field.options.isEmpty {
                Picker(field.title, selection: Binding(get: { value.text }, set: { value = .string($0) })) {
                    if !field.options.contains(where: { $0["value"].text == value.text }) { Text(value.text.isEmpty ? "请选择" : value.text).tag(value.text) }
                    ForEach(field.options, id: \.self) { option in Text(option["label"].text).tag(option["value"].text) }
                }
            } else if field.readOnly {
                DetailValue(title: field.title, value: value.text)
            } else {
                Text(field.title).font(.subheadline.weight(.medium))
                if field.control == "textarea" {
                    TextEditor(text: textBinding).frame(minHeight: 110).font(.body).scrollContentBackground(.hidden)
                        .padding(6).background(Palette.canvas, in: RoundedRectangle(cornerRadius: 12)).accessibilityLabel(field.title)
                } else {
                    TextField(field.data["unit"].text, text: textBinding)
                        .keyboardType(field.type == "integer" ? .numbersAndPunctuation : field.type == "number" ? .decimalPad : .default)
                        .textInputAutocapitalization(.never).autocorrectionDisabled().textFieldStyle(.roundedBorder).accessibilityLabel(field.title)
                }
                if field.control == "slider", let minimum = field.data["min"].number, let maximum = field.data["max"].number, minimum < maximum,
                   field.type != "integer" || (minimum >= -9e15 && maximum <= 9e15) {
                    Slider(value: Binding(get: { min(maximum, max(minimum, value.number ?? minimum)) }, set: {
                        if field.type == "integer", let exact = Int64(exactly: $0) { value = .integer(exact) }
                        else { value = .number($0) }
                    }),
                           in: minimum...maximum, step: field.data["step"].number ?? (field.type == "integer" ? 1 : 0.01))
                }
            }
            if !field.data["help"].text.isEmpty { Text(field.data["help"].text).font(.caption).foregroundStyle(.secondary) }
        }.padding(.vertical, 4).disabled(!field.enabled(values))
    }

    private var textBinding: Binding<String> {
        Binding(get: { value.text }, set: { text in
            if field.type == "integer", let number = Int64(text) { value = .integer(number) }
            else if field.type == "integer", let number = UInt64(text) { value = .unsigned(number) }
            else if field.type == "number", let number = Double(text), number.isFinite { value = .number(number) }
            else { value = .string(text) }
        })
    }

    private var multiSelect: some View {
        let selected = Set((try? JSONDecoder().decode([String].self, from: Data(value.text.utf8))) ?? [])
        return List {
            ForEach(field.options, id: \.self) { option in
                Button {
                    var updated = selected
                    let key = option["value"].text
                    if updated.contains(key) { updated.remove(key) } else { updated.insert(key) }
                    if let bytes = try? JSONEncoder().encode(updated.sorted()), let text = String(data: bytes, encoding: .utf8) { value = .string(text) }
                } label: {
                    HStack { Text(option["label"].text).foregroundStyle(.primary); Spacer(); if selected.contains(option["value"].text) { Image(systemName: "checkmark").foregroundStyle(Palette.accent) } }
                }
            }
        }.nativeForm().navigationTitle(field.title)
    }
}

struct NativeCommandSheet: View {
    @ObservedObject var model: NativeEditorStore
    let selection: EditorCommandSelection
    @Environment(\.dismiss) private var dismiss
    @State private var values: [String: JSONValue]
    @State private var error = ""
    @State private var confirm = false
    @State private var fileField: EditorField?
    @State private var importing = false
    @State private var temporaryFiles: [URL] = []
    @State private var outputShare: ShareItem?
    @State private var completed = false
    @State private var copying = false

    init(model: NativeEditorStore, selection: EditorCommandSelection) {
        self.model = model; self.selection = selection
        var initial = selection.command["values"].object
        for field in selection.command["fields"].array.map(EditorField.init) {
            if field.picker == "save-file" {
                let suggested = initial[field.id]?.text ?? ""
                let name = (try? SaveLibrary.validName(suggested.isEmpty ? "module-export.json" : URL(fileURLWithPath: suggested).lastPathComponent)) ?? "module-export.json"
                let directory = FileManager.default.temporaryDirectory.appendingPathComponent("engine-save-" + selection.id.uuidString, isDirectory: true)
                try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                initial[field.id] = .string(directory.appendingPathComponent(name).path)
            } else if ["file", "open-file", "directory", "folder"].contains(field.picker) { initial[field.id] = .string("") }
            else if initial[field.id] == nil {
                switch field.type {
                case "boolean": initial[field.id] = .boolean(false)
                case "integer": initial[field.id] = .integer(0)
                case "number": initial[field.id] = .number(field.data["min"].number ?? 0)
                default: initial[field.id] = .string("")
                }
            }
        }
        _values = State(initialValue: initial)
    }

    var body: some View {
        NavigationStack {
            Form {
                if !selection.command["confirm"].text.isEmpty { Section { Text(selection.command["confirm"].text).font(.footnote) } }
                if !error.isEmpty { Section { InlineStatus(message: error, symbol: "exclamationmark.circle.fill", color: .red) } }
                if copying { Section { ProgressView("正在准备所选文件的本机副本…") } }
                ForEach(selection.command["fields"].array.map(EditorField.init)) { field in
                    if field.shown(values) {
                        Section {
                            if field.picker == "catalog" {
                                NavigationLink {
                                    EngineOptionPicker(model: model, selection: selection, field: field, value: binding(field))
                                } label: {
                                    VStack(alignment: .leading, spacing: 6) { Text(field.title); Text(values[field.id]?.text ?? "请选择").font(.caption).foregroundStyle(.secondary) }
                                }
                            } else if ["file", "open-file", "directory", "folder"].contains(field.picker) {
                                Button(field.title) { fileField = field; importing = true }
                                if let value = values[field.id]?.text, !value.isEmpty { Text(URL(fileURLWithPath: value).lastPathComponent).font(.caption).foregroundStyle(.secondary) }
                            } else if field.picker == "save-file" {
                                Text(field.title).font(.subheadline)
                                TextField("导出文件名", text: Binding(get: { URL(fileURLWithPath: values[field.id]?.text ?? "").lastPathComponent }, set: { name in
                                    guard let valid = try? SaveLibrary.validName(name) else { return }
                                    let directory = FileManager.default.temporaryDirectory.appendingPathComponent("engine-save-" + selection.id.uuidString, isDirectory: true)
                                    try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                                    values[field.id] = .string(directory.appendingPathComponent(valid).path)
                                })).textInputAutocapitalization(.never).autocorrectionDisabled()
                            } else { NativeField(field: field, values: values, value: binding(field)) }
                        }
                    }
                }
                Section {
                    Button(completed ? "完成" : selection.command["target"] == .null ? "应用到工作副本" : "打开分类") {
                        if completed { cleanInputs(); dismiss() }
                        else if selection.command["mutates"].bool || !selection.command["confirm"].text.isEmpty { confirm = true }
                        else { submit() }
                    }.frame(maxWidth: .infinity).disabled(model.busy || copying)
                }
            }.nativeForm().navigationTitle(selection.command["label"].text).navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(completed ? "完成" : "取消") { cleanInputs(); dismiss() }.disabled(model.busy || copying) } }
                .interactiveDismissDisabled(true)
                .confirmationDialog("确认应用此操作？", isPresented: $confirm, titleVisibility: .visible) { Button("确认应用") { submit() } }
                .fileImporter(isPresented: $importing, allowedContentTypes: ["directory", "folder"].contains(fileField?.picker ?? "") ? [.folder] : [.data], allowsMultipleSelection: false) { result in
                    Task {
                        copying = true
                        defer { copying = false }
                        do {
                            guard let source = try result.get().first, let field = fileField else { return }
                            let access = source.startAccessingSecurityScopedResource()
                            defer { if access { source.stopAccessingSecurityScopedResource() } }
                            let destination = try await PickerFiles.shared.copy(source)
                            temporaryFiles.append(destination.deletingLastPathComponent())
                            values[field.id] = .string(destination.path)
                        } catch { self.error = error.localizedDescription }
                    }
                }
                .sheet(item: $outputShare) { ShareSheet(url: $0.url) }
        }
    }
    private func binding(_ field: EditorField) -> Binding<JSONValue> { Binding(get: { values[field.id] ?? .null }, set: { values[field.id] = $0 }) }
    private func submit() {
        Task {
            do {
                try await model.invoke(selection, values: values)
                for field in selection.command["fields"].array.map(EditorField.init) where field.picker == "save-file" {
                    if let path = values[field.id]?.text, FileManager.default.fileExists(atPath: path) { outputShare = ShareItem(url: URL(fileURLWithPath: path)); completed = true }
                }
                if !completed { cleanInputs(); dismiss() }
            } catch { self.error = error.localizedDescription }
        }
    }
    private func cleanInputs() { for file in temporaryFiles { try? FileManager.default.removeItem(at: file) }; temporaryFiles = [] }
}

struct EngineOptionPicker: View {
    @ObservedObject var model: NativeEditorStore
    let selection: EditorCommandSelection
    let field: EditorField
    @Binding var value: JSONValue
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var result: JSONValue = .null
    @State private var offset = 0
    @State private var error = ""
    @State private var loading = false

    var body: some View {
        List {
            if loading { ProgressView("正在读取目录…") }
            if !error.isEmpty { InlineStatus(message: error, symbol: "exclamationmark.circle.fill", color: .red) }
            ForEach(result["options"].array, id: \.self) { option in
                Button {
                    value = option["value"]; dismiss()
                } label: { HStack { Text(option["label"].text).foregroundStyle(.primary); Spacer(); if option["value"] == value { Image(systemName: "checkmark").foregroundStyle(Palette.accent) } } }
            }
            if result["options"].array.isEmpty, !loading { EmptyState(symbol: "magnifyingglass", title: "没有匹配选项", detail: "换一个关键词，或清空搜索查看全部选项。") }
            EditorPagination(status: "共 \(Int(result["total"].number ?? 0)) 项", previousEnabled: offset > 0, nextEnabled: Double(offset + 100) < (result["total"].number ?? 0),
                             previous: { offset = max(0, offset - 100) }, next: { offset += 100 }).disabled(loading)
        }.nativeForm().navigationTitle(field.title).searchable(text: $query, prompt: "搜索选项")
            .onChange(of: query) { _ in offset = 0 }
            .task(id: query + ":" + String(offset)) {
                loading = true; error = ""
                do {
                    try await Task.sleep(nanoseconds: 200_000_000)
                    let next = try await model.options(selection, field: field.id, search: query, offset: offset)
                    try Task.checkCancellation()
                    result = next
                } catch is CancellationError {} catch { self.error = error.localizedDescription }
                loading = false
            }
    }
}

private struct EditorPagination: View {
    let status: String
    let previousEnabled: Bool
    let nextEnabled: Bool
    let previous: () -> Void
    let next: () -> Void
    var body: some View {
        HStack(spacing: 12) {
            Button(action: previous) { Image(systemName: "chevron.left").frame(minWidth: 44, minHeight: 44) }
                .disabled(!previousEnabled).accessibilityLabel("上一页")
            Spacer(minLength: 0)
            Text(status).font(.caption).monospacedDigit().multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button(action: next) { Image(systemName: "chevron.right").frame(minWidth: 44, minHeight: 44) }
                .disabled(!nextEnabled).accessibilityLabel("下一页")
        }.buttonStyle(.borderless)
    }
}

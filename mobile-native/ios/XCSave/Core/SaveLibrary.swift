import Foundation
import CryptoKit

actor SaveLibrary {
    private let root: URL
    private let files: FileManager

    init(root: URL? = nil, files: FileManager = .default) {
        self.files = files
        self.root = root ?? files.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("NativeSaveLibrary", isDirectory: true)
    }

    private func prepare() throws {
        try files.createDirectory(at: root, withIntermediateDirectories: true,
                                  attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        guard try root.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink != true else { throw NativeError.message("存档目录无效。") }
    }

    func list() throws -> [LocalSave] {
        try prepare()
        let folders = try files.contentsOfDirectory(at: root, includingPropertiesForKeys: [.isDirectoryKey, .isSymbolicLinkKey], options: [.skipsHiddenFiles])
        var records: [LocalSave] = []
        for folder in folders where UUID(uuidString: folder.lastPathComponent) != nil {
            let values = try folder.resourceValues(forKeys: [.isSymbolicLinkKey, .isDirectoryKey])
            guard values.isDirectory == true, values.isSymbolicLink != true else { continue }
            let metadata = folder.appendingPathComponent("metadata.json")
            let metadataSize = (try? metadata.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
            guard metadataSize > 0, metadataSize < 16384 else { continue }
            do {
                let record = try JSONDecoder().decode(LocalSave.self, from: Data(contentsOf: metadata))
                guard folder.lastPathComponent == record.id.uuidString,
                      try safeFile(for: record.id).resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else { continue }
                records.append(record)
            } catch { continue }
        }
        return records.sorted { $0.importedAt > $1.importedAt }
    }

    func add(source: URL, name: String? = nil, expectedDigest: String? = nil, origin: String = "系统文件", importedAt: Date? = nil) throws -> LocalSave {
        try prepare()
        let displayName = try Self.validName(name ?? source.lastPathComponent)
        let values = try source.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard values.isRegularFile == true, values.isSymbolicLink != true,
              let length = values.fileSize, length >= 0, Int64(length) <= AppConfig.documentLimit else {
            throw NativeError.message("请选择不超过 512 MB 的普通存档文件。")
        }
        let id = UUID()
        let folder = root.appendingPathComponent(id.uuidString, isDirectory: true)
        try files.createDirectory(at: folder, withIntermediateDirectories: false)
        var committed = false
        defer { if !committed { try? files.removeItem(at: folder) } }
        let destination = folder.appendingPathComponent("data")
        try files.copyItem(at: source, to: destination)
        let afterCopy = try destination.resourceValues(forKeys: [.fileSizeKey])
        guard let copied = afterCopy.fileSize, copied == length, Int64(copied) <= AppConfig.documentLimit else { throw NativeError.message("导入时文件发生变化，请重试。") }
        let digest = try Self.digest(destination)
        if let expectedDigest, !expectedDigest.isEmpty, digest != expectedDigest.lowercased() {
            throw NativeError.message("下载文件的 SHA-256 与服务器记录不一致，未导入。")
        }
        let record = LocalSave(id: id, name: displayName, bytes: Int64(copied), importedAt: importedAt ?? Date(),
                               digest: digest, source: origin, note: "", favorite: false)
        try write(record)
        committed = true
        return record
    }

    func update(_ record: LocalSave) throws {
        _ = try safeFile(for: record.id)
        _ = try Self.validName(record.name)
        guard record.note.count <= 1000 else { throw NativeError.message("备注最多 1000 个字。") }
        try write(record)
    }

    private func write(_ record: LocalSave) throws {
        let folder = root.appendingPathComponent(record.id.uuidString, isDirectory: true)
        try JSONEncoder().encode(record).write(to: folder.appendingPathComponent("metadata.json"), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    private func safeFile(for id: UUID) throws -> URL {
        let folder = root.appendingPathComponent(id.uuidString, isDirectory: true)
        let file = folder.appendingPathComponent("data")
        let approvedRoot = root.resolvingSymlinksInPath().standardizedFileURL.path
        for path in [root, folder, file] {
            let resolved = path.resolvingSymlinksInPath().standardizedFileURL.path
            guard resolved == approvedRoot || resolved.hasPrefix(approvedRoot + "/") else {
                throw NativeError.message("文件路径超出存档库。")
            }
            let info = try path.resourceValues(forKeys: [.isSymbolicLinkKey])
            guard info.isSymbolicLink != true else { throw NativeError.message("不支持符号链接存档。") }
        }
        return file
    }

    func export(_ record: LocalSave) throws -> URL {
        let source = try safeFile(for: record.id)
        let folder = files.temporaryDirectory.appendingPathComponent("xcsave-export-" + UUID().uuidString, isDirectory: true)
        try files.createDirectory(at: folder, withIntermediateDirectories: false)
        let target = folder.appendingPathComponent(try Self.validName(record.name))
        try files.copyItem(at: source, to: target)
        return target
    }

    func delete(_ id: UUID) throws {
        _ = try safeFile(for: id)
        try files.removeItem(at: root.appendingPathComponent(id.uuidString))
    }

    func fileURL(for id: UUID) throws -> URL { try safeFile(for: id) }

    func migrateLegacy() throws -> (imported: Int, skipped: Int, warnings: [String]) {
        struct Legacy: Decodable { let id: String; let name: String; let size: Int64; let createdAt: Int64 }
        let support = files.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        let oldRoot = support.appendingPathComponent("profile/mobile-documents", isDirectory: true)
        guard files.fileExists(atPath: oldRoot.path) else { return (0, 0, []) }
        for directory in [support, oldRoot.deletingLastPathComponent(), oldRoot] {
            guard try directory.resourceValues(forKeys: [.isSymbolicLinkKey, .isDirectoryKey]).isSymbolicLink != true else {
                throw NativeError.message("旧版存档目录包含不支持的链接，已停止复制。")
            }
        }
        var migrated = Set(try list().map(\.source))
        var imported = 0, skipped = 0
        var warnings: [String] = []
        for directory in try files.contentsOfDirectory(at: oldRoot, includingPropertiesForKeys: [.isDirectoryKey]) {
            let id = directory.lastPathComponent
            guard id.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { continue }
            let origin = "旧版导入 · " + id
            if migrated.contains(origin) { skipped += 1; continue }
            do {
                let metadata = directory.appendingPathComponent("metadata.json")
                for item in [directory, metadata] {
                    guard try item.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink != true else { throw NativeError.message("不支持链接文件") }
                }
                guard let size = try metadata.resourceValues(forKeys: [.fileSizeKey]).fileSize, size > 0, size <= 8192 else { throw NativeError.message("旧版元数据无效") }
                let record = try JSONDecoder().decode(Legacy.self, from: Data(contentsOf: metadata))
                guard record.id == id else { throw NativeError.message("旧版存档编号不一致") }
                _ = try add(source: directory.appendingPathComponent("data"), name: record.name, origin: origin,
                            importedAt: Date(timeIntervalSince1970: Double(record.createdAt)))
                migrated.insert(origin); imported += 1
            } catch { warnings.append(id + "：" + error.localizedDescription) }
        }
        return (imported, skipped, warnings)
    }

    static func validName(_ name: String) throws -> String {
        let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty, value.utf8.count <= 240, value != ".", value != "..",
              value.rangeOfCharacter(from: CharacterSet(charactersIn: "/\\\0\r\n")) == nil else {
            throw NativeError.message("文件名无效。")
        }
        return value
    }

    static func digest(_ url: URL) throws -> String {
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        var hash = SHA256()
        while let block = try file.read(upToCount: 256 * 1024), !block.isEmpty { hash.update(data: block) }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }
}

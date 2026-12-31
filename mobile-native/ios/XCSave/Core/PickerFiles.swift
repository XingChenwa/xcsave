import Foundation

actor PickerFiles {
    static let shared = PickerFiles()

    func copy(_ source: URL) throws -> URL {
        let manager = FileManager.default
        let rootInfo = try source.resourceValues(forKeys: [.isDirectoryKey, .isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard rootInfo.isSymbolicLink != true, rootInfo.isDirectory == true || rootInfo.isRegularFile == true else { throw NativeError.message("请选择普通文件或文件夹。") }
        var bytes: Int64 = 0
        var count = 0
        func check(_ url: URL) throws {
            let info = try url.resourceValues(forKeys: [.isSymbolicLinkKey, .isRegularFileKey, .fileSizeKey])
            guard info.isSymbolicLink != true else { throw NativeError.message("所选内容包含不支持的链接。") }
            if info.isRegularFile == true { bytes += Int64(info.fileSize ?? 0) }
            count += 1
            guard bytes <= AppConfig.documentLimit, count <= 20_000 else { throw NativeError.message("所选内容超过 512 MB 或文件数量过多。") }
        }
        if rootInfo.isDirectory == true {
            guard let contents = manager.enumerator(at: source, includingPropertiesForKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey], errorHandler: { _, _ in false }) else { throw NativeError.message("无法读取所选文件夹。") }
            for case let item as URL in contents { try check(item) }
        } else { try check(source) }
        let folder = manager.temporaryDirectory.appendingPathComponent("engine-input-" + UUID().uuidString, isDirectory: true)
        try manager.createDirectory(at: folder, withIntermediateDirectories: false)
        let destination = folder.appendingPathComponent(try SaveLibrary.validName(source.lastPathComponent))
        do { try manager.copyItem(at: source, to: destination); return destination }
        catch { try? manager.removeItem(at: folder); throw error }
    }
}

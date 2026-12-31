import Foundation
import Combine

struct NexusGrant: Codable {
    let token: String
    let username: String
    let expiresAt: Date
    let renewAt: Date
    let remember: Bool
}
struct NexusStart: Decodable {
    let user_code: String
    let device_code: String
    let expires_in: Int
    let interval: Int
}
struct NexusToken: Decodable {
    let state: String?
    let token: String?
    let username: String?
    let expires_in: Int?
    let interval: Int?
}
struct NexusUpload: Decodable { let upload_id: String; let chunk_size: Int }
struct NexusJob: Decodable { let job_id: String }
struct NexusTicket: Decodable { let ticket: String; let proof: String }
struct NexusBusinessFailure: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

struct MultipartPayload {
    let file: URL
    let type: String
    let bytes: Int64
    let digest: String

    static func prepare(_ inputs: [(LocalSave, URL)], fields: [String: String] = ["operation": "decrypt", "include_sce_sys": "true", "platform": "ps5"], maximumInputBytes: Int64 = AppConfig.documentLimit) throws -> MultipartPayload {
        let boundary = "xcsave-" + UUID().uuidString
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("nexus-upload-" + UUID().uuidString)
        guard FileManager.default.createFile(atPath: file.path, contents: nil,
                                             attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication]) else { throw NativeError.message("无法创建上传临时文件。") }
        let output = try FileHandle(forWritingTo: file)
        var complete = false
        defer { try? output.close(); if !complete { try? FileManager.default.removeItem(at: file) } }
        func append(_ text: String) throws { try output.write(contentsOf: Data(text.utf8)) }
        for name in fields.keys.sorted() {
            guard name.range(of: "^[a-z_]{1,40}$", options: .regularExpression) != nil, let value = fields[name], value.count <= 4096 else { throw NativeError.message("服务任务字段无效。") }
            try append("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"\r\n\r\n\(value)\r\n")
        }
        var total: Int64 = 0
        for (record, source) in inputs {
            let filename = try SaveLibrary.validName(record.name).replacingOccurrences(of: "\"", with: "_")
            total += record.bytes
            guard total <= maximumInputBytes else { throw NativeError.message("输入文件合计超过当前任务大小限制。") }
            try append("--\(boundary)\r\nContent-Disposition: form-data; name=\"files\"; filename=\"\(filename)\"\r\nContent-Type: application/octet-stream\r\n\r\n")
            let input = try FileHandle(forReadingFrom: source)
            defer { try? input.close() }
            var copied: Int64 = 0
            while let bytes = try input.read(upToCount: 256 * 1024), !bytes.isEmpty {
                copied += Int64(bytes.count)
                guard copied <= record.bytes else { throw NativeError.message("准备上传时文件发生变化。") }
                try output.write(contentsOf: bytes)
            }
            guard copied == record.bytes else { throw NativeError.message("待上传文件长度发生变化。") }
            try append("\r\n")
        }
        try append("--\(boundary)--\r\n")
        try output.synchronize()
        let bytes = (try FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.int64Value ?? 0
        guard bytes > 0, bytes <= 1024 * 1024 * 1024 else { throw NativeError.message("上传请求超过服务限制。") }
        let digest = try SaveLibrary.digest(file)
        complete = true
        return MultipartPayload(file: file, type: "multipart/form-data; boundary=" + boundary, bytes: bytes, digest: digest)
    }
}

@MainActor
final class SaveNexusStore: ObservableObject {
    static let origin = URL(string: "https://notgot.xyz")!
    static let edgeOrigin = URL(string: "https://savecdnapi.q2.hk")!
    @Published private(set) var grant: NexusGrant?
    @Published private(set) var userCode = ""
    @Published private(set) var waiting = false
    @Published private(set) var processing = false
    @Published private(set) var phase = ""
    @Published private(set) var fraction: Double = 0
    @Published private(set) var jobID = ""
    @Published private(set) var result: URL?
    @Published var error = ""
    @Published var remember = true
    @Published var useCDN = true
    @Published private(set) var consoleBusy = false
    private let client = HTTPClient(base: SaveNexusStore.origin)
    private let edge = HTTPClient(base: SaveNexusStore.edgeOrigin)
    private let vault = KeychainStore()
    private var authorization: Task<Void, Never>?
    private var processingTask: Task<Void, Never>?
    private var consoleRequests: [String: Int] = [:]
    private var consoleRoot: URL?
    private var renewal: Task<NexusToken, Error>?

    init() {
        do {
            if let saved = try vault.read(NexusGrant.self, key: "savenexus.cn"), saved.expiresAt > Date() {
                grant = saved
                remember = saved.remember
            }
        } catch { self.error = "无法恢复 SaveNexus(CN) 授权，请重新连接。" }
    }

    func startAuthorization() async throws -> URL {
        guard !waiting, !processing, !consoleBusy else { throw NativeError.message("请先完成或取消当前操作。") }
        error = ""
        let start: NexusStart = try await client.request("/device/start", method: "POST", body: ["app": "xcsaveps5", "device": "xcsave \(AppConfig.version) · iOS PS5 存档服务", "remember": remember])
        guard start.user_code.range(of: "^[A-Z0-9]{5}-[A-Z0-9]{5}$", options: .regularExpression) != nil,
              (8...4096).contains(start.device_code.count), start.expires_in > 0 else { throw NativeError.message("授权服务返回了无效参数。") }
        userCode = start.user_code
        waiting = true
        let deadline = Date().addingTimeInterval(Double(min(600, start.expires_in)))
        let remembered = remember
        authorization = Task {
            var interval = min(600, max(3, start.interval))
            defer { waiting = false; userCode = ""; authorization = nil }
            do {
                while Date() < deadline {
                    try await Task.sleep(nanoseconds: UInt64(interval) * 1_000_000_000)
                    let token: NexusToken = try await client.request("/device/token", method: "POST", body: ["device_code": start.device_code])
                    try Task.checkCancellation()
                    if token.state == "pending" || token.state == "slow_down" {
                        interval = min(600, max(interval + (token.state == "slow_down" ? 3 : 0), token.interval ?? 0)); continue
                    }
                    guard token.state == "approved", let secret = token.token, (8...4096).contains(secret.count), secret.utf8.allSatisfy({ $0 >= 33 && $0 <= 126 }) else {
                        throw NativeError.message("授权被拒绝或已过期。")
                    }
                    try install(secret, username: token.username?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "", ttl: token.expires_in ?? 3600, remember: remembered)
                    if grant?.username.isEmpty == true {
                        do { try await refreshIdentity() }
                        catch { self.error = "授权已保存，但账号信息暂时无法验证。请重新验证服务账号后操作主机。" }
                    }
                    return
                }
                throw NativeError.message("授权码已过期，请重新连接。")
            } catch is CancellationError {} catch { self.error = error.localizedDescription }
        }
        return URL(string: "https://notgot.xyz/device#user_code=" + start.user_code)!
    }

    func cancelAuthorization() { authorization?.cancel() }

    func disconnect() async {
        guard !processing, !consoleBusy else { error = "请先停止当前任务。"; return }
        authorization?.cancel()
        if let token = grant?.token {
            let _: JSONValue? = try? await client.request("/logout", method: "POST", body: [:], token: token)
        }
        do { try vault.remove(key: "savenexus.cn"); grant = nil; error = "" }
        catch { self.error = error.localizedDescription }
    }

    private func install(_ token: String, username: String, ttl: Int, remember: Bool) throws {
        let lifetime = max(1, min(7 * 86400, ttl))
        let new = NexusGrant(token: token, username: username, expiresAt: Date().addingTimeInterval(Double(lifetime)),
                             renewAt: Date().addingTimeInterval(Double(remember && lifetime > 3600 ? lifetime : min(2400, max(1, lifetime * 2 / 3)))), remember: remember)
        if remember { try vault.write(new, key: "savenexus.cn") } else { try vault.remove(key: "savenexus.cn") }
        grant = new
    }

    private func authorizedHeaders() async throws -> [String: String] {
        guard var saved = grant, saved.expiresAt > Date() else {
            try? vault.remove(key: "savenexus.cn"); grant = nil
            throw NativeError.message("SaveNexus(CN) 授权已到期，请重新连接。")
        }
        if saved.renewAt <= Date() {
            let task: Task<NexusToken, Error>
            if let renewal { task = renewal }
            else {
                let client = client
                task = Task { try await client.request("/renew", method: "POST", body: [:], token: saved.token) }
                renewal = task
            }
            let renewed: NexusToken
            do { renewed = try await task.value; renewal = nil }
            catch {
                renewal = nil
                if case NativeError.unauthorized = error, grant?.token == saved.token { try? vault.remove(key: "savenexus.cn"); grant = nil }
                throw error
            }
            guard let token = renewed.token, !token.isEmpty else { throw NativeError.message("SaveNexus(CN) 授权续期失败。") }
            guard grant?.token == saved.token || grant?.token == token else { throw NativeError.message("授权已变化，请重试。") }
            if grant?.token != token { try install(token, username: saved.username, ttl: renewed.expires_in ?? 3600, remember: saved.remember) }
            saved = grant!
        }
        return ["X-Worker-Key": saved.token, "Cache-Control": "no-cache, no-store", "Pragma": "no-cache"]
    }

    func submit(files: [LocalSave], library: SaveLibrary) {
        guard !processing, !consoleBusy, !files.isEmpty, files.count <= 64 else { error = "请选择 1–64 个文件，或先完成当前任务。"; return }
        guard grant != nil else { error = "请先连接你的 SaveNexus(CN) 账号。"; return }
        processing = true; phase = "正在准备上传副本"; error = ""; fraction = 0; jobID = ""; result = nil
        processingTask = Task {
            defer { processing = false; processingTask = nil }
            do {
                var inputs: [(LocalSave, URL)] = []
                for record in files { inputs.append((record, try await library.fileURL(for: record.id))) }
                let payload = try await Task.detached(priority: .userInitiated) { try MultipartPayload.prepare(inputs) }.value
                defer { try? FileManager.default.removeItem(at: payload.file) }
                try Task.checkCancellation()
                let uploaded = try await upload(payload)
                jobID = uploaded
                try await waitForJob(uploaded)
                result = try await downloadResult(uploaded)
                fraction = 1; phase = "结果已准备好，可导出到文件或分享"
            } catch is CancellationError { phase = "已停止本机任务等待；已提交的服务端任务可能继续运行。" }
            catch {
                if Task.isCancelled { phase = "已停止本机任务等待。" }
                else { self.error = error.localizedDescription; phase = "处理未完成" }
            }
        }
    }

    func monitor(job: String) {
        guard !processing, !consoleBusy, job.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { error = "任务编号应为 32 位十六进制字符，且当前没有其他处理任务。"; return }
        processing = true; error = ""; result = nil; jobID = job
        processingTask = Task {
            defer { processing = false; processingTask = nil }
            do { try await waitForJob(job); result = try await downloadResult(job); fraction = 1; phase = "结果已准备好，可导出到文件或分享" }
            catch { if !Task.isCancelled { self.error = error.localizedDescription }; phase = "已停止等待" }
        }
    }

    func cancelTask() { processingTask?.cancel() }

    private func upload(_ payload: MultipartPayload, sid: String? = nil) async throws -> String {
        phase = "准备分片上传"
        let created: NexusUpload = try await client.request("/slot/api/v1/jobs/uploads/init", method: "POST", body: ["total_size": payload.bytes, "sha256": payload.digest, "content_type": payload.type], headers: try await workerHeaders(sid: sid))
        guard created.upload_id.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil,
              (1...(8 * 1024 * 1024)).contains(created.chunk_size) else { throw NativeError.message("服务端分片参数无效。") }
        let file = try FileHandle(forReadingFrom: payload.file)
        defer { try? file.close() }
        var sent: Int64 = 0
        var index = 0
        while let chunk = try file.read(upToCount: created.chunk_size), !chunk.isEmpty {
            try Task.checkCancellation()
            phase = "上传第 \(index + 1) 个分片"
            try await sendChunk(chunk, index: index, uploadID: created.upload_id, sid: sid)
            sent += Int64(chunk.count); fraction = Double(sent) / Double(payload.bytes) * 0.65
            index += 1
        }
        guard sent == payload.bytes else { throw NativeError.message("上传文件在读取时发生变化。") }
        phase = "正在确认上传"
        let headers = try await workerHeaders(sid: sid)
        let (data, response) = try await client.raw("/slot/api/v1/jobs/uploads/complete", method: "POST", query: [URLQueryItem(name: "upload_id", value: created.upload_id)], headers: headers)
        try HTTPClient.validate(response, data: data)
        let job = try JSONDecoder().decode(NexusJob.self, from: data)
        guard job.job_id.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { throw NativeError.message("服务端任务编号无效。") }
        return job.job_id
    }

    private func sendChunk(_ chunk: Data, index: Int, uploadID: String, sid: String? = nil) async throws {
        let path = "/slot/api/v1/jobs/uploads/chunk/" + String(index)
        let query = [URLQueryItem(name: "upload_id", value: uploadID)]
        for attempt in 0..<3 {
            try Task.checkCancellation()
            let credentials = try await workerHeaders(sid: sid)
            if useCDN, chunk.count >= 128 * 1024 {
                do {
                    let ticket = try await edgeTicket(path + "?upload_id=" + uploadID, size: chunk.count, headers: credentials)
                    let (data, response) = try await edge.raw("/_sgx/u/" + ticket.ticket, method: "POST", data: chunk, headers: ["Content-Type": "application/octet-stream", "Accept-Encoding": "identity"])
                    if proof(response, ticket.proof) {
                        if [401, 403, 409].contains(response.statusCode) {
                            let failure = try? JSONDecoder().decode(ServerError.self, from: data)
                            throw NexusBusinessFailure(message: failure?.error ?? "存档服务拒绝了此分片（HTTP \(response.statusCode)）。")
                        }
                        if (200..<300).contains(response.statusCode) { return }
                    }
                } catch let failure as NexusBusinessFailure { throw failure }
                catch is CancellationError { throw CancellationError() }
                catch { if Task.isCancelled { throw CancellationError() } }
            }
            var headers = credentials; headers["Content-Type"] = "application/octet-stream"
            let data: Data, response: HTTPURLResponse
            do { (data, response) = try await client.raw(path, method: "POST", data: chunk, query: query, headers: headers) }
            catch {
                if attempt == 2 || Task.isCancelled { throw error }
                try await Task.sleep(nanoseconds: UInt64(1 << attempt) * 1_000_000_000)
                continue
            }
            if (200..<300).contains(response.statusCode) { return }
            let retryable = response.statusCode == 408 || response.statusCode == 429 || response.statusCode >= 500
            if !retryable || attempt == 2 { try HTTPClient.validate(response, data: data) }
            try await waitRetry(response, fallback: Double(1 << attempt))
        }
    }

    private func waitForJob(_ job: String, sid: String? = nil) async throws {
        let deadline = Date().addingTimeInterval(1800)
        while Date() < deadline {
            try Task.checkCancellation()
            let (bytes, response) = try await client.raw("/slot/api/v1/jobs/" + job, query: [URLQueryItem(name: "_tr", value: UUID().uuidString)], headers: try await workerHeaders(sid: sid))
            if response.statusCode == 429 || response.statusCode == 408 || response.statusCode >= 500 {
                phase = "存档服务暂忙，按服务要求等待重试"
                try await waitRetry(response, fallback: 3)
                continue
            }
            try HTTPClient.validate(response, data: bytes)
            let state = try JSONDecoder().decode(JSONValue.self, from: bytes)
            let status = state["status"].text.lowercased()
            if status == "done" { phase = "服务处理完成，正在准备结果"; fraction = 0.8; return }
            if ["failed", "error", "cancelled"].contains(status) { throw NativeError.message(state["error"].text.isEmpty ? "存档服务处理失败。" : String(state["error"].text.prefix(300))) }
            phase = status == "queued" ? "服务正在排队" : "服务正在处理"
            fraction = max(0.65, fraction)
            try await Task.sleep(nanoseconds: 3_000_000_000)
        }
        throw NativeError.message("等待服务超过 30 分钟，可稍后使用任务编号继续检查。")
    }

    private func waitRetry(_ response: HTTPURLResponse, fallback: Double) async throws {
        let raw = response.value(forHTTPHeaderField: "Retry-After") ?? ""
        var seconds = Double(raw)
        if seconds == nil, !raw.isEmpty {
            let formatter = DateFormatter()
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.timeZone = TimeZone(secondsFromGMT: 0)
            formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss z"
            seconds = formatter.date(from: raw)?.timeIntervalSinceNow
        }
        let delay = ceil(max(1, seconds ?? fallback))
        guard delay <= 600 else { throw NativeError.message("服务要求较长等待，请稍后重试当前任务。") }
        try await Task.sleep(nanoseconds: UInt64(delay) * 1_000_000_000)
    }

    private func edgeTicket(_ path: String, size: Int, headers: [String: String]) async throws -> NexusTicket {
        var headers = headers
        headers["X-SG-Path"] = String(path.dropFirst("/slot".count))
        headers["X-SG-Size"] = String(size)
        let (data, response) = try await client.raw("/slot/api/v1/jobs/edge-ticket", method: "POST", headers: headers)
        try HTTPClient.validate(response, data: data)
        let ticket = try JSONDecoder().decode(NexusTicket.self, from: data)
        guard ticket.ticket.range(of: "^[a-f0-9]{64}$", options: .regularExpression) != nil,
              ticket.proof.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { throw NativeError.message("CDN 返回的凭据无效。") }
        return ticket
    }

    private func proof(_ response: HTTPURLResponse, _ expected: String) -> Bool {
        response.value(forHTTPHeaderField: "X-SG-Proof") == expected &&
            (response.value(forHTTPHeaderField: "Cache-Control") ?? "").split(separator: ",").contains { $0.trimmingCharacters(in: .whitespaces).lowercased() == "no-store" }
    }

    private func downloadResult(_ job: String, sid: String? = nil, pendingAttempts: Int = 0) async throws -> URL {
        guard pendingAttempts < 300 else { throw NativeError.message("结果仍未准备好，可稍后用任务编号继续检查。") }
        phase = "正在下载结果"
        let path = "/slot/api/v1/jobs/" + job + "/result"
        let headers = try await workerHeaders(sid: sid)
        let (_, metadata) = try await client.raw(path, method: "HEAD", headers: headers)
        if metadata.statusCode == 202 {
            try await waitRetry(metadata, fallback: 2)
            try Task.checkCancellation()
            return try await downloadResult(job, sid: sid, pendingAttempts: pendingAttempts + 1)
        }
        try HTTPClient.validate(metadata)
        guard metadata.statusCode == 200, metadata.expectedContentLength <= 1024 * 1024 * 1024 else { throw NativeError.message("结果响应无效或超过 1 GiB。") }
        let progress: (Int64, Int64) -> Void = { [weak self] received, total in
            Task { @MainActor in self?.fraction = total > 0 ? 0.8 + min(1, Double(received) / Double(total)) * 0.2 : 0.8 }
        }
        var downloaded: URL?
        if useCDN {
            do {
                let ticket = try await edgeTicket(path, size: 0, headers: headers)
                let (file, response) = try await edge.downloadResponse("/_sgx/r/" + ticket.ticket, token: nil,
                                                                      headers: ["Accept-Encoding": "identity"], maximumBytes: 1024 * 1024 * 1024, progress: progress)
                let size = (try FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.int64Value ?? -1
                let tag = metadata.value(forHTTPHeaderField: "ETag")
                if response.statusCode == 200, proof(response, ticket.proof),
                   (metadata.expectedContentLength <= 0 || metadata.expectedContentLength == size),
                   (tag == nil || tag == response.value(forHTTPHeaderField: "ETag")) { downloaded = file }
                else { try? FileManager.default.removeItem(at: file) }
            } catch { if Task.isCancelled { throw CancellationError() } }
        }
        if downloaded == nil {
            let (file, response) = try await client.downloadResponse(path, token: nil, headers: headers, maximumBytes: 1024 * 1024 * 1024, progress: progress)
            let size = (try FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.int64Value ?? -1
            guard response.statusCode == 200, metadata.expectedContentLength <= 0 || size == metadata.expectedContentLength else {
                try? FileManager.default.removeItem(at: file); throw NativeError.message("结果文件未下载完整，请重试。")
            }
            downloaded = file
        }
        guard let downloaded else { throw NativeError.message("结果文件不可用。") }
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("nexus-result-" + job, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let destination = folder.appendingPathComponent("xcsave-" + job + ".zip")
        if FileManager.default.fileExists(atPath: destination.path) { try FileManager.default.removeItem(at: destination) }
        try FileManager.default.moveItem(at: downloaded, to: destination)
        return destination
    }
}

extension SaveNexusStore {
    func configureConsoleRoot(_ root: URL) { consoleRoot = root.resolvingSymlinksInPath().standardizedFileURL }

    func refreshLocalStatus() {
        guard let grant, grant.expiresAt <= Date() else { return }
        try? vault.remove(key: "savenexus.cn")
        self.grant = nil
        error = "SaveNexus(CN) 授权已到期，请重新连接。"
    }

    func refreshIdentity() async throws {
        guard let saved = grant, saved.expiresAt > Date() else { throw NativeError.message("请先连接 SaveNexus(CN)。") }
        let profile: JSONValue
        do { profile = try await client.request("/me", token: saved.token) }
        catch {
            if case NativeError.unauthorized = error, grant?.token == saved.token { try? vault.remove(key: "savenexus.cn"); grant = nil }
            throw error
        }
        guard grant?.token == saved.token else { throw NativeError.message("授权已变化，请重试。") }
        let user = profile["user"]
        let name = [user.text, user["username"].text, user["login"].text].first { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty } ?? ""
        guard !name.isEmpty else { throw NativeError.message("服务未返回可核对的账号标识。") }
        let updated = NexusGrant(token: saved.token, username: name, expiresAt: saved.expiresAt, renewAt: saved.renewAt, remember: saved.remember)
        if updated.remember { try vault.write(updated, key: "savenexus.cn") }
        grant = updated
    }

    private func workerHeaders(sid: String?) async throws -> [String: String] {
        var headers = try await authorizedHeaders()
        if let sid, !sid.isEmpty {
            guard sid.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { throw NativeError.message("服务预占会话无效。") }
            headers["X-Moon-Session"] = sid
        }
        return headers
    }

    private func consoleFile(_ value: String, output: Bool = false) throws -> URL {
        guard let root = consoleRoot, value.hasPrefix("/"), !value.contains("\0") else { throw NativeError.message("主机工作区文件路径无效。") }
        let url = URL(fileURLWithPath: value).standardizedFileURL
        let resolved = url.resolvingSymlinksInPath().path
        guard resolved.hasPrefix(root.path + "/"), resolved != root.path else { throw NativeError.message("服务文件不在当前主机工作区内。") }
        if output {
            guard !FileManager.default.fileExists(atPath: url.path) else { throw NativeError.message("输出文件已存在，请重新准备主机工作副本。") }
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        } else {
            let info = try url.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
            guard info.isRegularFile == true, info.isSymbolicLink != true, let size = info.fileSize, size <= 1024 * 1024 * 1024 else { throw NativeError.message("主机任务的输入文件无效或超过 1 GiB。") }
        }
        return url
    }

    func executeConsoleService(_ input: JSONValue) async throws -> JSONValue {
        let operation = input["op"].text
        let operationID = input["operationId"].text
        guard !operationID.isEmpty, operationID.count <= 128 else { throw NativeError.message("主机服务操作编号无效。") }
        consoleRequests[operationID, default: 0] += 1
        consoleBusy = true
        defer {
            consoleRequests[operationID, default: 1] -= 1
            if consoleRequests[operationID] == 0 { consoleRequests.removeValue(forKey: operationID) }
            consoleBusy = !consoleRequests.isEmpty
        }
        if operation == "console.service.identity" {
            refreshLocalStatus()
            if grant?.username.isEmpty == true { try await refreshIdentity() }
            guard let grant, grant.expiresAt > Date() else { return .object(["signedIn": .boolean(false), "account": .string("")]) }
            return .object(["signedIn": .boolean(true), "account": .string(grant.username)])
        }
        guard !processing else { throw NativeError.message("存档服务正在处理其他任务，请完成后再操作主机。") }
        let sid = input["sid"].text.isEmpty ? nil : input["sid"].text
        if operation == "console.service.derive" {
            let clientValue = input["clientValue"].text, serverValue = input["serverValue"].text
            for value in [clientValue, serverValue] {
                guard value.range(of: "^[a-fA-F0-9]{32}$", options: .regularExpression) != nil else { throw NativeError.message("主机握手请求无效。") }
            }
            let payload = try MultipartPayload.prepare([], fields: ["operation": "ppr_derive", "platform": "ps5", "client_value": clientValue, "server_value": serverValue])
            defer { try? FileManager.default.removeItem(at: payload.file) }
            var headers = try await workerHeaders(sid: sid); headers["Content-Type"] = payload.type
            let (bytes, response) = try await client.raw("/slot/api/v1/jobs", method: "POST", data: Data(contentsOf: payload.file), headers: headers)
            try HTTPClient.validate(response, data: bytes)
            let job = try JSONDecoder().decode(NexusJob.self, from: bytes)
            guard job.job_id.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil else { throw NativeError.message("服务任务编号无效。") }
            try await waitForJob(job.job_id, sid: sid)
            var result: JSONValue = .null
            for attempt in 0..<300 {
                let (bytes, response) = try await client.raw("/slot/api/v1/jobs/" + job.job_id + "/result", query: [URLQueryItem(name: "_tr", value: UUID().uuidString)], headers: try await workerHeaders(sid: sid))
                if response.statusCode == 202 || response.statusCode == 429 {
                    guard attempt < 299 else { throw NativeError.message("主机服务结果仍未准备好，请稍后重试。") }
                    try await waitRetry(response, fallback: 2)
                    continue
                }
                try HTTPClient.validate(response, data: bytes)
                result = try JSONDecoder().decode(JSONValue.self, from: bytes)
                break
            }
            let fields = [("key1", 32), ("key2", 32), ("nonce1", 8), ("nonce2", 8)]
            var keys = ""
            for (name, size) in fields {
                let value = result[name].text
                guard value.count == size, value.range(of: "^[a-fA-F0-9]+$", options: .regularExpression) != nil else { throw NativeError.message("主机服务握手结果无效。") }
                keys += value
            }
            return .object(["keys": .string(keys)])
        }
        if operation == "console.service.decrypt" || operation == "console.service.encrypt" {
            let source = try consoleFile(input["inputPath"].text)
            let target = try consoleFile(input["outputPath"].text, output: true)
            let name = try SaveLibrary.validName(input["inputName"].text)
            let size = (try FileManager.default.attributesOfItem(atPath: source.path)[.size] as? NSNumber)?.int64Value ?? 0
            var fields = ["operation": "decrypt", "platform": "ps5", "include_sce_sys": "true"]
            if operation == "console.service.encrypt" {
                let account = input["accountId"].text
                guard account.range(of: "^[a-fA-F0-9]{16}$", options: .regularExpression) != nil else { throw NativeError.message("PSN 账号值无效。") }
                fields = ["operation": "encrypt", "platform": "ps5", "account_id": account]
            }
            let record = LocalSave(id: UUID(), name: name, bytes: size, importedAt: Date(), digest: "", source: "主机工作副本", note: "", favorite: false)
            let payload = try await Task.detached(priority: .userInitiated) { try MultipartPayload.prepare([(record, source)], fields: fields, maximumInputBytes: 1024 * 1024 * 1024) }.value
            defer { try? FileManager.default.removeItem(at: payload.file) }
            try Task.checkCancellation()
            let job = try await upload(payload, sid: sid)
            try await waitForJob(job, sid: sid)
            let file = try await downloadResult(job, sid: sid)
            do { try FileManager.default.moveItem(at: file, to: target) }
            catch { try? FileManager.default.removeItem(at: file); throw error }
            return .object(["path": .string(target.path)])
        }
        if operation == "console.service.reserve" {
            var fields: [String: JSONValue] = [:]
            for key in ["device", "account", "batch"] {
                guard input[key].text.range(of: "^[a-f0-9]{64}$", options: .regularExpression) != nil else { throw NativeError.message("主机传回预占参数无效。") }
                fields[key] = input[key]
            }
            guard (1...64).contains(input["files"].array.count) else { throw NativeError.message("主机镜像数量无效。") }
            fields["files"] = input["files"]
            var headers = try await authorizedHeaders(); headers["Content-Type"] = "application/json"
            let (bytes, response) = try await client.raw("/slot/begin", method: "POST", data: JSONEncoder().encode(fields), headers: headers)
            try HTTPClient.validate(response, data: bytes)
            let result = try JSONDecoder().decode(JSONValue.self, from: bytes)
            guard result["sid"].text.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil,
                  !result["artifact"].text.isEmpty, let grant else { throw NativeError.message("主机传回预占响应无效。") }
            return .object(["sid": result["sid"], "artifact": result["artifact"], "account": .string(grant.username)])
        }
        if operation == "console.service.receipt" || operation == "console.service.release" {
            guard let grant, input["account"].text == grant.username else { throw NativeError.message("请切回发起此次传回的 SaveNexus(CN) 账号。") }
            guard input["sid"].text.range(of: "^[a-f0-9]{32}$", options: .regularExpression) != nil,
                  !input["artifact"].text.isEmpty else { throw NativeError.message("主机传回凭据无效。") }
            let path = operation == "console.service.receipt" ? "/slot/receipt" : "/slot/cancel"
            let expected = operation == "console.service.receipt" ? "sealed" : "released"
            var headers = try await authorizedHeaders(); headers["Content-Type"] = "application/json"
            let body = ["sid": input["sid"], "artifact": input["artifact"]]
            let (bytes, response) = try await client.raw(path, method: "POST", data: JSONEncoder().encode(body), headers: headers)
            try HTTPClient.validate(response, data: bytes)
            let result = try JSONDecoder().decode(JSONValue.self, from: bytes)
            guard result["state"].text == expected else { throw NativeError.message("服务尚未确认主机传回回执，记录已保留。") }
            return result
        }
        throw NativeError.message("不支持的主机服务操作。")
    }
}

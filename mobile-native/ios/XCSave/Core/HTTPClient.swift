import Foundation

final class SameOriginDelegate: NSObject, URLSessionTaskDelegate, URLSessionDownloadDelegate {
    private let origin: URL
    private let progress: ((Int64, Int64) -> Void)?
    private let maximumBytes: Int64
    init(origin: URL, maximumBytes: Int64 = AppConfig.documentLimit, progress: ((Int64, Int64) -> Void)? = nil) {
        self.origin = origin
        self.progress = progress
        self.maximumBytes = maximumBytes
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        // Never forward account or provider credentials to a redirected host.
        // Mutation redirects may rewrite POST into GET. API routes are fixed;
        // require the original URL for both reads and writes.
        completionHandler(nil)
    }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didWriteData bytesWritten: Int64, totalBytesWritten: Int64, totalBytesExpectedToWrite: Int64) {
        if totalBytesWritten > maximumBytes || totalBytesExpectedToWrite > maximumBytes { downloadTask.cancel(); return }
        progress?(totalBytesWritten, max(0, totalBytesExpectedToWrite))
    }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {}
}

final class HTTPClient {
    let base: URL
    private let delegate: SameOriginDelegate
    private let session: URLSession

    init(base: URL = AppConfig.api) {
        self.base = base
        delegate = SameOriginDelegate(origin: base)
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForRequest = 30
        configuration.timeoutIntervalForResource = 600
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCache = nil
        session = URLSession(configuration: configuration, delegate: delegate, delegateQueue: nil)
    }

    static func sameOrigin(_ left: URL, _ right: URL) -> Bool {
        left.scheme == "https" && right.scheme == "https" && left.host?.lowercased() == right.host?.lowercased()
            && (left.port ?? 443) == (right.port ?? 443) && left.user == nil && left.password == nil
    }

    func endpoint(_ path: String, query: [URLQueryItem] = []) throws -> URL {
        guard path.hasPrefix("/"), !path.hasPrefix("//"), !path.contains(".."),
              !path.contains("\\"), !path.contains("#"), !path.contains("?") else {
            throw NativeError.message("请求路径无效。")
        }
        guard var components = URLComponents(url: base, resolvingAgainstBaseURL: false) else {
            throw NativeError.message("服务地址无效。")
        }
        components.path = base.path.trimmingCharacters(in: CharacterSet(charactersIn: "/")).isEmpty
            ? path : base.path.trimmingCharacters(in: CharacterSet(charactersIn: "/")).split(separator: "/").map(String.init).reduce("") { $0 + "/" + $1 } + path
        components.queryItems = query.isEmpty ? nil : query
        guard let url = components.url, Self.sameOrigin(url, base) else { throw NativeError.message("请求地址无效。") }
        return url
    }

    func request<T: Decodable>(_ path: String, method: String = "GET", body: [String: Any]? = nil,
                               token: String? = nil, query: [URLQueryItem] = [], headers: [String: String] = [:], as: T.Type = T.self) async throws -> T {
        let url = try endpoint(path, query: query)
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("xcsave/\(AppConfig.version) (iOS native)", forHTTPHeaderField: "User-Agent")
        if let token, !token.isEmpty { request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
        for (key, value) in headers { request.setValue(value, forHTTPHeaderField: key) }
        if let body {
            request.httpBody = try JSONSerialization.data(withJSONObject: body)
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let (data, response) = try await boundedData(request)
        try Self.validate(response, data: data)
        return try JSONDecoder().decode(T.self, from: data)
    }

    func raw(_ path: String, method: String = "GET", data: Data? = nil, query: [URLQueryItem] = [],
             headers: [String: String] = [:]) async throws -> (Data, HTTPURLResponse) {
        var request = URLRequest(url: try endpoint(path, query: query))
        request.httpMethod = method
        request.httpBody = data
        request.timeoutInterval = path.hasSuffix("/uploads/complete") ? 300 : 60
        request.setValue("xcsave/\(AppConfig.version) (iOS native)", forHTTPHeaderField: "User-Agent")
        for (key, value) in headers { request.setValue(value, forHTTPHeaderField: key) }
        let (bytes, response) = try await boundedData(request)
        guard bytes.count <= 4 * 1024 * 1024, let http = response as? HTTPURLResponse else { throw NativeError.message("服务器响应无效或过大。") }
        return (bytes, http)
    }

    private func boundedData(_ request: URLRequest) async throws -> (Data, URLResponse) {
        let maximum = 4 * 1024 * 1024
        let (stream, response) = try await session.bytes(for: request)
        defer { stream.task.cancel() }
        guard response.expectedContentLength <= Int64(maximum) else { throw NativeError.message("服务器响应过大。") }
        var data = Data()
        data.reserveCapacity(response.expectedContentLength > 0 ? Int(response.expectedContentLength) : 64 * 1024)
        for try await byte in stream {
            guard data.count < maximum else { throw NativeError.message("服务器响应超过 4 MiB，已停止读取。") }
            data.append(byte)
        }
        return (data, response)
    }

    static func validate(_ response: URLResponse, data: Data = Data()) throws {
        guard let http = response as? HTTPURLResponse else { throw NativeError.message("服务器响应无效。") }
        guard (200..<300).contains(http.statusCode) else {
            if http.statusCode == 401 { throw NativeError.unauthorized }
            let failure = try? JSONDecoder().decode(ServerError.self, from: data)
            let message = failure?.error ?? failure?.message ?? failure?.detail
            throw NativeError.message(message.map { String($0.prefix(300)) } ?? "请求失败（HTTP \(http.statusCode)）。")
        }
    }

    func download(_ path: String, token: String?, headers: [String: String] = [:], maximumBytes: Int64 = AppConfig.documentLimit,
                  progress: @escaping (Int64, Int64) -> Void) async throws -> URL {
        try await downloadResponse(path, token: token, headers: headers, maximumBytes: maximumBytes, progress: progress).0
    }

    func downloadResponse(_ path: String, token: String?, headers: [String: String] = [:], maximumBytes: Int64 = AppConfig.documentLimit,
                          progress: @escaping (Int64, Int64) -> Void) async throws -> (URL, HTTPURLResponse) {
        var request = URLRequest(url: try endpoint(path))
        request.setValue("xcsave/\(AppConfig.version) (iOS native)", forHTTPHeaderField: "User-Agent")
        if let token { request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
        for (key, value) in headers { request.setValue(value, forHTTPHeaderField: key) }
        let delegate = SameOriginDelegate(origin: base, maximumBytes: maximumBytes, progress: progress)
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForRequest = 120
        configuration.timeoutIntervalForResource = 1800
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        let transfer = URLSession(configuration: configuration, delegate: delegate, delegateQueue: nil)
        defer { transfer.finishTasksAndInvalidate() }
        let (temporary, response) = try await transfer.download(for: request)
        try Self.validate(response)
        guard let response = response as? HTTPURLResponse else { throw NativeError.message("下载响应无效。") }
        let attributes = try FileManager.default.attributesOfItem(atPath: temporary.path)
        guard let length = attributes[.size] as? NSNumber, length.int64Value <= maximumBytes else {
            throw NativeError.message("存档文件超过本机下载限制，下载已停止。")
        }
        let retained = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.moveItem(at: temporary, to: retained)
        return (retained, response)
    }
}


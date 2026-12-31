import XCTest
@testable import XCSave

final class CoreTests: XCTestCase {
    @MainActor
    func testChangingConsoleClearsSelectionsAndRejectsDownloadWithoutItsCatalog() async {
        let store = NativeConsoleStore(service: SaveNexusStore())
        let first = JSONValue.object(["host": .string("192.168.1.20"), "hostId": .string("001122334455")])
        let second = JSONValue.object(["host": .string("192.168.1.21"), "hostId": .string("aabbccddeeff")])
        store.selectConsole(first)
        store.selectedUser = "old-user"; store.selectedTitle = "old-game"
        store.selectedEntries = ["old-entry"]; store.preview = .object(["backupId": .string("old-backup")])
        store.selectConsole(second)
        XCTAssertEqual(store.selectedConsole, second)
        XCTAssertTrue(store.selectedUser.isEmpty); XCTAssertTrue(store.selectedTitle.isEmpty)
        XCTAssertTrue(store.selectedEntries.isEmpty); XCTAssertNil(store.preview)
        XCTAssertTrue(store.users.isEmpty); XCTAssertTrue(store.entries.isEmpty)
        store.commandBusy = true
        store.selectConsole(first)
        XCTAssertEqual(store.selectedConsole, second, "An active operation must keep its selected console")
        store.commandBusy = false
        await store.download()
        XCTAssertTrue(store.error.contains("读取这台 PS5"))
    }

    func testDeepLinksAreIdentifiersOnly() throws {
        let id = String(repeating: "a", count: 48)
        XCTAssertEqual(DeepLink(url: try XCTUnwrap(URL(string: "xcsave://saves/" + id))), .save(id))
        XCTAssertEqual(DeepLink(url: try XCTUnwrap(URL(string: "xcsave://modules/gta6-standard-editor"))), .module("gta6-standard-editor"))
        XCTAssertEqual(DeepLink(url: try XCTUnwrap(URL(string: "xcsave://devices"))), .devices)
        XCTAssertNil(DeepLink(url: try XCTUnwrap(URL(string: "xcsave://devices?cancel=true"))))
        XCTAssertNil(DeepLink(url: try XCTUnwrap(URL(string: "xcsave://devices/arbitrary"))))
        for value in ["https://example.com", "xcsave://saves/" + id + "?token=x", "xcsave://modules/../../etc", "xcsave://modules/a/b", "xcsave://user@modules/module", "xcsave://modules:1234/module"] {
            XCTAssertNil(DeepLink(url: try XCTUnwrap(URL(string: value))))
        }
    }

    func testExactIntegerRoundTrip() throws {
        let raw = Data("{\"signed\":9007199254740993,\"unsigned\":18446744073709551615,\"negative\":-9223372036854775808,\"fraction\":0.125,\"enabled\":true}".utf8)
        let value = try JSONDecoder().decode(JSONValue.self, from: raw)
        XCTAssertEqual(value["signed"].text, "9007199254740993")
        XCTAssertEqual(value["unsigned"].text, "18446744073709551615")
        XCTAssertEqual(value["negative"].text, "-9223372036854775808")
        XCTAssertTrue(value["enabled"].bool)
        let encoded = try JSONEncoder().encode(value)
        XCTAssertEqual(try JSONDecoder().decode(JSONValue.self, from: encoded), value)
        let text = try XCTUnwrap(String(data: encoded, encoding: .utf8))
        XCTAssertTrue(text.contains("18446744073709551615"))
        XCTAssertTrue(text.contains("9007199254740993"))
    }

    func testDocumentNamesCannotEscapeLibrary() throws {
        XCTAssertEqual(try SaveLibrary.validName("progress.zip"), "progress.zip")
        for value in ["", "..", "../secret", "folder/file", "folder\\file", "x\ny", "x\0y", String(repeating: "x", count: 241)] {
            XCTAssertThrowsError(try SaveLibrary.validName(value))
        }
    }

    func testImportExportNeverMutatesSource() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("native-library-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let source = root.appendingPathComponent("original.zip")
        let original = Data("user-provided opaque save test".utf8)
        try original.write(to: source)
        let library = SaveLibrary(root: root.appendingPathComponent("library"))
        var saved = try await library.add(source: source)
        XCTAssertEqual(saved.bytes, Int64(original.count))
        XCTAssertEqual(try Data(contentsOf: source), original)
        saved.name = "renamed.zip"; saved.note = "checkpoint"; saved.favorite = true
        try await library.update(saved)
        let records = try await library.list()
        XCTAssertEqual(records.count, 1)
        XCTAssertTrue(try XCTUnwrap(records.first).favorite)
        let exported = try await library.export(saved)
        defer { try? FileManager.default.removeItem(at: exported.deletingLastPathComponent()) }
        XCTAssertEqual(try Data(contentsOf: exported), original)
        try await library.delete(saved.id)
        let remaining = try await library.list()
        XCTAssertTrue(remaining.isEmpty)
        XCTAssertEqual(try Data(contentsOf: source), original)
    }

    func testFailedDownloadDigestDoesNotCommitFile() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("native-digest-test-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let source = root.appendingPathComponent("progress.zip")
        try Data("payload".utf8).write(to: source)
        let library = SaveLibrary(root: root.appendingPathComponent("library"))
        do {
            _ = try await library.add(source: source, expectedDigest: String(repeating: "0", count: 64))
            XCTFail("Mismatched digest was accepted")
        } catch {}
        let remaining = try await library.list()
        XCTAssertTrue(remaining.isEmpty)
    }

    func testEndpointKeepsAPIOriginAndPrefix() throws {
        let client = HTTPClient()
        XCTAssertEqual(try client.endpoint("/auth/me").absoluteString, "https://api.xcsave.fun/v2/auth/me")
        XCTAssertThrowsError(try client.endpoint("//attacker.invalid/path"))
        XCTAssertThrowsError(try client.endpoint("/../outside"))
        XCTAssertFalse(HTTPClient.sameOrigin(URL(string: "https://attacker.invalid")!, AppConfig.api))
        XCTAssertFalse(HTTPClient.sameOrigin(URL(string: "http://api.xcsave.fun")!, AppConfig.api))
    }

    func testGameModuleFixturesOpenWithCompiledEngine() async throws {
        guard EngineBridge.available else { throw XCTSkip("Full XCFramework build required") }
        let engine = EngineBridge()
        for (id, schema) in [("gta6-standard-editor", 2.0), ("nioh3-save-editor", 1.0)] {
            let input = try XCTUnwrap(Bundle(for: CoreTests.self).url(forResource: id + "-synthetic-workspace", withExtension: "zip"))
            let directory = FileManager.default.temporaryDirectory.appendingPathComponent("native-engine-test-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            defer { try? FileManager.default.removeItem(at: directory) }
            let opened = try await engine.call(["op": .string("open"), "moduleId": .string(id), "inputPath": .string(input.path), "dataDir": .string(directory.path)])
            XCTAssertEqual(opened["document"]["schemaVersion"].number, schema)
            XCTAssertFalse(opened["document"]["categories"].array.isEmpty)
            let session = opened["sessionId"]
            _ = try await engine.call(["op": .string("close"), "sessionId": session])
            do {
                _ = try await engine.call(["op": .string("document"), "sessionId": session])
                XCTFail("Closed session remained accessible")
            } catch {}
        }
    }
}

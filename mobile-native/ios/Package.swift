// swift-tools-version: 5.9
import PackageDescription

// This small package tests only the Foundation cancellation registry. It does
// not compile the SwiftUI app, call production APIs or require an XCFramework.
let package = Package(
    name: "XCSaveOperationRegistry",
    platforms: [.macOS(.v12)],
    products: [.library(name: "OperationRegistry", targets: ["OperationRegistry"])],
    targets: [
        .target(name: "OperationRegistry", path: "XCSave/Services", exclude: ["ConsoleServiceAdapter.swift", "SaveNexusStore.swift", "ConsoleNetworkAccess.swift"], sources: ["CancelledOperationRegistry.swift"]),
        .testTarget(name: "OperationRegistryTests", dependencies: ["OperationRegistry"], path: "Tests", exclude: ["CoreTests.swift", "Fixtures"], sources: ["CancellationRegistryTests.swift"]),
    ]
)

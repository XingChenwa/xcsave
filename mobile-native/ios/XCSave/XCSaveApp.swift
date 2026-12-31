import SwiftUI

@main
@MainActor
struct XCSaveApp: App {
    @StateObject private var store = AppStore()
    @StateObject private var services: SaveNexusStore
    @StateObject private var console: NativeConsoleStore
    @AppStorage("native.theme") private var theme = "system"

    init() {
        let services = SaveNexusStore()
        _services = StateObject(wrappedValue: services)
        _console = StateObject(wrappedValue: NativeConsoleStore(service: services))
    }

    var body: some Scene {
        WindowGroup {
            RootView().environmentObject(store).environmentObject(services)
                .environmentObject(console)
                .preferredColorScheme(theme == "light" ? .light : theme == "dark" ? .dark : nil)
                .tint(Palette.accent)
                .onOpenURL { store.handle($0) }
        }
    }
}


# xcsave

### A PS5 save workbench for desktop and mobile

[简体中文](README.zh-CN.md) · [Download](https://github.com/XingChenwa/xcsave/releases) · [Website](https://xcsave.fun) · [QQ Group: 752968020](https://qm.qq.com/q/nJ9rKw3tcW)

**xcsave helps you manage, back up, and edit supported PlayStation 5 game saves.** Connect to a PS5 over your local network, organize saves in a library, prepare editing copies, open compatible game editors, and preview changes before sending a save back to the console.

It also provides workflows for compatible PC save files, including save-folder discovery, backup copies, import/export, and editing through game-specific modules.

## What xcsave does

| Area | Capabilities |
| --- | --- |
| **Guided Save** | Dedicated page for service authorization, original backup, replacement from your library, local files or community, and return confirmation |
| **Diagnostics** | English diagnostic events, issue and provider filters, and filtered exports |
| **PS5 saves** | Console discovery and pairing, save browsing, transfers, backup management, and return-to-console workflows |
| **Save library** | Search and organize saves, import files, keep working copies, and export backups |
| **Game editors** | Install compatible modules and edit supported fields using standard editor pages, forms, or embedded interfaces |
| **PC saves** | Find supported save folders, prepare editing copies, preview replacements, and export results |
| **Community** | Browse modules and shared saves; sign in to download modules, themes, and community save packages |
| **Appearance** | Light and dark appearance, theme packages, and workspace customization |

Editing support depends on the game module and save format. A module defines which games, save versions, fields, and actions it supports.

## PS5 save workflow

1. **Connect** — put the PS5 and xcsave on the same local network, discover or enter the console address, and complete pairing.
2. **Back up** — browse the console's saves, choose a game or slot, and download a backup.
3. **Prepare a working copy** — create an editable workspace, using the configured save service when the selected workflow requires one.
4. **Edit** — open a compatible game module, make changes, and save the editing copy.
5. **Review and return** — inspect the transfer preview and confirm which save should be sent back to the console.

The library also supports working with imported save files. PC workflows use supported local save folders and offer backup, export, and replacement previews.

## Platforms and downloads

- **Windows / macOS:** desktop application built with Go and Wails. Release downloads include a Windows installer and a macOS Universal package for Intel and Apple silicon.
- **Android:** native Kotlin application with Android views.
- **iOS:** native SwiftUI application.

Get desktop packages from [Releases](https://github.com/XingChenwa/xcsave/releases). Android development APKs and iOS simulator bundles are available in [Actions build artifacts](https://github.com/XingChenwa/xcsave/actions).

Windows packages are unsigned, and macOS packages use ad-hoc signing without notarization. Production Android and iOS device distribution require the appropriate owner signing identity.

## Development

The desktop host uses **Go 1.26** and **Wails 3.1**. Its interface combines **Vue 3**, **React 19**, and **TypeScript**, with a **Rust / WebAssembly** theme engine. Mobile interfaces are native; Go bridge libraries provide shared save and console functionality.

| Directory | Contents |
| --- | --- |
| `desktop-wails/` | Desktop application, frontend, and local save workflows |
| `mobile-native/` | Native Android/iOS apps and bridge libraries |
| `modulehub/` | Shared protocol types, version handling, download validation, and title data |
| `native-modules/` | Native editor implementations and supporting data |
| `ui-shared/` | Shared interface resources |
| `examples/` | Module and theme examples |
| `scripts/` | Development, versioning, and packaging tools |

Install Go 1.26, Node.js 22, and the platform dependencies required by Wails. Keep the sibling directories in place: local Go modules and frontend scripts rely on their relative paths.

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
npm --prefix desktop-wails/frontend ci
npm --prefix desktop-wails/frontend run build
cd desktop-wails
wails3 build
```

Rust with the `wasm32-unknown-unknown` target is needed when changing the theme engine. A compiled theme core is included for ordinary frontend builds.

For more detail, see the [desktop guide](desktop-wails/README.md), [native mobile guide](mobile-native/README.zh-CN.md), and [release guide](docs/GITHUB-CLIENT-RELEASES.zh-CN.md). These detailed guides are currently available in Chinese.

## License

Application code is licensed under [GNU GPL v3.0](LICENSE). Client dependency notices are provided in [NOTICE](NOTICE).

# xcsave

**A PS5 and desktop game-save manager with modular save editors.**

[Website](https://xcsave.fun/) · [Developer docs](docs/README.zh-CN.md) · [Windows / macOS downloads](https://github.com/XingChenwa/xcsave/releases) · [简体中文](README.zh-CN.md) · [Report an issue](https://github.com/XingChenwa/xcsave/issues)

xcsave is a free **PS5 and desktop game-save manager**. It brings save browsing, a save library, backups, and **game-specific save-editor modules** into one desktop workspace.

## What does xcsave do?

The full xcsave client provides:

| Area | Purpose |
| --- | --- |
| **PS5 save management** | Work with supported PS5 saves through device and save-library views. |
| **Desktop save management** | Browse and manage local game-save folders and related files on your computer. |
| **Save library and backups** | Keep collections organized, preserve copies, and export files for storage or sharing. |
| **Modular save editors** | Use game-specific modules to view and edit supported save data. |
| **Themes and language** | Customize the workspace with themes, images, labels, and English or Simplified Chinese. |

Available editing features depend on the game, its module, the save format, and the supported platform.

## About this repository

This repository publishes **xcsave Public Core**, a standalone open-source subset built with **Vue 3, TypeScript, Go, and Wails 3**. The included source covers the general desktop interface, themes, and ordinary local file management.

The full client's PS5 device workflows and game-specific save-editor modules are outside this public-core snapshot. The build instructions below produce **Public Core**.

The current source version is **1.0.46-public-core.1**, with public-core and module-interface documentation referencing full client **1.0.46 / 11497**. This delivery reuses the existing Windows and macOS client packages; see [artifacts and SHA-256](docs/RELEASES.zh-CN.md).

The latest full-client delivery is **1.0.47 / 11498**; its portable browser protocol is documented here. The Public Core snapshot scope remains unchanged.

## Module developers

The standalone [Go WASI SDK](module-sdk/) and [note example](examples/portable-note/) adapt ordinary `http.Handler` implementations to the full client's module transport. The SDK supports one request per instance (host 1.0.31+) and the retained `stdio-stream-v1` session (host 1.0.46+).

[Full browser modules (host 1.0.47+)](docs/EMBEDDED-WEB.zh-CN.md) · [Integration guide](docs/MODULE-INTEGRATION.zh-CN.md) · [Portable transport](docs/PORTABLE-MODULES.zh-CN.md) · [Manifest schema](docs/module.schema.json)

WASI packages use the `any / wasm32` target; mobile compatibility needs separate device validation. The SDK is separate from the Public Core application.

## What can I use this public core for?

Use xcsave to keep copies of local game-save folders, game configuration files, or other personal folders you want to preserve. This public edition handles those folders as ordinary local files.

A typical workflow is:

1. **Choose a folder** containing your local saves or related files.
2. **Browse and check its contents** with filename search and read-only previews for supported text files.
3. **Keep a copy** with **Back up this folder**, or use **Export folder ZIP** to choose where to save an archive.

Backups are kept in separate directories for each source folder, and every backup creates a new ZIP. You can also make the workspace your own with custom colors, navigation labels, and a local background image.

## Public Core features

- **Local folder browser** — choose a folder with the system picker, search filenames, navigate subfolders, and open folders in your file manager.
- **Read-only text previews** — view supported UTF-8 text files up to 512 KiB.
- **ZIP backups and export** — keep backups separated by source folder and export a folder to a new ZIP file.
- **Custom themes** — change colors, navigation labels, and local PNG, JPEG, or WebP backgrounds; import and export theme JSON.
- **Instant language switching** — use English, Simplified Chinese, or your system language.
- **System-aware appearance** — follow the system theme or choose light or dark mode.

## Getting started

### Requirements

- Go **1.26 or newer**.
- Node.js **22.12 or newer**, with npm.
- Windows: the WebView2 runtime.
- Other desktop systems: the native build dependencies required by Wails 3.

Native builds and self-tests for this public core have been validated on Windows. Native macOS and Linux runtime behavior has not been validated for this edition.

### Build the desktop app on Windows

Run these commands in PowerShell:

```powershell
git clone https://github.com/XingChenwa/xcsave.git
cd xcsave

npm --prefix frontend ci
npm --prefix frontend run build

New-Item -ItemType Directory -Force build | Out-Null
go build -tags production -trimpath -o build/xcsave-public-core.exe .

.\build\xcsave-public-core.exe
```

Build the frontend before compiling Go: its output is embedded into the desktop executable. Go bindings are already included in the repository.

### Try the browser demo

```sh
npm --prefix frontend ci
npm --prefix frontend run dev
```

Open **[127.0.0.1:9250/?demo=1](http://127.0.0.1:9250/?demo=1)**.

The browser demo uses sample files and simulated backup/export results. Run the desktop app to work with actual local folders.

## Themes

Open **Themes & backgrounds** to change appearance, edit navigation labels, select a local image, or import a theme JSON file.

A minimal theme looks like this:

```json
{
  "format": "xcsave-public-core-theme",
  "version": 1,
  "name": "Evening",
  "mode": "dark",
  "colors": {
    "accent": "#8b5cf6"
  },
  "texts": {
    "files": "My files",
    "tagline": "A little space for your local files."
  },
  "backgroundImage": ""
}
```

| Setting | Supported values |
| --- | --- |
| Appearance | `system`, `light`, `dark` |
| Colors | `accent`, `bg`, `surface`, `text`, `muted`, `border`; six-digit hex values |
| Text labels | `files`, `themes`, `settings`, `tagline`; plain text up to 80 characters |
| Backgrounds | Local PNG, JPEG, or WebP images, up to 8 MiB when selected in the app |
| Theme import | JSON files up to 12 MiB |

Select a background image in the app to embed it in the exported theme. Remote image URLs, scripts, and arbitrary CSS are not part of this theme format. Public Core themes use their own format, separate from full-client theme packages.

## Local data

File operations use the folder you select. Text previews are read-only, and backups create new ZIP files without overwriting existing archives.

- **Backups:** the system user configuration directory under `xcsave-public-core/backups/folder-<id>/`.
- **Themes and language:** local WebView storage. Selected background images are embedded in local theme data.
- **Custom data location:** set `XCSAVE_PUBLIC_DATA_DIR` before launching the app.

The core does not automatically connect to the configured cloud services or upload your files. The website button opens the project website in your system browser. Public service URLs are listed in [`frontend/src/public-config.ts`](frontend/src/public-config.ts).

Folder browsing supports up to 10,000 entries per directory. ZIP creation rejects symbolic links and special files, and removes an incomplete archive if a source file changes during the operation.

## Development

```powershell
# Run after installing dependencies and building the frontend.
npm --prefix frontend test
go test ./...
node scripts/source-manifest.mjs --check

# Check the compiled desktop program.
.\build\xcsave-public-core.exe -version
.\build\xcsave-public-core.exe -selftest
```

If you change the Go service's exported methods, regenerate bindings with the Wails 3 CLI matching the dependency in `go.mod`, then rebuild the frontend:

```sh
wails3 generate bindings -ts -i -clean=true
npm --prefix frontend run build
```

[`Taskfile.yml`](Taskfile.yml) also provides frontend, build, binding, and test tasks.

```text
frontend/src/       Vue interface, themes, language, and file views
frontend/bindings/  Generated Go-to-frontend bindings
frontend/tests/     Theme validation tests
core.go            Local folder operations and native dialogs
archive.go         Ordinary directory-to-ZIP creation
core_test.go       Local file and archive tests
main.go            Desktop entry point and command-line self-test
third_party/       Dependency inventory and license notices
module-sdk/        Standalone Go WASI transport adapter and tests
examples/          Demonstration module using the SDK
docs/              Integration, batch submission, releases and schema
```

Bug reports and focused pull requests are welcome. Include your operating system, reproduction steps, and relevant logs with personal information removed.

## License

Project code is licensed under the **GNU General Public License v3.0**. See [`LICENSE`](LICENSE).

Third-party components retain their own licenses. See [`NOTICE`](NOTICE) and [`third_party/`](third_party/).

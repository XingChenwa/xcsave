# xcsave

**PS5 与桌面端游戏存档管理器，支持模块化存档修改器。**

[官网](https://xcsave.fun/) · [开发者文档](docs/README.zh-CN.md) · [Windows / macOS 下载](https://github.com/XingChenwa/xcsave/releases) · [English](README.md) · [反馈问题](https://github.com/XingChenwa/xcsave/issues)

xcsave 是一款免费的 **PS5 与桌面端游戏存档管理器**，将存档浏览、存档库、备份和**针对不同游戏的存档修改器模块**整合到一个桌面工作区中。

## xcsave 是做什么的？

完整 xcsave 客户端提供以下功能：

| 功能 | 用途 |
| --- | --- |
| **PS5 存档管理** | 通过设备与存档库界面，处理受支持的 PS5 存档。 |
| **桌面端存档管理** | 浏览和管理电脑上的本地游戏存档目录及相关文件。 |
| **存档库与备份** | 整理存档集合、保留副本，并导出文件用于另行保存或分享。 |
| **模块化存档修改器** | 使用针对不同游戏的模块，查看和编辑受支持的存档数据。 |
| **主题与语言** | 自定义主题、图片、文字，选择简体中文或英文。 |

具体可用的修改功能取决于游戏、对应模块、存档格式与支持的平台。

## 本仓库公开了什么？

本仓库提供 **xcsave Public Core**：使用 **Vue 3、TypeScript、Go 和 Wails 3** 构建、可独立运行的通用开源核心。已公开源码的范围为通用桌面界面、主题和普通本地文件管理。

完整客户端的 PS5 设备流程和针对游戏的存档修改器模块不包含在此通用核心快照中。下方构建说明生成的是 **Public Core**。

当前公开源码版本为 **1.0.46-public-core.1**，对应完整客户端 **1.0.46 / 11497** 的公开核心与接口文档。完整客户端最新交付为 **1.0.47 / 11498**，本次同步其完整网页模块协议，见[安装包与 SHA-256](docs/RELEASES.zh-CN.md)。

## 模块开发者

新增独立的 [Go WASI SDK](module-sdk/) 与[备注示例](examples/portable-note/)，可将已有 `http.Handler` 接入完整客户端。支持 1.0.31 的单次协议，以及 1.0.46 的 `stdio-stream-v1` 持续运行协议。

[完整网页模块（1.0.47）](docs/EMBEDDED-WEB.zh-CN.md) · [接入流程](docs/MODULE-INTEGRATION.zh-CN.md) · [四端与持续运行](docs/PORTABLE-MODULES.zh-CN.md) · [模块清单 Schema](docs/module.schema.json)

WASI 包使用 `any / wasm32`；移动端兼容性需独立验收。上述 SDK 与 Public Core 分开使用。

## 当前开源核心可以怎么用？

你可以用它保留本地游戏存档、游戏配置文件或其他个人目录的副本。本开源版本将这些文件夹作为普通本地文件处理。

常见使用流程：

1. **选择文件夹**：选中保存本地存档或相关文件的目录。
2. **查找和查看**：搜索文件名、进入子目录，并只读预览受支持的文本文件。
3. **保留副本**：点击「备份当前文件夹」，或使用「导出文件夹 ZIP」选择归档保存位置。

不同源目录的备份分别存放，每次都会创建新的 ZIP。你还可以修改颜色、导航文字和本地背景图，让工作区符合自己的使用习惯。

## 当前开源核心功能

- 通过系统对话框选择目录，搜索文件名、浏览子目录，并在系统文件管理器中打开文件夹。
- 只读预览不超过 512 KiB 的受支持 UTF-8 文本文件。
- 按源目录分别存放 ZIP 备份，或将目录导出为新的 ZIP 文件。
- 自定义颜色、导航文字和本地 PNG、JPEG、WebP 背景，导入和导出主题 JSON。
- 即时切换简体中文、英文或跟随系统语言。
- 跟随系统外观，或手动选择浅色、深色。

## 构建与运行

需要 Go **1.26+**、Node.js **22.12+** 和 npm。Windows 运行需要 WebView2；其他桌面系统还需要 Wails 3 对应的原生构建依赖。本通用核心已在 Windows 验证原生构建与自检，macOS、Linux 原生运行尚未验证。

在 PowerShell 执行：

```powershell
git clone https://github.com/XingChenwa/xcsave.git
cd xcsave

npm --prefix frontend ci
npm --prefix frontend run build

New-Item -ItemType Directory -Force build | Out-Null
go build -tags production -trimpath -o build/xcsave-public-core.exe .

.\build\xcsave-public-core.exe
```

前端产物会嵌入桌面程序，因此需要先构建前端，再编译 Go。仓库已包含前端绑定文件。

## 浏览器演示

```sh
npm --prefix frontend ci
npm --prefix frontend run dev
```

打开 **[127.0.0.1:9250/?demo=1](http://127.0.0.1:9250/?demo=1)**。演示使用虚构文件和模拟备份、导出结果，实际操作本机目录需要运行桌面程序。

## 自定义主题

在「主题与背景」页面修改外观、导航文字和本地背景图，或导入、导出 JSON。完整 JSON 示例见 [英文 README](README.md#themes)。

| 设置 | 支持内容 |
| --- | --- |
| 外观 | `system`、`light`、`dark` |
| 颜色 | `accent`、`bg`、`surface`、`text`、`muted`、`border`，六位十六进制颜色 |
| 文字 | `files`、`themes`、`settings`、`tagline`，不超过 80 字符的纯文本 |
| 背景 | 本地 PNG、JPEG、WebP，选择图片时上限 8 MiB |
| 主题导入 | JSON 文件，上限 12 MiB |

在界面中选择背景后，图片会嵌入导出的主题数据。主题格式为 `xcsave-public-core-theme`，`version` 为 `1`，与完整客户端的主题包独立；不支持远程图片地址、脚本或任意 CSS。

## 本地数据

文件操作使用主动选择的目录。文本预览只读，备份创建新的 ZIP，不覆盖已有归档。

- 备份位于系统用户配置目录的 `xcsave-public-core/backups/folder-<id>/` 下。
- 主题和语言保存在本地 WebView 存储，背景图片嵌入本地主题数据。
- 可在启动前设置 `XCSAVE_PUBLIC_DATA_DIR`，指定本通用核心自己的数据目录。

程序不会自动连接已配置的云端服务或上传文件。官网按钮通过系统浏览器打开官网；公开服务地址见 [`frontend/src/public-config.ts`](frontend/src/public-config.ts)。

每个目录最多浏览 10,000 个条目。归档拒绝符号链接和特殊文件；如果源文件在创建 ZIP 期间变化，本次不完整归档会删除并报错。

## 开发与验证

安装依赖并构建前端后执行：

```powershell
npm --prefix frontend test
go test ./...
node scripts/source-manifest.mjs --check
.\build\xcsave-public-core.exe -version
.\build\xcsave-public-core.exe -selftest
```

修改 Go 服务的导出方法后，使用与 `go.mod` 匹配的 Wails 3 CLI 重新生成绑定，再构建前端：

```sh
wails3 generate bindings -ts -i -clean=true
npm --prefix frontend run build
```

[`Taskfile.yml`](Taskfile.yml) 也提供前端、构建、绑定和测试任务。提交问题时，请附上操作系统、复现步骤和已移除个人信息的相关日志。

## 许可

项目代码使用 **GNU GPL v3.0**，全文见 [`LICENSE`](LICENSE)。第三方组件保留各自许可，详见 [`NOTICE`](NOTICE) 与 [`third_party/`](third_party/)。

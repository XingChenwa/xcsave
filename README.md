# xcsave 客户端

xcsave 是 PlayStation / PC 游戏存档工作台。这里包含完整客户端源码：Windows/macOS 桌面端、Android/iOS 原生端，以及构建需要的共享协议、本机模块、素材、主题引擎、测试和许可证。

**下载与版本：** [GitHub Releases](https://github.com/XingChenwa/xcsave/releases) · **构建：** [GitHub Actions](https://github.com/XingChenwa/xcsave/actions) · **官网：** [xcsave.fun](https://xcsave.fun)

本仓库不包含线上服务端实现、后台、数据库、用户存档、账号会话、开发日志、私有配置或签名密钥。`modulehub` 是客户端构建所需的共享协议库，不是线上服务端。登录、社区、模块商店和存档服务继续使用原有业务 API；客户端版本检查和桌面安装包由 GitHub Releases 提供。业务模块、主题与社区存档下载要求 xcsave 登录，客户端只使用官方鉴权下载接口。

| 目录 | 内容 |
| --- | --- |
| `desktop-wails/` | Go 1.26 / Wails 3.1 桌面宿主、Vue 3 / React 19 / TypeScript 界面、PS5 与 PC 存档功能 |
| `desktop-wails/ui-core/` | Rust / WebAssembly 主题引擎，前端内附已编译主题核心 |
| `mobile-native/` | Android Kotlin、iOS SwiftUI 和独立 Go 本机库 |
| `modulehub/` | 协议类型、版本比较、下载校验、标题数据与 GitHub 更新查询 |
| `native-modules/` | 本机游戏模块、内置数据和运行接口 |
| `ui-shared/`、`examples/` | 共用界面资源与模块、主题示例 |
| `scripts/`、`.github/workflows/` | 版本、导出检查、构建与发布 |

客户端提供账号登录、工作台与存档库、模块商店、PS5 发现/配对/传输、PC 存档、主题、日志和更新。桌面模块按平台分发；移动端采用独立原生界面。详见 [桌面说明](desktop-wails/README.md) 和 [移动端说明](mobile-native/README.zh-CN.md)。

## 本地开发

安装 Go 1.26、Node.js 22、Wails CLI `v3.1.0`；平台依赖见 Wails 文档。修改 Rust 主题引擎时才需要 Rust 和 `wasm32-unknown-unknown` 目标。

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
npm --prefix desktop-wails/frontend ci
npm --prefix desktop-wails/frontend run build
cd desktop-wails
wails3 build
```

保留现有同级目录结构：Go 本地依赖使用 `../modulehub`、`../native-modules`，前端构建使用根目录 `scripts` 和 `ui-shared`。

## GitHub 构建和发布

推送 main、提交 PR 或手动运行工作流，会构建 Windows 安装器、macOS Universal ZIP/DMG、Android 开发 APK 与 iOS 模拟器包。各平台结果保存在 Actions artifacts；测试失败会阻止对应构建。

发布版本先递增一次版本清单，提交所有同步修改，再推送同名标签：

```sh
node scripts/client-version.mjs --next
node scripts/client-version.mjs --check
python3 mobile-native/ios/scripts/generate_project.py
git add .
git commit -m "Prepare next client release"
# 使用清单中的实际版本，例如 v1.0.90；已用标签和安装包不得复用。
git tag v1.0.90
git push origin main v1.0.90
```

标签必须与 `desktop-wails/beta/channel.json` 一致。Windows 的 GitHub runner 调用 `build-windows-installer.ps1 -Prepared`，不重复升版；脚本核对 Windows 版本资源、`-version`、`-selftest` 并生成 SHA-256。

Windows/macOS 都成功后，发布任务创建草稿、上传明确列出的安装包与摘要，核对 GitHub 返回的文件大小和 SHA-256，再公开 Release。已存在的 Release 不会覆盖。发布后的检查使用实际更新代码验证上一版能发现更新、本版不重复提示。

默认 Actions 仅有源码读取权限，发布 job 才有 `contents: write`。使用 GitHub 自动提供的 `GITHUB_TOKEN`，客户端不携带 GitHub token。Actions 的外部步骤固定到提交 SHA。

**平台签名：** Windows 安装器未做代码签名；macOS 使用 ad-hoc 签名且未公证。Android CI 的 APK 仅作开发验证，新环境的开发签名不能替代原有安装签名；正式包需要持有者私有签名。iOS 模拟器构建不等于真机发行，真机仍通过 Apple 签名和 App Store/TestFlight 分发。签名材料不上传源码仓库。

## 更新与隐私边界

桌面默认匿名读取本仓库 Releases，稳定通道忽略草稿和预发布版本，只接受匹配平台、大小、GitHub SHA-256 和本仓库下载路径的安装包，下载后再次校验。更新请求不添加 xcsave 登录令牌、设备标识、存档内容或本地路径。GitHub 作为网络服务仍会接收连接来源 IP 等常规请求信息。

Android/iOS 关于页提供 GitHub 版本与构建入口；iOS 安装更新仍遵循 Apple 的发行方式。历史已安装客户端仍查询旧 API，需要在原更新服务发布迁移版，才能把那些用户带到 GitHub 更新链路；本仓库不能自动修改旧客户端或原服务器。

导出客户端使用 `python3 scripts/export-client.py <新的仓库目录>`。推送前在导出的 Git 仓库运行 `python3 scripts/github-audit-client.py`，检查只针对已跟踪文件，包含 ZIP 内文件的常见凭据检查。测试中保留明确的合成账号、回环网络模拟和隐私脱敏断言；不要提交真实运行资料。自动扫描无法保证识别所有未知敏感内容，新增文件仍需审阅。

## 许可证

代码使用 [GNU GPL v3.0](LICENSE)。客户端依赖许可见 [NOTICE](NOTICE)，各模块的原始 LICENSE/NOTICE 随源码保留。

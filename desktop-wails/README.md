> 当前 GitHub 构建与更新流程见 [GitHub 客户端交付](../docs/GITHUB-CLIENT-RELEASES.zh-CN.md)。下文旧 API 上架说明仅用于迁移历史已安装客户端。

# xcsave 桌面端（Wails v3）

xcsave 桌面客户端使用 Go 1.26 + Wails v3.1.0 作为桌面宿主，前端由 Vue 3 + TypeScript（导航、工作台、外观与主题）和 React 19（存档、模块等业务页面）组成，主题引擎 `ui-core` 使用 Rust 编译为 WebAssembly。Go 模块名为 `xcsavebeta`，当前版本与构建号见 [`beta/channel.json`](beta/channel.json)。

客户端源码依赖同级目录的 `../modulehub`（共享协议与 PlayStation 标题数据）。前端 `npm run build` 的 `prebuild` 会调用仓库根目录的 `scripts/generate-game-modules.mjs`，构建前请保持该相对路径，或自行调整 `frontend/package.json`。

## 功能概览

- **账号与设置**：杂鱼账号浏览器授权登录，会话令牌由系统安全存储加密保存；设置页包含账号、外观、存储目录、存档服务、网络访问、日志与关于信息。
- **工作台与游戏库**：工作台快捷操作、游戏库、存档库、设备管理、全局搜索。
- **模块商店与模块宿主**：在线模块目录、搜索、下载、校验、安装和更新；模块审核信息、评分、作者主页、关注与反馈；支持外部模块后端进程及标准编辑器 / 内置表单 / 内嵌网页三种界面。
- **PS5 流程**：局域网发现、配对、读取控制台用户与全部游戏存档；支持全部、单个游戏或单个槽位解密范围；生成 Raw 工作区；传回上传与校验；PS5 备份管理；GarlicSaves 与 SaveNexus(CN) 存档服务授权。
- **PC 存档**：PC 存档库、搜索、备份、导出、编辑与分享。
- **主题系统**：内置主题、主题商店、主题导入/导出与本地编辑；`ui-core` 通过 WebAssembly 提供配色与校验。
- **Host Bridge**：仅监听回环地址的本机 HTTP 接口，使用随机 Bearer 令牌（保存在资料目录 `bridge.json`），供外部模块后端/界面访问上下文、工作区、打开目录、传回预览与确认、上传状态。
- **更新与日志**：通过 GitHub Releases 检查更新，支持可选/强制更新与安装包哈希校验；客户端日志可在设置中查看和导出。
- **免责声明**：首次启动需同意免责声明，记录保存在资料目录 `agreement.json`。

客户端不内置游戏模块（`modules/register.go` 为空），不包含游戏编辑引擎。外部模块以当前本机用户权限运行，尚未提供操作系统级沙箱；`desktop-wails/saveformat/gta` 仅提供 GTA VI ASAV/JSAV 本地格式转换适配。

## 目录结构

```text
desktop-wails/
├─ main.go / app.go / version.go      Wails 入口、Desktop 服务与版本信息
├─ account*.go                        账号登录、会话加密存储
├─ modulestore.go / modulecommunity.go  模块商店、社区、贡献者与支持作者链接
├─ externalmodules*.go                外部模块扫描、进程启动、环境变量与日志
├─ hostbridge.go                      Host Bridge
├─ moduleui.go / moduleeditor.go      内置表单、标准编辑器与模块 UI 会话
├─ ps5/ ps5*.go rawps5/               发现、配对、传输、Raw 工作区、上传与备份
├─ pcsaves/ pcsaves.go pceditor.go     PC 存档库、编辑与分享
├─ sfo/ savemeta/ pstitle/ saveformat/  格式解析与本地存档存储
├─ theme_archive.go / theme_store.go  主题包与主题商店
├─ frontend/
│  ├─ src/                            Vue 3 + TypeScript + React 19 源码
│  ├─ public/                         图标、头像、载具图与第三方声明
│  ├─ bindings/                       Wails 生成的 TypeScript 绑定
│  ├─ tests/                          前端 Node 测试
│  └─ package.json / vite.config.ts
├─ ui-core/                           Rust 主题引擎（WebAssembly）
├─ build/                             Wails 各平台构建配置、NSIS 安装器脚本与图标
├─ beta/channel.json                  客户端版本、产品标识与发布目录
└─ Taskfile.yml                       Wails 构建任务
```

## 构建与运行

前置条件：Windows 10/11（WebView2）、Go 1.26、Wails v3 CLI（`wails3`）、Node.js/npm；修改 `ui-core` 时需要 Rust 工具链。

```powershell
cd desktop-wails
npm --prefix frontend install
npm --prefix frontend run build
wails3 build
.\bin\xcsave.exe -version
.\bin\xcsave.exe -selftest
```

常用环境变量：

- `XCSAVE_DATA_DIR`：覆盖客户端资料目录（默认 `%APPDATA%\fun.xcsave\profile`）。
- `XCSAVE_MODULES_DIR`：覆盖外部模块扫描目录（默认资料目录下的 `modules`）。
- 默认存档备份根目录为 `%USERPROFILE%\Documents\xcsave\save`，可在「设置 → 存档与备份目录」修改。

## 测试

```powershell
cd desktop-wails
npm --prefix frontend test
go test ./... -count=1
wails3 build
.\bin\xcsave.exe -selftest
```

- 前端测试覆盖链接配置、页面渲染、模块流程、登录、PS5 工作流与主题引擎等。
- Go 测试覆盖 `xcsavebeta`、`rawps5`、`sfo`、`savemeta`、`ps5`、`pstitle`、`gamemodule`、`pcsaves`、`saveformat/gta` 等包。
- `-selftest` 在无内置模块时输出 `modules: 0` 并返回 `selftest ok`。

## 发布打包

Windows 安装包由完整工作区根目录的脚本生成（脚本同时负责版本递增、版本校验与 NSIS 打包）：

```powershell
cd ..
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows-installer.ps1
```

输出文件为 `dist/xcsave-v<version>-windows-amd64-setup.exe` 及同名 `.sha256`。安装包不包含外部模块示例；升级前请保存并关闭程序，安装器保留已有用户模块。各平台详细说明（macOS 通用包、移动端等）见完整工作区 `docs/` 目录。

## 在线地址与联系

- 官方网站与文档：`https://xcsave.fun`
- 业务 API：`https://api.xcsave.fun/v2`
- 官方 QQ 群：`752968020`（`https://qm.qq.com/q/nJ9rKw3tcW`）
- 支持作者：`https://support.q2.hk/`

## 许可证与声明

项目代码按 GNU General Public License v3.0 发布，详见仓库根目录 [`LICENSE`](../LICENSE)。第三方组件、PlayStation 标题数据、GTA VI 存档格式来源声明见 [`NOTICE`](../NOTICE)（客户端内同步副本为 `frontend/public/third-party-notices.txt`）。GTA VI 相关图片与商标归 Rockstar Games / Take-Two Interactive 所有，本项目与其无隶属或背书关系。

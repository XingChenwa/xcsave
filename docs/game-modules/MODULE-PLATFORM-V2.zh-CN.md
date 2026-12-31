# 模块平台协议 v2：无模块宿主 + 可下载多语言模块

> 本文保留早期平台设计。beta.23 已实现独立模块在线分发、审核、内嵌网页与内置表单。开发时请以[当前接入指南](MODULE-INTEGRATION-GUIDE.zh-CN.md)和[表单协议](NATIVE-FORM.zh-CN.md)为准。

## 1. 目标形态

- 基础安装包只包含宿主平台，不内置任何游戏引擎、资产或存档格式代码；无游戏模块时宿主仍可配对、下载/解密全部存档、在 Raw 工作区外部修改并重新加密传回（已实现）。
- 用户按需下载模块。未安装模块时没有结构化编辑能力；安装某个游戏模块后，对应游戏才会获得完整的导入、视图/表单、编辑与回传能力。
- 模块可自带任意语言的后端（sidecar，例如 Python/Rust/C#/Go 编译的 exe）以及可选的 HTML/CSS/JS 界面。
- 模块由开发者登记、发布到 GitHub 等来源；官方索引由维护者审核并标记“已验证”，用户也可以从自定义来源/本地安装未验证模块。
- GTA6 编辑器以外部模块接入，游戏编辑界面与编辑引擎独立交付。旧的 `handoff/gta6-python` 迁移交接已废弃。

## 2. 宿主与模块的职责边界

| 能力 | 宿主平台 | 模块 |
|---|---|---|
| PS5 配对、连接、读取目录、下载/上传 | ✅ | ❌ |
| 解密/加密任务、账号、密钥、传输协议 | ✅ | ❌ |
| 从 `param.sfo` 读取标题/`TITLE_ID`/`ACCOUNT_ID` 等通用元数据 | ✅ | ❌ |
| 模块目录、下载、安装、更新、卸载、信任标记 | ✅ | ❌ |
| 窗口/导航/游戏库/存档库/编辑器外壳/主题 | ✅ | ❌ |
| 模块 HTML 视图容器与桥接 | ✅ | 提供 HTML/CSS/JS 与握手 |
| 解密后存档的 hex/格式解析、字段语义、校验与修复 | ❌ | ✅ |
| 游戏专属 PS5 格式适配（导入包、上传工作区、回传校验） | ❌ | ✅ |
| 视图/表单/动作定义与业务交互 | 提供通用渲染器和 HTML 容器 | ✅ |
| 直接控制 PS5 设备/传输/账号/密钥，或修改宿主 UI、绕过平台导出 | ❌ | ❌ |

宿主可以解析 `param.sfo` 的通用 PS5 元数据字段用于标题/ID 识别与账号匹配；**游戏自己的存档格式与校验规则仍只在模块里**。

**模块范围说明**：游戏编辑模块负责**存档编辑功能**（存档解析/编辑引擎、编辑 UI 与数据）；PS5 配对、账号登录、下载/解密/上传、备份和更新由宿主负责，模块通过工作区/Bridge 消费宿主给的已解密存档。宿主 Raw 工作区/Bridge 已实现（见对接文档）。各模块自带组件的来源与许可见相应模块的声明。

## 3. 无模块基础能力（Raw 模式）

未安装任何模块时，宿主仍然可用：

1. PS5 配对、设备管理、账号/设置、模块目录。
2. **下载页列出主机全部存档**：显示用户、存档路径、大小、下载前可见的 `TITLE_ID`（标题名在未解密时只作可选展示，不保证准确）。
3. 下载并解密所选存档镜像；解密后由宿主解析 `sce_sys/param.sfo`，得到权威的 `TITLE`、`TITLE_ID`、`SAVEDATA_DIRECTORY`、`ACCOUNT_ID` 等元数据，并显示识别结果。
4. **路由模块**：若已安装模块声明/匹配该 `TITLE_ID`，将其交给模块的 `ps5_build_import_pack` 进入模块工作流；否则保留原始解密文件供用户使用，并提示可从模块目录安装对应模块。
5. **Raw 外部编辑**：用户可以在宿主给出的解密工作目录中直接修改文件（类似 GarlicTransfer 的工作方式），也可以使用自己的脚本/hex 编辑器。
6. **Raw 传回**：宿主对比修改后的文件与原始备份，按变更镜像组装上传工作区，使用通用 `ACCOUNT_ID` 调用 GarlicSaves 加密并传回 PS5。Raw 模式**不做游戏格式校验**，只保证路径/大小/ZIP/传输层面的安全；用户的改动是否符合游戏格式由用户自己负责。Raw 模式下不需要 `PS5SaveAdapter`。

已安装匹配模块时，走模块的结构化流程：模块 `ps5_build_import_pack` 构建可编辑包 → 编辑器（通用视图或模块 HTML）→ `export_slot`/`export_whole` → 差异检测 → 模块 `ps5_build_upload_workspace` → 加密 → 模块 `ps5_verify_upload_roundtrip` → 上传。Raw 下载的文件仍可作为用户自行处理的后备，不强制删除。

## 4. 模块包格式

可下载模块是一个 zip 包（建议 Windows x64 单独打包，后续可多平台）：

```text
gta6-1.0.0-win64.zip
├─ module.json
├─ bin/                        # sidecar 模块：任意语言的可执行文件/运行时（见 entry.type=sidecar）
│  └─ gta6-engine.exe
├─ web/                        # 可选：模块自带 HTML/CSS/JS 界面（web 模块必填）
│  ├─ index.html
│  └─ ...
├─ assets/                     # 封面、图标、游戏数据表、图片等
├─ runtime/                    # 可选：模块自带运行时；不依赖用户预装环境
├─ README.md / LICENSE
└─ SHA256SUMS.txt              # 可选，索引还会记录包哈希
```

安装后由宿主放到用户模块目录（例如 `%APPDATA%\fun.xcsave\profile\modules\<id>\<version>\`），模块安装目录只读；运行时数据写入宿主提供的模块数据目录。

## 5. `module.json`（apiVersion 2）

在现有 manifest 字段基础上扩展：

```json
{
  "schemaVersion": 1,
  "apiVersion": 2,
  "minHostVersion": "0.8.0",
  "id": "gta6",
  "version": "1.0.0",
  "name": { "zh": "Grand Theft Auto VI", "en": "Grand Theft Auto VI" },
  "shortName": "GTA VI",
  "subtitle": { "zh": "PS5 · 存档编辑", "en": "PS5 · save editing" },
  "description": { "zh": "...", "en": "..." },
  "platforms": ["ps5"],
  "titleIds": ["PPSA01547", "PPSA38500", "PPSA29660"],
  "saveExtensions": ["zip", "jsav", "dat"],
  "categoryCount": 52,
  "entry": {
    "type": "sidecar",
    "command": "bin/gta6-engine.exe",
    "args": []
  },
  "ui": {
    "type": "html",
    "entry": "web/index.html",
    "sections": ["overview"]
  },
  "capabilities": ["ps5.save_adapter", "web.ui"],
  "assets": { "cover": "assets/cover.png", "icon": "assets/icon.png" }
}
```

- `entry.type`：v2 设计支持 `"sidecar"`（必须带 `command`，相对模块目录；`args` 可选；任意语言、可自带运行时/原生可执行文件）和 `"web"`（HTML/CSS/JS + 可选 WASM/Pyodide 等，在沙箱 WebView 中运行，无原生进程）。**不设语言/实现形式白名单**：开发者可以自带 Python 打包运行时、Go/Rust/C# 编译的 sidecar，或纯 Web/WASM/Python-in-WASM 实现；是否可上架由官方审核决定。曾尝试的 `"webapp"` 本地 Web 服务入口与运行时应要求删除，新模块 UI/后端承载方案待定；v2 宿主不再加载编译进宿主进程的 Go 模块。
- 模块实现由开发者自己决定：后端/编辑引擎/内部 API 归模块，宿主只负责启动/托管、数据交接（解密存档进、编辑结果出）与 PS5 加解密/传输；不要求模块改成固定 `open/view/apply` 协议。
- `apiVersion`：模块协议版本，当前为 `2`；`minHostVersion` 用于阻止旧宿主安装不兼容模块。
- `titleIds`：可选，用于模块目录展示/匹配提示；最终路由以宿主从 `param.sfo` 检测到的 `TITLE_ID` 为准。
- `ui`：可选。未提供时使用平台通用视图渲染 `view` 返回值；提供 HTML 时，指定入口和可由 HTML 接管的 section 列表。
- `capabilities`：帮助宿主判断是否调用 PS5 适配、HTML 视图等能力；调用失败时宿主可回退 raw 模式。
- `entry.command`（sidecar）由宿主以子进程方式启动，工作目录为模块目录；模块应自包含所需运行时，不应要求用户另行安装运行时（审核可要求提供源码/构建说明/哈希）。`web` 模块由宿主在沙箱中加载，不启动原生进程。
- 任何实现形式都必须实现同一套模块协议（见下节）：sidecar 使用 JSON Lines；web 模块通过 bridge 暴露等价方法；HTML 界面可选（两种 entry 都可以配合 `ui` 使用，或只返回通用 `ViewDef`）。
- 模块界面由宿主内置浏览器或表单承载。模块后端是单独的本机进程，暂无进程沙箱。

## 6. Sidecar 协议

### 6.1 进程与传输

- 宿主为每个模块按需启动一个 sidecar 进程；一个模块可有多个并发请求，但同一时刻宿主可按顺序串行化调用。
- stdin/stdout：UTF-8 JSON Lines；每行一个消息，stdout 只能输出协议消息，日志写 stderr。
- 启动后先调用 `initialize`；成功后才调用其他方法。宿主关闭/切换/崩溃时终止进程；sidecar 异常退出时宿主标记模块不可用并可重启。
- 请求：

```json
{"id": 7, "method": "view", "params": {"slot": "SARC0000", "section": "overview", "query": {}}}
```

- 成功响应：`{"id": 7, "ok": true, "result": {...}}`
- 失败响应：`{"id": 7, "ok": false, "error": {"code": "layout_changed", "message": "奖励拾取记录缺失", "detail": ""}}`；错误码沿用现有引擎语义（如 `bad_request`、`invalid_save_json`、`layout_changed`、`invalid_zip`），`message` 用于 UI 提示。
- 默认请求超时 30s（可配置）；`apply` 必须是原子的，任一操作失败时工作副本不变。
- 模块只能读写宿主在参数中提供的路径：模块安装目录（只读）、模块数据目录、下载/导入/导出工作区路径；不得访问配对密钥、PS5 会话、账号凭据、其它模块目录或逃逸工作区。

### 6.2 通用方法

| method | params | result |
|---|---|---|
| `initialize` | `{apiVersion, hostVersion, moduleId, moduleDir, dataDir, locale, theme}` | `{capabilities, moduleVersion}` |
| `open` | `{path}` | `OpenResult`（见 `types.ts`：path/name/slots/groups/sections/pendingSections） |
| `sections` | `{}` | `SectionsResult`（打开前静态分类；可选） |
| `view` | `{slot, section, query}` | 平台 `ViewDef` JSON（rows/tools/total/…）；或 HTML 模式下由模块决定 |
| `apply` | `{slot, operations}` | 与现有 `Apply` 相同的 `{ok, ...}` 结构；错误时返回 error |
| `undo` / `redo` | `{slot}` | 同 apply 成功结构；无历史时遵循现有语义 |
| `export_slot` | `{slot, target}` | `{path, bytes}` |
| `export_whole` | `{packPath, target}` | `{ok: true}`（整包导出，PS5 传回用） |
| `validate_pack` | `{path}` | `{ok: true}` 或 error |
| `close` | `{}` | `{ok: true}` |
| `invoke` | `{method, params}` | 模块自定义方法（供 HTML 桥或平台扩展使用；不得绕过上述安全边界） |

`open`/`view`/`apply`/`export_slot` 的结构继续兼容现有 `desktop-wails/frontend/src/types.ts` 的 `ViewDef`、`ActionDef`、`SlotDef` 等，以便平台通用渲染器直接展示。

### 6.3 PS5 适配方法

只有实现了 `ps5.save_adapter` 的模块才会收到这些调用；请求/结果字段与现有 `gamemodule.PS5SaveAdapter` 对齐：

| method | params | result |
|---|---|---|
| `ps5_build_import_pack` | `{batchPath, outputPath, sourceNames, originalNames}` | `{skippedSaves, notice}` |
| `ps5_build_upload_workspace` | `{editedPackPath, outputPath, prefix, leaf, expectedAccount}` | `{path, account, sha256, storyFiles}` |
| `ps5_verify_upload_roundtrip` | `{workspacePath, returnedZipPath, leaf}` | `{ok: true}` |

语义：

- `ps5_build_import_pack`：把宿主解密批次转为模块可编辑包；模块可自行跳过/转换/保留文件，并通过 `notice` 返回提示。GTA6 模块会跳过 ASAV、保留 JSAV/`chives.dat`/`param.sfo`。
- `ps5_build_upload_workspace`：从编辑后的包中提取单个变更镜像到 GarlicSaves 加密服务工作区，校验/提取账号并返回（`expectedAccount` 为下载记录账号；不匹配应报错）。
- `ps5_verify_upload_roundtrip`：对重新解密回来的镜像做模块自己的完整校验（GTA6 的 ASAV/JSAV/chives/SFO 身份/keystone 规则等）。

## 7. HTML 视图与桥接

模块可以在 `web/` 下自带完整 HTML/CSS/JS 页面；宿主在**模块内容区的沙箱 iframe/WebView** 中加载入口页面，外层导航/窗口/设备/账号仍由宿主控制。

- 推荐沙箱：独立 origin/自定义协议、禁止 `allow-same-origin`/`allow-top-navigation`/弹窗和设备访问；允许脚本、表单和模块自身资源；默认 CSP 限制为模块包内资源，禁止直接访问 PS5/账号/宿主接口。
- 宿主向页面发送 `xcsave:init`（context：`moduleId`、`version`、`locale`、`theme`、`slot`、`section`、`capabilities`）和后续 context/theme 更新。
- 页面向宿主发 `xcsave:request`：`{id, method, params}`；宿主只接受白名单方法：
  - `context.get`：当前槽位/分类/主题/语言；
  - `view.get`：请求 sidecar 的 `view`；
  - `action.apply`：提交编辑操作（仍走模块 `apply` 与平台原子/草稿流程）；
  - `history.undo` / `history.redo`；
  - `export.slot`：触发平台导出流程（需要平台确认/文件对话框时由平台完成）；
  - `module.invoke`：调用模块 sidecar 的 `invoke` 自定义方法；
  - `ui.notify`：显示平台提示。
- 宿主返回 `xcsave:response`（`id`、`ok`、`result`/`error`）。模块不得绕过桥直接调用 PS5/账号/传输 API；文件对话框、路径选择由平台提供。
- 视觉上可通过 CSS 变量/主题 token 注入与宿主一致的颜色/字体；HTML 能自由设计表单、布局、卡片和交互。没有 HTML 的 section 继续使用平台通用 `ViewDef` 渲染。
- `entry.type: "web"` 的模块通过同一套 `xcsave:request` 方法名暴露与 sidecar 等价的 `open`/`view`/`apply`/`undo`/`redo`/`export_slot`/`export_whole`/`validate_pack`/`ps5_*` 方法（`module.invoke` 可承载自定义扩展）；宿主可在隐藏 WebView 中运行它们，PS5 导入/上传不要求用户先打开模块页面。`entry.type: "sidecar"` 可继续用 HTML 页面做 UI，页面经宿主 bridge 转发到 sidecar。

## 8. 创意工坊、发布、安装与信任

目标体验类似 **Steam 创意工坊**：发现 → 订阅 → 自动更新 → 创作者发布/更新 → 审核与社区反馈。v1 用 GitHub 作为工坊后端，宿主内提供工坊页面。

### 8.1 工坊体验（宿主内）

- **工坊首页**：推荐/已验证、全部模块、已安装、有更新；按游戏/平台/标签搜索筛选；卡片显示封面、名称、作者、版本、已验证/未验证。
- **模块详情**：截图、简介、作者、版本/更新日志、体积、标签、兼容的宿主版本、下载/订阅状态、验证状态、举报入口；后续可加评分/评论/合集。
- **订阅/安装**：一键订阅并下载；支持取消订阅、启用/禁用、卸载、版本回退；自动检查更新与可选的自动更新；离线保留已安装版本。
- **与游戏联动**：未安装模块时也能逛工坊；PS5 解密后由 `param.sfo` 识别出 `TITLE_ID`，找到对应模块可一键安装；未安装时走 Raw 模式。
- **开发者发布**：发布模块 zip 到 GitHub Release，并在工坊索引仓库提交/更新条目（含 `id`、版本、`apiVersion`、`minHostVersion`、下载地址、SHA256、作者、截图、标签、更新日志、源码/构建说明等）；可由 GitHub Actions 做自动校验，再由维护者审核。后续可做上传后台上传/预览。
- **v1 后端**：GitHub 索引仓库 + Releases（不先养独立服务器）；评分、评论、订阅数、合集、举报后台等社区功能放 v2，或后续接账号服务/独立后端。

### 8.2 官方审核与信任分级

1. **官方工坊（已验证）**
   - 上架前由维护者审核并标记 `verified`；索引与包哈希由官方工坊维护。
   - 审核不限制实现语言/形态：HTML/JS/WASM、Python（打包运行时或 Pyodide）、Go/Rust/C#/C++ 原生 sidecar 都可以，前提是遵守协议并通过审核。**实现形式由开发者决定，能否上架由审核决定。**
   - 审核覆盖：发布者身份与来源、包结构/`module.json`/API 版本、SHA256、恶意代码与静态/动态扫描、网络/设备/文件访问行为、协议合规（原子 apply、错误语义、PS5 适配）、资产/许可证、测试与回归、更新日志；重大更新重新审核或自动校验 + 抽查。
- 官方模块可包含原生可执行文件，但宿主只能提示“原生模块”并依赖审核/哈希/签名；官方验证不等于沙箱隔离。发现问题可下架/撤销版本。模块默认不访问 PS5/GarlicSaves；若确需额外网络/本地权限，必须在权限/审核中单独声明。
2. **未验证 / 非官方模块**
   - 开发者可以在自己的客户端/自定义工坊源/本地 zip 使用、测试和分发，不经过官方审核；宿主显示**“未验证/非官方”**警示。
   - 未验证的原生可执行模块需要用户明确确认风险后才允许运行；不参与官方自动更新与官方推荐；沙箱型 Web/WASM 模块在安全性上更受推荐。
   - 官方工坊是否额外开放“未验证社区投稿区”可后续决定；默认官方索引只收录已审核条目。

### 8.3 安装机制

- 下载到暂存目录 → 校验 SHA256/包结构/`module.json`/`apiVersion`/`minHostVersion` → 原子移动到模块目录 → 刷新模块列表与前端生成目录；失败不影响旧版本。
- 安装包只装宿主；GTA6 不再随宿主发布，而是作为第一个官方已验证模块发布到工坊。
- 模块本地安装、在线工坊索引/下载/自动更新/签名均待实现（首期 WebApp 运行时与「模块」页已删除）。
- 模块数据目录与安装目录分离；卸载默认保留用户模块数据，用户可选择清理。
- 后续可加代码签名、官方构建流水线、包差异/增量更新。

## 9. 模块边界（允许与禁止）

**允许**：开发者自由选择实现形式与技术栈——HTML/CSS/JS/WASM、Python 脚本/打包运行时/Pyodide、Go/Rust/C#/C++ 原生 sidecar、或其它自包含方案；自带 UI/声明式 `ViewDef`、自有存档格式解析与 hex 编辑、自有 PS5 字节适配、资产、模块数据目录、通过官方或自定义来源发布。

**禁止**：直接访问 PS5 配对/DT/传输/账号/GarlicSaves 密钥或接口；绕过平台直接调用加密服务；读写授权路径之外的宿主/用户文件；修改宿主窗口/导航/其它模块/索引状态；自动后台常驻或自启动；在官方工坊冒充已验证/官方模块；未声明的外部运行时/网络依赖；在模块中植入恶意代码或窃取数据。

宿主在能力范围内强制隔离：Web 模块的 sandbox/CSP/白名单 bridge、sidecar 的路径白名单、不向模块提供密钥；但**原生 sidecar 无法被宿主完全沙箱化**，其安全主要依赖官方审核、发布者身份、哈希/签名与用户信任分级。未验证原生模块必须显式警示/确认。

## 10. 迁移与验收

1. 宿主已支持 Raw 模式、工作区、Host Bridge、内嵌网页、内置表单、模块审核与安装。签名和进程沙箱待实现。
2. 不迁移 PS5/账号/下载/传回/更新等；通过宿主工作区/交接接口收发数据。内置 GTA6 已按要求删除，无需再等待替换。
3. 验收至少覆盖：裸宿主安装/配对/raw 下载解密/外部修改/raw 传回；创意工坊浏览/订阅/安装/更新/卸载/验证标记；工作区交接流程；外部编辑器接入与编辑/回传；卸载模块后回到 raw 模式；未验证模块警示。

## 11. 当前实现与后续待定

- 2026-12-16 首期 WebApp 模块运行时、`examples/web-modules` 示例/模板、「模块」页与 `WEBAPP-MODULES.zh-CN.md` 已按要求删除；随后内置 GTA6 Go 模块（`modules/gta6/`）及 GTA6 专用测试也被删除，宿主当前为无内置模块状态、`modules/register.go` 为空。之后新增了 Raw 流程（`rawworkspace.go`/`rawps5/`/`sfo/`）、Host Bridge（`hostbridge.go`）、外部模块宿主（`externalmodules.go`）与示例 `examples/external-module-demo`。当前接入说明见 [`MODULE-INTEGRATION-GUIDE.zh-CN.md`](MODULE-INTEGRATION-GUIDE.zh-CN.md)。
- Raw 模式“外部修改后传回”的目录/差异交互细节（原备份与可编辑工作区如何呈现、是否允许选择任意文件夹）在宿主实现时确定。
- 创意工坊 v1 使用 GitHub 索引 + Releases；评分/评论/合集/举报后台和订阅同步后续接入账号/后端。
- 原生模块审核清单、代码签名、更新审核强度、未验证原生模块的默认门禁后续敲定。
- 待做：宿主内嵌 UI 容器（可选）、工坊/安装/签名、旧模块路径清理；外部编辑器接入。

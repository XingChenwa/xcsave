# xcsave 游戏模块接入指南（v0.1 草案）

> 2026-12-16 更新：**本文档描述的是 GTA6 内置时期的 v0.1 Go 模块契约，作为历史参考保留；其中 `modules/gta6/`、参考模块、52 分类引擎等均已按要求删除，不再存在于当前仓库。**
>
> 当前宿主状态、模块接入方式、PS5/工作区交接与后续步骤请看 [`MODULE-INTEGRATION-GUIDE.zh-CN.md`](MODULE-INTEGRATION-GUIDE.zh-CN.md)；平台方向见 [`MODULE-PLATFORM-V2.zh-CN.md`](MODULE-PLATFORM-V2.zh-CN.md)。

> 面向想为 xcsave 增加新游戏支持的开发者。v0.1 的 Go 模块契约（`gamemodule/`）仍保留，但 GTA6 参考模块已删除；最小骨架见 [`TEMPLATE.md`](TEMPLATE.md)，当前接入说明见 [`MODULE-INTEGRATION-GUIDE.zh-CN.md`](MODULE-INTEGRATION-GUIDE.zh-CN.md)。

## 1. 为什么需要游戏模块接口

xcsave 正在从「GTA6 PS5 存档编辑器」变成「多游戏、多平台的本地存档工作台」：

- 应用壳负责：工作台、游戏库、存档库、设备/配对、账号、更新、主题与全局搜索。
- 平台设备层负责：PS5 / Xbox / PC 的设备发现、配对、读取、下载、传回和校验。PS5 的配对流程对所有 PS5 游戏通用，只实现一次。
- 游戏模块负责：识别该游戏的存档，解析槽位与数据，提供分类/视图，校验并应用修改，导出存档。

因此，游戏模块不直接修改应用导航，也不默认提供自定义 React/Vue 页面。模块输出数据与**视图描述符**，由统一编辑器渲染。这样贡献者只需要懂游戏存档格式，界面、主题、错误提示、撤销与保存全部的行为保持一致；审核也更容易。

平台分区固定为三个，manifest 中使用对应的小写 id：

| 界面分区 | id | 状态 |
|---|---|---|
| PS5区 | `ps5` | 已接入 GTA VI；PS5 配对与传输能力继续完善 |
| Xbox区 | `xbox` | 分区已预留；等待第一个 Xbox 模块和对应设备服务 |
| PC区 | `pc` | 分区已预留；本地存档类模块可先接入 |

没有模块的平台区显示空态和「查看接入文档」入口；模块接入后自动出现在对应分区。

## 2. 一个模块应该放在哪里

v0.1 约定模块随仓库编译进应用，不要求运行时热加载。GTA VI 参考模块的实际目录：

```text
desktop-wails/modules/
  gta6/
    module.json          # 元数据：展示、平台、Title ID、槽位规则、资产
    module.go            # 实现 GameModule 及可选能力；持有 Go 引擎与会话
    README.md            # 参考实现说明
    assets/              # 封面/图标 + 引擎数据（game_data、engine_extras、editor_art 等）
    engine/              # 纯 Go 存档引擎（全部 52 个分类）
    testdata/            # 脱敏测试夹具（原 test/fixtures）
    module_test.go
  your-game/
    ...
```

模块把自己的依赖、资产和测试放在自己的目录里。应用壳不会 import 某个游戏的内部实现，只通过注册表拿到 `GameModule`。宿主通过 `gamemodule` 的可选接口（`SaveMatcher`、`SectionProvider`、`WholePackExporter`、`PackValidator`）与模块协作，不检查游戏名。v0.1 的 `entry.type` 只有 `go`；未来如果需要跨语言 sidecar，将复用同一份 manifest 和视图模型，但现在不要为运行时下载/安装模块预留界面假设。

接口类型与内存注册表位于 [`desktop-wails/gamemodule`](../../desktop-wails/gamemodule/)（`types.go` / `registry.go`）。模块清单在 [`desktop-wails/modules/register.go`](../../desktop-wails/modules/register.go) 中注册；`Desktop` 的打开、视图、应用、撤销/重做和导出通过活动模块路由，`Desktop.GameModules()` 返回注册清单。**前端模块目录由 `scripts/generate-game-modules.mjs` 从各模块的 `module.json` 与 `assets` 生成**（`frontend/src/game-modules/generated/`），不再手写 GTA VI 封面、名称或分类数；`npm run build` 会自动刷新。

当前仍为单模块静态选择：`SaveMatcher` 按扩展名/文件头声明可打开的存档，宿主按注册顺序选择第一个匹配的模块；尚未实现运行时安装、远程下载模块或跨模块同名存档的自动探测。GTA VI 的 52 个分类全部由模块内的 Go `engine/` 实现（旧 Dart sidecar 已于 2026-12-16 退役并从仓库/安装包删除），宿主不感知其内部结构。

## 3. `module.json`

```json
{
  "schemaVersion": 1,
  "id": "gta6",
  "name": {
    "zh": "Grand Theft Auto VI",
    "en": "Grand Theft Auto VI"
  },
  "platforms": ["ps5"],
  "version": "1.0.0",
  "apiVersion": 1,
  "minHostVersion": "0.8.0",
  "entry": { "type": "go" },
  "capabilities": ["view", "edit", "export", "undo", "redo", "ps5-import", "ps5-upload"],
  "saveExtensions": ["zip", "jsav"],
  "titleIds": ["PPSA01547", "PPSA38500", "PPSA29660"],
  "categoryCount": 52,
  "docs": "modules/your-game/README.md",
  "artMode": "logo",
  "assets": {
    "cover": "assets/cover.png",
    "icon": "assets/icon.png"
  },
  "slotPattern": "^(SARC\\d{4}|memory\\.dat)$",
  "slotLabels": {
    "memory.dat": { "zh": "自动保存", "en": "Autosave" }
  },
  "autosaveSlots": ["memory.dat"],
  "authors": ["Your Name"],
  "license": "MIT"
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `schemaVersion` | 是 | manifest 结构版本，当前为 `1` |
| `id` | 是 | 小写字母、数字、`.`、`_`、`-`；全局唯一，例如 `gta6`、`your-game` |
| `name` | 是 | 展示名；`{ "zh": "...", "en": "..." }` |
| `platforms` | 是 | 非空数组，值来自 `ps5` / `xbox` / `pc`；一个模块可支持多个平台 |
| `version` | 是 | 模块自身版本，语义化版本 |
| `apiVersion` | 是 | 模块接口版本；当前为 `1`，不兼容变更才递增 |
| `minHostVersion` | 否 | 最低宿主版本；宿主不满足时显示模块不兼容，而不是崩溃 |
| `entry` | 是 | v0.1 只接受 `{ "type": "go" }`；sidecar 类型留给后续 |
| `default` | 否 | 启动/未打开存档时默认选中的模块；建议只在一个模块上设为 `true` |
| `capabilities` | 否 | `view` / `edit` / `export` / `undo` / `redo`；只读模块可以省略 `edit` |
| `saveExtensions` | 否 | 用于宿主文件选择的扩展名，例如 `zip`、`jsav`、`sav` |
| `titleIds` | 否 | 平台游戏 ID（PS5 为 PPSA/CUSA），用于自动匹配存档与设备读取。PS5 读取会使用当前活动模块的 `titleIds` 过滤存档；不支持 PS5 或未配置 `titleIds` 的模块会在读取启动前报错 |
| `categoryCount` | 否 | 未打开存档时显示的编辑分类数量（例如 GTA VI 为 52） |
| `docs` | 否 | 模块说明文档路径（相对于项目根） |
| `artMode` | 否 | 卡片美术模式：`logo` 或 `photo` |
| `assets` | 否 | 相对于模块目录的封面/图标；cover 建议 16:10，图标为方形 |
| `slotPattern` | 否 | 槽位文件名正则；PS5 备份扫描、上传差异/预览用它在镜像内识别槽位文件，替代宿主硬编码的游戏槽位名 |
| `slotLabels` | 否 | 槽位显示名映射（如 `"memory.dat": {"zh": "自动保存", "en": "Autosave"}`），用于编辑器、备份列表与上传预览 |
| `autosaveSlots` | 否 | 自动保存槽文件名列表；用于清理 SFO 进度前缀、前端「只修改了自动保存」提示 |
| `authors` / `license` | 否 | 开源贡献信息 |

机器可读的 JSON Schema 在 [`module.schema.json`](module.schema.json)。贡献时请先在 PR 前用编辑器或 CLI 校验。

## 4. Go 接口（目标契约）

接口沿用当前 `Desktop` 服务的核心语义（打开 → 视图 → 批量应用 → 撤销/重做 → 导出），但把「某款游戏的内容」从宿主中拆出来。下面是接口形状；具体 `ViewDef` 等 DTO 与 `desktop-wails/frontend/src/types.ts` 保持同一套 JSON 字段。

```go
// Package gamemodule 定义宿主与游戏模块之间的稳定边界（v0.1 目标）。
// 返回值最终都会以 JSON 交给前端，因此字段名与现有 view DTO 保持一致。
package gamemodule

type Platform string

const (
    PlatformPS5  Platform = "ps5"
    PlatformXbox Platform = "xbox"
    PlatformPC   Platform = "pc"
)

type Manifest struct {
    SchemaVersion   int        `json:"schemaVersion"`
    ID              string     `json:"id"`
    Name            Localized  `json:"name"`
    Platforms       []Platform `json:"platforms"`
    Version         string     `json:"version"`
    APIVersion      int        `json:"apiVersion"`
    MinHostVersion  string     `json:"minHostVersion,omitempty"`
    Entry           Entry      `json:"entry"`
    Capabilities    []string   `json:"capabilities,omitempty"`
    SaveExtensions  []string   `json:"saveExtensions,omitempty"`
    TitleIDs        []string   `json:"titleIds,omitempty"`
    Assets          Assets     `json:"assets,omitempty"`
}

type GameModule interface {
    // Manifest 在应用启动时读取，用于游戏库、平台分区和兼容性检查。
    Manifest() Manifest

    // OpenPath 打开一个存档/工作区，返回槽位、分组和分类元数据。
    // 宿主负责文件选择；模块不要弹自己的文件对话框。
    OpenPath(path string) (OpenResult, error)

    // View 返回某个分类的视图。query 当前支持 q / category / offset / all。
    // 返回值必须兼容前端 ViewDef：rows / tools / total / search / categories 等。
    View(slot, section string, query map[string]string) (map[string]any, error)

    // Apply 原子地应用一批操作。任一操作校验失败时，整个批次不得改变工作副本。
    // operation 由 action、slot、body 字段和表单字段组成。
    Apply(slot string, operations []map[string]any) (map[string]any, error)

    // Undo / Redo 操作内存中的工作副本，不写回原文件。
    Undo(slot string) (map[string]any, error)
    Redo(slot string) (map[string]any, error)

    // ExportSlot 把当前槽位写到 target，成功时返回文件路径与字节数。
    // 默认文件名使用槽位原文件名（memory.dat / SARCxxxx）。
    ExportSlot(slot, target string) (ExportResult, error)

    // Close 释放模块持有的会话；宿主切换存档或退出时调用。
    Close() error
}
```

实现注意事项：

- **不要自己实现文件对话框、配对、下载、传回或账号逻辑。** 这些是宿主与平台设备服务的职责。
- **不要把游戏专属代码放回宿主。** GTA VI 的引擎、引擎数据资产、封面、槽位命名规则、测试夹具，以及 PS5 存档的字节格式（JSAV/ASAV、`chives.dat`、`param.sfo`、SLAYER 包装、上传工作区与回传校验）都在 `modules/gta6/`；宿主只通过 `module.json` 与 `gamemodule` 接口认识它。PS5 平台层只保留通用能力：设备传输、镜像下载/上传、GarlicSaves 加解密任务、镜像记录与文件安全校验。槽位识别使用 `slotPattern`，槽位显示使用 `slotLabels`。
- **可选能力按需实现。** `SaveMatcher` 让宿主按格式选择模块；`SectionProvider` 提供打开前的分类；`WholePackExporter` 为 PS5 传回导出整包；`PackValidator` 在导入包落盘前校验；`PS5SaveAdapter` 由模块负责游戏专属的 PS5 字节处理：把解密批次转成可编辑包、从编辑后的包生成上传工作区（并返回存档账号）、以及对 GarlicSaves 重新解密回来的镜像做回传校验。接口定义见 [`gamemodule/types.go`](../../desktop-wails/gamemodule/types.go)，GTA VI 示例见 [`modules/gta6/module.go`](../../desktop-wails/modules/gta6/module.go) 与 [`modules/gta6/ps5format/`](../../desktop-wails/modules/gta6/ps5format/)。
- **PS5 模块契约（当前）**：解密批次/导入包仍采用 `image-NNN/<原镜像 leaf>/<相对路径>` 的通用目录布局，宿主据此做镜像级差异比较、加密镜像落盘和上传清单；模块的 `BuildImportPack` 可以自由决定保留/跳过/转换哪些文件（gta6 跳过 ASAV、保留 chives/SFO 与 JSAV 槽位），`BuildUploadWorkspace` 和 `VerifyUploadRoundTrip` 决定工作区内容、账号提取和回传校验规则。演示之外的新游戏若使用完全不同的容器结构，可扩展现有 PS5 适配能力，而不是往宿主写游戏格式代码。
- **避免在 `View` 中修改状态。** 视图应当可重复调用（分页、搜索、切换分类时会被反复请求）。
- **批量应用是原子的。** 「保存全部」会把跨分类、跨槽位的待保存操作一次交给 `Apply`；失败时前端不应看到半保存状态。
- **撤销与重做是工作副本历史。** GTA VI Go 引擎已提供 Undo/Redo；模块不负责决定 UI 的「待保存」状态，宿主/前端负责草稿。
- **OpenPath 可以返回全部分组与分类**，不要依赖一个全局的 52 分类列表；每个模块的分类集合独立。
- 为了兼容现有前端，模块返回的 JSON 使用与 `desktop-wails/frontend/src/types.ts` 一致的键名。新增可选键可以向后兼容；删除或改语义要提升 `apiVersion`。

当前 `Desktop` 服务保留 `OpenSave` / `OpenPath` / `View` / `Apply` / `Undo` / `ExportSave` / `ExportSaveTo` 等前端绑定，内部通过注册表路由到活动模块；模块化是内部路由变化，不是前端协议变化。参考 [`app.go`](../../desktop-wails/app.go)、[`hostmodules.go`](../../desktop-wails/hostmodules.go) 与 [`modules/register.go`](../../desktop-wails/modules/register.go)。

## 5. 视图与操作描述

编辑器是**通用渲染器**，模块不输出 JSX。一个分类返回一个 `ViewDef`，字段同 `desktop-wails/frontend/src/types.ts`：

```json
{
  "rows": [
    {
      "title": { "zh": "Lucia", "en": "Lucia" },
      "subtitle": { "zh": "生命值 82 / 100", "en": "Health 82 / 100" },
      "actions": [
        {
          "action": "condition_health",
          "label": { "zh": "修改生命值", "en": "Edit health" },
          "fields": [
            {
              "key": "value",
              "label": { "zh": "生命值", "en": "Health" },
              "value": 82,
              "type": "int",
              "min": 0,
              "max": 100
            }
          ],
          "body": { "character": "Lucia" }
        }
      ]
    }
  ],
  "tools": [
    {
      "action": "condition_health",
      "label": { "zh": "治疗队伍", "en": "Heal team" },
      "fields": [],
      "body": { "character": "all" }
    }
  ],
  "total": 1,
  "search": true
}
```

- `rows[].actions` 与 `tools[]` 中的 `action` 是动作 id；`fields` 决定对话框里的输入控件；`body` 是默认参数；
- 表单提交时，宿主把 `action`、`slot`、`body` 和表单字段合并成一个 operation 交给 `Apply`；
- `field.type` 沿用现有 `bool` / `int` / `number` / `text` 等类型；数值字段用 `min` / `max`；
- 可选的 `npcLook` / `playerModel` / `visual` 字段决定头像或封面展示，不是必须；
- 本地化使用 `string` 或 `{ zh, en }`。不要只在模块里硬编码中文；
- 错误返回使用宿主可显示的错误对象/错误文本，不要通过修改视图来传递「保存成功」；宿主会在成功后刷新视图和槽位状态。

如果现有视图描述无法表达某个新游戏的需求，应先在 issue 里说明，扩展通用渲染器并补前端测试，而不是在模块里放一段自定义页面脚本。

## 6. 平台分区与设备能力

平台分区是应用层的展示/归档规则，不代表模块必须自己生成平台按钮：

- 游戏库按 manifest.platforms 把模块分到 `PS5区` / `Xbox区` / `PC区`；没有模块时显示空态。
- `PS5` 设备服务负责发现主机、配对、设备名/IP、配对状态、下载与传回；模块只处理下载到本机的存档内容。因此新增一个 PS5 游戏模块不会增加一套配对/传输流程。PS5 备份槽位识别/显示名读取模块的 `slotPattern`/`slotLabels`/`autosaveSlots`；导入包由模块的 `PackValidator` 校验；传回整包由 `WholePackExporter` 导出。
- PC 模块可以从本地存档目录/文件导入；Xbox 模块需要对应设备能力，当前先预留接口和平台区。
- 如果某个模块需要平台专属操作（例如「读取 PS5 远端存档」），应由宿主平台服务暴露统一入口，再把下载后的本地工作副本交给模块打开；模块不要直接启动自己的配对流程。

平台区名称与 id 的对应关系必须固定，manifest 里的 `platforms` 是唯一来源。UI 里禁止把 GTA VI 写死为应用标题或默认游戏。

## 7. 贡献流程

1. **先开 issue**：说明想接入的游戏、平台、存档格式、样本结构和可用性；不要在 issue/PR 里附带含个人账号信息的真实存档。
2. **Fork 并新增模块目录**：从模板开始，填写 `module.json`、`module.go`、缩略图/封面（确认你有使用权或原创）和 `testdata/`。
3. **实现接口并补测试**：至少覆盖打开、一个只读视图、一个编辑操作、批量失败不改变状态、撤销/重做、导出后重新打开。
4. **验证与截图**：在本地 Wails 应用中走通「游戏库 → 游戏工作区 → 编辑器 → 保存全部 → 导出」；附上浅色界面截图或录屏，不需要改应用全局样式。
5. **提交 PR**：PR 描述包含平台、Title ID、测试存档来源、已知限制（不支持的槽位/动作）、接口版本和检查清单。静态检查与 `go test ./...` 必须通过。
6. **评审与合并**：接口/视图结构变更先评审再实现；新平台区由维护者确认导航和空态；发布说明里列出新增游戏与已知限制。

维护者目前维护 GTA VI 参考模块（PS5，完整编辑器，`desktop-wails/modules/gta6/`）与最小骨架模板（[`TEMPLATE.md`](TEMPLATE.md)）；后续会再补一个最小的只读/单分类示例模块，方便新贡献者复制。

### 不要提交的东西

- 真实 PSN 账号、邮箱、设备序列号、Token、用户 ID；
- 受版权保护且未授权的封面图、字体、游戏文件；
- 未经脱敏的日志、存档备份或截图；
- 运行时下载/自动更新的可执行文件（v0.1 不支持运行时安装模块）。

## 8. 版本、兼容与安全

- `schemaVersion` 描述 manifest 结构，`apiVersion` 描述接口/视图语义；不兼容变更才能递增 `apiVersion`。
- 宿主遇到未知 `apiVersion` 或低于 `minHostVersion` 的模块时，应当跳过该模块并在游戏库显示不兼容提示，而不是让应用启动失败。
- 模块与宿主在同一进程、同一用户权限下运行；v0.1 只接受随仓库源码审核、随应用编译的模块。评审重点是解析边界、越界写、无限循环和外部命令调用。
- 未来如果需要独立安装的第三方模块，优先在子进程/受限权限下运行，并通过 host 提供的 RPC 访问文件；不要把任意模块代码直接注入前端页面。
- 运行时数据只保存在本机；任何遥测、联网上传或崩溃上报都需要单独的用户授权，默认关闭。

## 9. 与当前代码的对应关系

- 现有视图/操作的 TypeScript 类型：`desktop-wails/frontend/src/types.ts`
- 现有 `Desktop` 服务方法：`desktop-wails/app.go`
- 模块契约与注册表：`desktop-wails/gamemodule/`、`desktop-wails/modules/register.go`
- GTA VI 参考模块：`desktop-wails/modules/gta6/`（`module.json`、`module.go`、`engine/`、`assets/`、`testdata/`、`README.md`）
- 前端模块目录生成：`scripts/generate-game-modules.mjs` → `desktop-wails/frontend/src/game-modules/generated/`
- 引擎迁移与 52 分类现状：`docs/GO-ENGINE-MIGRATION.zh-CN.md`
- 目前对「其他 PS5 游戏」的通用文件替换流程（不是本模块接口）：`docs/OTHER-GAME-SAVES.zh-CN.md`
- 设计中的平台分区、`module.json` 文案与空态：Figma `Untitled (Copy)` 的 `01 · Core Screens` 与 `04 · Devices & Pairing`

## 10. 实现顺序（建议）

1. ~~在 Wails 后端增加模块注册表，把 GTA6 引擎适配成第一个 `GameModule`~~（已完成，并进一步把引擎/资产/测试迁入 `modules/gta6/`）。
2. ~~补 `Redo` 与批量 `Apply` 原子性测试，接入草稿 + 保存全部 + 撤销/重做~~（已完成）。
3. ~~把游戏库、GTA VI 工作区和平台分区接到注册表~~（已完成；前端模块目录由 `module.json` 生成，GTA6 元数据/封面已移出前端内核）。
4. **下一步**：接入第一个非 GTA VI 的只读模块作为校验样例；为运行时 sidecar 模块定义同一套 `PS5SaveAdapter` 协议（见下）。
5. 开放文档与 issue 模板，让社区按本文接入模块；可复用 [`TEMPLATE.md`](TEMPLATE.md) 与 `modules/gta6/`。

## 11. 尚未确定的问题

- v0.1 是否坚持「只能随仓库编译」直到有完整的签名/权限模型？当前仍是；`modules/register.go` 显式注册。
- 模块是否需要声明自己的独立图标集，还是先只复用宿主图标 + 封面？当前建议先复用宿主图标。
- 跨平台同名游戏（例如 GTA6 未来出现在 Xbox）是同一模块的多平台实例，还是按平台拆模块？当前 manifest 允许一个模块声明多个平台，但需要游戏库用实例区分，尚未定稿。
- 模块注册表目前采用静态 Go 注册（`modules/register.go`）；前端目录通过构建脚本从 manifest 生成。运行时安装/热加载留待后续安全模型。
- PS5 的 JSAV/ASAV/`chives.dat`/`param.sfo`/SLAYER 细节已全部下沉到 GTA VI 模块的 `PS5SaveAdapter`；宿主只保留通用的 ZIP/镜像布局、slotPattern 差异比较和加解密任务调度。若新游戏的 PS5 存档不是「每镜像一个 ZIP 包裹文件树」的结构，需要扩展平台镜像模型或为模块提供新的上传编排钩子。
- 运行时 `entry.type: "sidecar"`（Python/Rust/C# 等）尚未实现；实现时需把 `open/view/apply/export` 以及 `PS5SaveAdapter` 的三步能力一并纳入 sidecar JSON 行协议。

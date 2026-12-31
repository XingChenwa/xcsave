# GTA VI 标准编辑器模块（Go）

**1.1.0 已适配 xcsave 0.1.20 的标准编辑器 v2。** 请先阅读 [新版说明](README-V2.zh-CN.md)。新版按分类分页、提供原引擎动作及目录和文件选择，不再用下文 v1 的全量字段预算或裁剪规则。以下字段列表与 4096 字段预算仅描述旧版静态适配器。

原 `modules/gta6` Go 模块的**标准编辑器（`ui: "editor"` / API 2）**版本：保留原 Go 引擎（全部 52 个分类的解析与写操作）与 PS5 格式代码，新增一层本机 HTTP 服务，按 xcsave 标准编辑器协议输出 `categories` / `fields` / `values`，并把保存请求映射回 Go 引擎动作，直接写回 PS5 工作区里的原镜像文件。

- 不依赖 Python / Dart / 外部进程，单个 Go 可执行文件 `bin/gta6-editor.exe`
- 支持 JSAV（GarlicSaves，原样写回）与 ASAV（MoonStudio，按同槽原文件模板重新封装）
- 只读加载工作区：`GET /xcsave/editor` 不创建、不修改任何文件
- 写入前复核工作区清单、同槽 `sce_sys/param.sfo` 与原文件 SHA-256，发现外部修改返回 `409`

## 目录结构

```text
gta6-go-module/
├─ module.json          # API 2 标准编辑器清单（ui: editor, workspaceMode: required）
├─ bin/gta6-editor.exe  # 编译好的本机服务（监听 127.0.0.1:XCSAVE_PORT）
├─ main.go              # HTTP 服务、鉴权、GET/POST /xcsave/editor、保存与回滚
├─ workspace.go         # 读取 workspace.json / 镜像目录 / SFO，识别 JSAV 与 ASAV
├─ doc.go               # 把 Go 引擎视图映射为标准编辑器 categories/fields/values
├─ types.go             # 协议文档结构
├─ editor_test.go       # JSAV / ASAV / 错误处理端到端测试
├─ engine/              # 原 Go 引擎（全部 52 个分类；新增 OpenBytes、NewShared）
├─ ps5format/           # 原 PS5 格式代码（ASAV / SLAYER / LZ4 / SFO 等）
├─ assets/              # 引擎数据（game_data / 引擎扩展 / 目录表 / 封面 / 图标）
├─ testdata/            # 标准编辑器测试夹具（脱敏）；engine/testdata 仅保留在完整源码目录
├─ build.ps1            # 重新编译并更新 bin/gta6-editor.exe
└─ LICENSE              # GPL-3.0
```

> 发布 ZIP 包含 `bin/gta6-editor.exe`、`assets/`、全部 Go 源码与 `testdata/`。`go test ./engine` 的黄金测试还需要完整参考目录中的 `engine/testdata/`（未打入模块包，避免携带真实存档派生数据）。

## 安装与运行

把整个目录（或发布 ZIP）放到 xcsave 的模块目录，模块清单路径为 `模块目录/gta6-standard-editor/module.json`。宿主启动时按清单执行：

```text
bin/gta6-editor.exe --port {port}
```

服务读取宿主环境变量：

| 变量 | 用途 |
| --- | --- |
| `XCSAVE_PORT` | 监听端口（`--port` 优先），只绑定 `127.0.0.1` |
| `XCSAVE_MODULE_TOKEN` | 校验 `Authorization: Bearer <token>`，失败返回 401 |
| `XCSAVE_WORKSPACE_PATH` | 工作区根目录（包含 `workspace.json` 与 `image-NNN/<leaf>/`） |
| `XCSAVE_WORKSPACE_ID` | 工作区 ID，用于与 `workspace.json` 的 `id` 及 POST 的 `workspaceId` 比对 |
| `XCSAVE_MODULE_DIR` | 模块目录；缺省时按可执行文件位置寻找 `assets/game_data.json.gz` |

## 协议实现

- `GET /xcsave/editor`：返回完整文档 `{schemaVersion:1, title, description, categories, values}`（HTTP 200）。首次读取约 5–7 秒（加载 16 个镜像并构建全部字段），之后直接返回缓存文档（约 10–30 ms）。严格只读，不写文件。
- `POST /xcsave/editor`：请求 `{workspaceId, values}`，单次请求上限 1 MiB。
  1. 校验 `workspaceId == XCSAVE_WORKSPACE_ID`；校验字段集合与 GET 完全一致。
  2. 校验每个字段的类型、范围、`maxLength`、`options` 与只读项。
  3. 只对发生变化的字段生成 Go 引擎操作；若没有变化返回 200 与「没有需要保存的修改」。
  4. 复核 `workspace.json`、同槽 `sce_sys/param.sfo`、原文件 SHA-256（外部改动返回 409）。
  5. 在对应槽位的 Go 引擎上执行操作；任一失败从磁盘重新加载并返回 400 与具体原因。
  6. JSAV 直接写回；ASAV 用同槽原文件作为模板 `ps5format.EncodeStory` 重新封装并回读校验。
  7. 写入临时文件、回读校验后原子替换原文件；写入失败恢复原字节。
  8. 只重建发生修改的槽位字段（按文件哈希缓存未改动槽位），返回与 GET 相同结构的新文档与 `message`。
- GET 探测到没有可用存档时仍返回 200 的只读状态文档（分类「无法编辑」）并写明原因，例如缺少 `sce_sys/param.sfo`、无支持的 Title ID、文件头未知、ASAV 校验失败等；此时 POST 返回 400。

## 工作区与格式处理

1. 读取 `XCSAVE_WORKSPACE_PATH/workspace.json`，核对 `id` 与 `XCSAVE_WORKSPACE_ID`。
2. 按 `images[].titleId` 过滤支持的 ID（`PPSA01547` / `PPSA38500` / `PPSA29660`）；校验 `prefix`（`image-NNN`）与 `leaf`，目录不得越出工作区根目录。
3. 每个使用的镜像必须有非空且路径正常的 `sce_sys/param.sfo`；缺失时跳过该镜像并在文档说明中列出。
4. 在镜像目录内递归查找（跳过 `sce_sys`、符号链接）文件名匹配 `SARC####` 或 `memory.dat` 的文件，读取前 4 字节：
   - `JSAV`：校验后交给 Go 引擎；
   - `ASAV`：`ps5format.Decode` 解出内部 JSAV 并在内存中打开，同时保留原始 ASAV 字节作为模板；
   - 其他：跳过并在文档说明中列出。
5. 一个镜像含多条进度时，每个文件都是独立槽位（`memory.dat` 显示为「自动保存」，`SARC####` 显示为对应编号）；同名槽位追加镜像前缀区分。每个槽位对应独立的 Go 引擎实例（共享只读 `Data`）。

## 标准编辑字段

每个存档槽位生成 10 个分类（随存档实际内容裁剪），字段 id 以槽位哈希前缀保证全局唯一：

| 分类 | 分组 | 字段 | 对应 Go 引擎动作 |
| --- | --- | --- | --- |
| 概览 | 概览 | 存档文件 / 格式（JSAV 或 ASAV）/ 大小 / 进度（来自 SFO `SUBTITLE`），只读 | — |
| 金钱 | 角色 | 各钱包、活期、储蓄等账户金额；DaCity 硬币 | `money_set` / `quantity` |
| 当前角色 | 角色 | Lucia / Jason 下拉选择 | `active` |
| 角色状态 | 角色 | 生命、护甲、关系、犯罪档案、各项上限与能力等级（按角色） | `condition` |
| 位置与时间 | 世界 | X / Y / Z 坐标；游戏时间（`YYYY-MM-DD HH:MM`） | `position` / `clock` |
| 弹药 | 战斗 | 当前角色持有的各类弹药数量（0 至上限） | `combat_ammo_set` |
| 车辆车牌 | 载具 | 停在车库车位中的车辆车牌（仅包含可写回的车辆） | `garage_plate` |
| 口袋物品 | 物品 | 两位角色当前持有（数量 > 0）的口袋物品数量 | `item_give_to` |
| 工具 | 物品 | 两位角色当前持有的工具数量 | `item_give_to` |
| 藏身处物品 | 物品 | 各 Safehouse 当前持有的储物数量 | `item_give_to` |

说明与限制：

- 只读预览和旧视图中的其他分类（解锁、统计、短信、银行流水、任务、奖杯、武器目录/配件、车辆改装、车库产权等）不生成标准编辑字段；原 Go 引擎的 52 个分类视图与写操作仍完整保留在 `engine/` 中，后续可按同样方式继续扩展 `doc.go`。
- 物品与车牌字段只列出当前可安全写回的项目：物品数量仅显示数量 > 0 的容器（`item_give_to` 的最小值为 1，无法通过标准编辑设为 0）；车牌只包含停在车位上的车辆（引擎拒绝对个人存放中车辆改车牌）。
- 车辆车牌写回时引擎会规范化空格（例如 `XCS AVE` 回读为 `XCS  AVE`）；返回文档始终是写入后重新读取的真实值。
- 默认预算：最多 4096 个字段、响应不超过约 1 MB；超出时按分类优先级（概览 > 金钱 > 状态 > 角色 > 位置 > 弹药 > 车辆 > 口袋 > 工具 > 藏身处）裁剪末尾字段并移除空分类。16 槽位真实 PS5 工作区实测约 1400 字段、约 250 KB。

## 构建与测试

```powershell
cd gta6-go-module
go build -trimpath -ldflags "-s -w" -o build\gta6-editor.exe .
Copy-Item build\gta6-editor.exe bin\gta6-editor.exe -Force

go test . -run StandardEditor -v        # 标准编辑器端到端测试
go test .                               # 标准编辑器 + JSAV/ASAV/状态文档测试
go test ./ps5format                     # PS5 格式测试
go test ./engine                        # 原 Go 引擎黄金测试（较慢）
```

`editor_test.go` 覆盖：

- JSAV 工作区：只读 GET 不修改工作区、鉴权 401、错误 workspaceId / 缺字段 / 只读字段 / 范围校验 400、无变化保存、修改写回 JSAV、新服务重读一致、外部修改 409
- ASAV 工作区：GET 识别为 ASAV 且不落盘临时文件、修改后重新封装为 ASAV、内部 JSAV 解码值正确、新服务重读一致
- 缺少工作区与缺少 `sce_sys/param.sfo`：返回 200 只读状态文档并说明原因，POST 返回 400

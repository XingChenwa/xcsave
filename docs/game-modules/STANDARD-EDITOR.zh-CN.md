# 标准编辑器

**0.1.20 新增 [标准编辑器 v2](STANDARD-EDITOR-V2.zh-CN.md)**：分类懒加载、真正的服务端分页、通用动作按钮、参数、远程目录和文件选择，并支持保存后直接传回 PS5。23,760 项统计等大型数据请使用 v2。本文下面的 4096 字段和 1 MiB 限制只适用于 v1 静态字段协议。

适合有多个分类、存档槽和快捷操作的编辑器。从 **0.1.0** 起，模块可以只提供 JSON。xcsave 负责左侧分类、中央编辑区、右侧修改清单和工具栏。存档解析、校验和实际写入由模块完成。

编辑器直接显示在客户端主工作区。切换到存档库、设置等页面会保留当前草稿、撤销记录和分类，可从「正在编辑」标签返回；停止编辑器或退出应用时检查未保存修改。模块无需为此更改协议或自己实现窗口。

[下载完整 Python 示例](https://xcsave.fun/docs/standard-editor-demo.zip)

**单槽适配**　从 [PS5 完整工作区](HOST-BRIDGE.zh-CN.md) 逐个读取镜像，再把解析出的游戏进度映射到编辑器的槽位。单槽解密也可能包含多条进度。只为支持的进度生成可写字段，用稳定的槽位标识保存到对应文件。

**多种文件格式**　模块后端为每个槽位保留原文件路径和格式。批量保存前，逐项确认能按原格式写回。某个槽位缺少解析器时，说明原因并保留其他可读槽位。[查看格式识别与写回示例](HOST-BRIDGE.zh-CN.md#ps5-format-check)

## 1. 从示例开始

安装 Python 3，把示例 ZIP 拖入「模块管理」，检查后确认安装。在「游戏库 → 独立工具」刷新，启动「标准编辑器示例」。示例提供两个模拟存档槽，保存到模块数据目录，不依赖游戏文件或 PS5。

| 操作 | 预期结果 |
| --- | --- |
| 在存档 A 的角色资料中点击「套用进阶预设」 | 等级变为 30，难度变为进阶，右栏出现两项修改 |
| 撤销，再重做 | 一次撤销整个预设，重做恢复两项修改 |
| 切换到存档 B，在显示设置把界面缩放改成 1.25 | 修改清单保留 A 的两项，同时列出 B 的一项 |
| 点击右栏的修改条目 | 跳转到对应存档槽和分类 |
| 保存全部，停止并重新启动 | 两个槽位都显示新值 |

## 2. 声明入口

以下是可以配合示例 server.py 使用的完整 module.json。发布自己的模块时，请换成独立的 id、名称、作者和目标平台。

```json
{
  "schemaVersion": 1,
  "apiVersion": 2,
  "id": "standard-editor-demo",
  "name": "标准编辑器示例",
  "version": "1.0.0",
  "minHostVersion": "0.1.0",
  "authors": [{"name": "xcsave 示例维护者"}],
  "language": "Python",
  "platforms": ["pc", "ps5"],
  "ui": "editor",
  "workspaceMode": "none",
  "capabilities": ["edit", "inspect"],
  "entry": {
    "type": "external",
    "command": "python",
    "args": ["server.py"],
    "url": "http://127.0.0.1:{port}/",
    "openMode": "embedded"
  }
}
```

后端监听 `127.0.0.1` 的 `XCSAVE_PORT` 端口。宿主在入口路径后追加 `/xcsave/editor`，例如入口路径为 `/api/` 时，实际请求路径为 `/api/xcsave/editor`。不接受远程地址或重定向。

每次请求必须校验 `Authorization: Bearer <XCSAVE_MODULE_TOKEN>`，认证失败返回 401。该令牌仅在本次启动期间有效，和 Host Bridge 令牌用途不同。请求和成功响应均为 UTF-8 JSON，单次最多 1 MiB。

## 3. 提供分类、字段与快捷操作

`GET /xcsave/editor` 返回 HTTP 200 和完整文档。启动探测、打开编辑器和保存前的校验都会读取此接口，不要在 GET 时写入文件。

```json
{
  "schemaVersion": 1,
  "title": "旅行手记",
  "description": "编辑角色资料后保存。",
  "categories": [{
    "id": "a.profile",
    "slot": "存档 A",
    "group": "角色",
    "name": "角色资料",
    "icon": "person",
    "fields": [
      {"id":"a.name","label":"昵称","type":"text","required":true},
      {"id":"a.level","label":"等级","type":"integer","min":1,"max":100},
      {"id":"a.tips","label":"显示提示","type":"boolean"}
    ],
    "actions": [
      {"label":"恢复初始设置","set":{"a.level":1,"a.tips":true}}
    ]
  }],
  "values": {"a.name":"小满","a.level":8,"a.tips":false}
}
```

| 字段 | 约定 |
| --- | --- |
| title、description | 标题必填，说明可选。文字按纯文本显示 |
| categories | 1 至 512 个分类，按数组顺序显示，每个分类至少一个字段 |
| id、name | 分类标识和显示名称必填。分类标识全局唯一 |
| slot、group | 相同 slot 的分类属于同一存档槽，相同 group 的分类归为一组。省略时使用默认存档和默认分组 |
| icon | 可用 dashboard、person、favorite、style、map、inventory、storage 等，未知图标使用默认样式 |
| fields | 只放在分类内部。所有分类总计不超过 4096 个字段，当前分类每页显示 64 个字段，整个响应仍受 1 MiB 上限约束，字段 id 在所有槽位中唯一。建议加槽位前缀 |
| actions | 每个分类最多 12 个操作。label 为按钮名，set 只包含本分类的可写字段和非空值，不执行代码 |
| values | 所有槽位的当前值，键为字段 id。只读值也放在这里 |

分类和字段的 id 均以英文字母开头，可包含字母、数字、点、下划线、短横线，长度不超过 64。控件支持 `text`、`integer`、`number`、`boolean` 和 `select`。必填、只读、范围、选项和提示规则见[内置表单控件说明](NATIVE-FORM.zh-CN.md)。

### 行布局、字段分组与跨槽修改

在分类上声明 `layout` 为 `rows`（默认，左侧说明、右侧控件）或 `cards`（并排卡片）。`description` 可以覆盖当前分类的说明。字段的 `section` 在相邻同组字段前显示小标题。全局 Ctrl K 搜索分类，Ctrl F 搜索当前分类的字段、提示和分组。可以仅看修改、还原单项或还原整个分类。Ctrl Z 撤销、Ctrl Y 或 Ctrl Shift Z 重做、Ctrl S 保存。

下表中的控件同时支持内置表单。保留原字段类型，用 `control` 选择控件。

| 字段设置 | 作用和约束 |
| --- | --- |
| `control: slider` | integer 或 number，必须提供 min 与 max 且前者更小。输入框可填写精确值 |
| `step`、`unit` | 数值正步长，以 min 或 0 为起点，integer 的步长必须为整数。unit 是显示单位 |
| `control: segments` | select，提供 1 至 8 个选项 |
| `control: textarea` | text，多行输入。maxLength 可限定字符数，文本上限为 65536 字节 |
| `syncKey` | 标准编辑器专用。相同键在每个槽位中只能出现一次，必须可写，类型、范围、步长、必填、选项、长度和单位必须一致 |

可在两个分类中分别放置以下字段，分类的 slot 分别填「存档 A」和「存档 B」。字段 id 始终全局唯一。

```json
[
  {"id":"a.level","label":"等级","type":"integer","section":"成长","control":"slider","min":1,"max":100,"unit":"级","syncKey":"level"},
  {"id":"b.level","label":"等级","type":"integer","section":"成长","control":"slider","min":1,"max":100,"unit":"级","syncKey":"level"}
]
```

点击「应用到其他 1 个槽位」才会复制当前值。空值或校验未通过时不可批量应用。一次跨槽复制算一步撤销，保存前可在右栏检查修改。已有表单可以点击「使用标准编辑器」切换，section 对应左侧分类，保存仍走原表单接口。网页模块要使用此界面需要实现下述协议，HTML 不会自动转换。

### 分组、概览与联动

分类的 `summary` 接受本分类中最多 8 个不重复的字段 ID。宿主显示实时概览，点击可定位到当前字段。`layout` 可用 `rows`、`cards` 或 `table`。表格会显示原值，分类每页显示 64 项。把 `section` 写成「显示/大小」「显示/提示」可以生成可展开的层级筛选。

| 声明 | 用途 |
| --- | --- |
| `control: search` | 在 select 中按标签或值筛选 |
| `control: images` | select 图片选项，options 中可提供 image。只接收内嵌的 PNG、JPEG 或 WebP data URL，每项最多 128 KiB，整个响应仍受宿主大小限制 |
| `control: multiselect` | type 为 text，提供 options，不设 maxLength。值是 JSON 字符串，内容为不重复的选项值数组。没有选项时传 `"[]"` |
| `visibleWhen`、`enabledWhen` | 引用其他字段，将其当前值与 equals 比较，分别控制显示和可编辑状态。条件失效时，相关草稿会恢复到上次保存的值，可一起撤销 |
| `actions[].confirm` | 点击自定义操作时先显示确认文字，通过后才批量写入草稿 |

以下是一个分类，配套的 values 中设置 `{"tips":true,"range":"[\"map\"]"}`。

```json
{
  "id":"display","name":"显示设置","layout":"table","summary":["tips","range"],
  "fields":[
    {"id":"tips","label":"提示开关","type":"boolean","section":"显示/基础"},
    {"id":"range","type":"text","label":"提示范围","section":"显示/提示","control":"multiselect",
     "visibleWhen":{"field":"tips","equals":true},
     "options":[{"label":"地图","value":"map"},{"label":"背包","value":"bag"}]}
  ],
  "actions":[{"label":"打开提示","confirm":"打开提示并只显示地图？","set":{"tips":true,"range":"[\"map\"]"}}]
}
```

## 4. 保存、导出和传回

切换分类或槽位不会写文件。草稿支持最多 60 步撤销，批量预设算一步。点击「保存全部」后宿主重新读取并检查字段，再向 `POST /xcsave/editor` 提交所有槽位的值。

```json
{
  "workspaceId": "",
  "values": {"a.name":"小满","a.level":1,"a.tips":true}
}
```

1. 校验 workspaceId 和启动时的 `XCSAVE_WORKSPACE_ID` 一致。未关联工作区时均为空字符串。
2. 在后端校验完整字段集合、只读项、取值、存档版本和业务约束。工作区如已被外部修改，建议拒绝覆盖并返回 409。
3. 写入成功后返回 HTTP 200 和与 GET 相同结构的完整新文档，可加 `"message":"修改已保存"`。保存成功清空撤销记录。失败返回 4xx 或 5xx 和 `{"error":"具体原因"}`，用户可修正草稿后重试。
4. 「导出字段」只另存包含 moduleId 和 values 的 JSON 快照，包含未保存草稿，不会触发 POST。需要游戏格式文件时由模块在保存接口中生成。
5. 有关联工作区且草稿已保存时，可点「传回 PS5」。宿主显示变更和目标设备，用户确认后才开始传回。示例没有关联真实存档，不显示此入口。

## 5. 改成自己的编辑器

保留示例的鉴权和 HTTP 处理，将 `load_values` 换成自己的解析器，将 `save_values` 换成编码和写入逻辑。把 workspaceMode 改为 required，增加真实的 titleIds，使用宿主传入的工作区路径。不要改动原始备份和 workspace.json。完成测试后按[开发与上架指南](developer-guide.md)打包、托管和投稿。

## 版本历史

绑定到存档库工作区后，模块启动前和表单保存前会检查工作副本并留存快照。保存后文件有变化时，会记录文件差异和标准字段变化。独立工具只写入自己数据目录的内容不会进入存档历史。网页模块的进程退出时宿主会检查工作区变化，网页内部的各次保存无法单独记录。恢复生成独立备份，不会自动传回主机。

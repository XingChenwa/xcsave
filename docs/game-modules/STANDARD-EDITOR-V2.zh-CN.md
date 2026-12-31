# 标准编辑器 v2：分页、动作与文件选择

从 **xcsave 0.1.20 / 0120** 起可用。清单保持 `"ui":"editor"`，并设置 `"minHostVersion":"0.1.20"`。这里的 `schemaVersion:2` 是编辑器响应版本，**module.json 的 schemaVersion 仍为 1**。

v1 适合小型静态字段表；v2 适合大型库存、统计、短信、车辆目录，以及补满、解锁、添加等后端动作。**v2 没有全会话 4096 字段限制，不要求一次返回全部分类的数据。** 不要把全部数据库展开成字段，也不要裁掉超限项目。

[下载可运行的分页示例](https://xcsave.fun/docs/paged-editor-demo.zip)：23,760 项模拟统计、批量修改、远程选项、撤销重做及保存。需要 Python 3，数据只保存在模块自己的目录。

## 显示位置与职责

只有 `editor` 模式进入客户端主工作区，使用宿主的三栏界面、存档槽选择、分类、搜索和分页。`form` 模式使用独立的内置表单视窗；`web` 模式继续在内置浏览器显示作者网页。模块不能打开外部浏览器。收起或切换页面保留运行中的模块和草稿，停止或退出前检查未保存修改。

宿主负责界面、参数控件、文件选择和 PS5 传输；模块负责游戏数据、动作语义、格式解析、校验、保存和编码。GTA VI 的 JSAV/ASAV 只是该游戏的格式，不是所有模块的数据标准。

## 认证、入口和版本

宿主在入口路径后追加 `/xcsave/editor`，所有下列路径均相对于这个地址。只监听 `127.0.0.1` 和分配的端口，所有请求校验：

```http
Authorization: Bearer <XCSAVE_MODULE_TOKEN>
X-XCSAVE-Editor-Protocol: 2
Content-Type: application/json
```

不要把令牌放入 URL、网页、日志或示例常量。模块仍可返回 schemaVersion=1 使用静态字段协议。返回 v2 后，本次会话保持同一协议。接口不允许重定向，JSON 不允许尾随第二个对象。读取接口必须没有写入副作用。

| 接口 | 方法 | 用途 |
| --- | --- | --- |
| 根目录 | GET | 分类元数据和当前状态，不返回全量数据 |
| `/page` | GET | 当前分类的一页数据、动作与筛选条件 |
| `/options` | POST | 动作参数的远程目录选项 |
| `/action` | POST | 调用声明的模块动作，暂存到工作副本 |
| `/history` | POST | 模块维护的撤销 / 重做 |
| `/save` | POST | 将全部暂存修改保存到工作区文件 |

`GET /page` 使用 `categoryId`、`offset`、`limit`、`q`、`filter`、`params` 查询参数。`params` 是 JSON 编码的字符串字典，可传车辆标识、详情路径等；不得使用 `_` 开头的内部键或覆盖 offset、limit、q、category、filter、categoryId。

## 分类目录和状态

根目录响应示例：

```json
{
  "schemaVersion":2,
  "title":"我的存档编辑器",
  "description":"选择分类查看和编辑",
  "state":{"revision":"1","dirty":false,"changeCount":0,"undoCount":0,"redoCount":0},
  "categories":[
    {"id":"slotA.stats","slot":"手动存档 A","group":"高级","name":"全部统计"},
    {"id":"slotA.vehicles","slot":"手动存档 A","group":"载具","name":"车辆管理"}
  ]
}
```

`revision` 是模块维护的不透明版本字符串。每次成功改变数据、撤销、重做或保存后更换；纯读取不改变。所有写请求携带当前 revision 和 workspaceId。过期版本返回 HTTP 409，并且不执行任何修改。`dirty` 必须反映内存内容是否与已保存文件一致，`changeCount` 表示模块定义的待保存数量。

分类 id 和字段、动作、数据行的 id 均以英文字母开头，只包含字母、数字、点、下划线、短横线，最多 64 字符。分类 id 在目录内唯一；行 id 在当前页唯一；动作 id 在所属行或工具栏中唯一。显示名称可以使用中文。

## 按页返回数据

`GET /page?categoryId=slotA.stats&offset=23720&limit=40&q=`：

```json
{
  "categoryId":"slotA.stats","offset":23720,"limit":40,"total":23760,
  "state":{"revision":"1","dirty":false,"changeCount":0,"undoCount":0,"redoCount":0},
  "rows":[
    {"id":"stat23721","title":"统计项 23721","description":"当前值：12",
     "actions":[
       {"id":"edit","label":"修改数值","mutates":true,
        "fields":[{"id":"value","label":"数值","type":"integer","min":0,"max":1000000}],
        "values":{"value":12}}
     ]}
  ],
  "actions":[{"id":"refill","label":"补满弹药","confirm":"补满当前槽的已有弹药？","mutates":true,"fields":[],"values":{}}],
  "filters":[{"value":"player","label":"角色"}],
  "note":"只有这一页的数据经过传输，其余数据由模块按需查询。"
}
```

`total` 是经过搜索和筛选后的总行数，不是当前页行数。模块在数据源上先搜索、筛选，再分页；不能只搜索当前页。返回的 offset 与请求一致，limit 为本页容量，末页可少于 limit。`rows` 的 `properties` 可补充 `[{"label":"版本","value":"3"}]`，全部按纯文本显示。

`actions` 放分类的工具按钮；每行也可提供动作。按钮不再受预设 `set` 限制，可以由模块完成批量操作、增删记录和格式转换。动作可选 `disabled` 说明不可用的原因，不要提供点下去才发现未实现的按钮。

## 参数与远程目录

普通参数沿用 v1 的 text、integer、number、boolean、select 类型及范围、多行文本等控件。`values` 给出每个参数的初值，执行时只提交本动作的参数，不提交其他页面的字段。

```json
{
  "id":"addVehicle","label":"添加车辆","mutates":true,
  "fields":[
    {"id":"model","label":"车型","type":"select","picker":"catalog"},
    {"id":"plate","label":"车牌","type":"text","maxLength":8}
  ],
  "values":{"model":"opaque-model-id","plate":""}
}
```

`picker:"catalog"` 不需要携带全部 options。宿主通过 `/options` 发送当前动作调用信息，并附加 `fieldId`、`search`、`offset`，返回：

```json
{"options":[{"value":"opaque-model-id","label":"某个车型"}],"offset":0,"total":23760}
```

每次最多返回 100 个选项，搜索针对完整目录；option.value 必须是字符串。超过 JavaScript 安全整数范围的 ID 不要作为 JSON number 传递，可用字符串或模块维护的不透明索引，执行时由模块恢复原始类型。

文件参数使用 text 类型及 `picker:"file"`、`picker:"directory"` 或 `picker:"save-file"`。宿主弹出本机文件 / 目录 / 保存选择器，用户选中后才把路径交给模块。客户端不允许用手填路径绕过该选择；模块还应检查文件格式、体积、符号链接及自身允许的写入范围。目录内解析、批量导入、分页等业务由模块处理，宿主不假设游戏的目录结构。

## 执行动作

`POST /action` 的调用示例，`/options` 复用相同身份和 query：

```json
{
  "workspaceId":"启动时的 XCSAVE_WORKSPACE_ID",
  "revision":"1",
  "query":{"categoryId":"slotA.stats","offset":23720,"limit":40,"search":"","filter":"","params":{}},
  "rowId":"stat23721","actionId":"edit","values":{"value":30}
}
```

工具栏动作的 rowId 使用空字符串。宿主重新检查当前页声明、参数类型、范围、只读值以及文件选择记录。**模块必须再验证**工作区、revision、行、动作、参数白名单、目录选项与游戏条件，不能信任客户端提交的引擎指令或文件身份。

动作先应用到模块维护的工作副本，返回最新 state。失败时保留原数据和草稿，不允许部分修改后返回失败。客户端重新读取当前页显示结果。批量“解锁全部”等必须由模块作用于完整数据源，不能仅遍历当前页。

导航动作可使用 `target` 跳转到另一个已声明分类，不执行 POST，也不修改数据：

```json
{"id":"detail","label":"车辆详情","mutates":false,"fields":[],"values":{},
 "target":{"categoryId":"slotA.vehicles","offset":0,"limit":40,"params":{"vehicleId":"123"}}}
```

## 撤销、保存与直接传回 PS5

`POST /history`：`{"workspaceId":"...","revision":"2","operation":"undo"}`，operation 也可为 redo。模块保存跨分类的动作历史，并返回最新 state。历史用量应有限，不能为每一次按键复制所有存档。

`POST /save`：`{"workspaceId":"...","revision":"3"}`。保存当前会话所有暂存修改，不能只保存当前页面。写入前检查原文件是否被外部修改、工作区身份、各镜像的 param.sfo 和目标格式。所有输出先完成编码和验证，再原子替换；失败时恢复已经写入的文件。成功后重新核对内容并返回 dirty=false。

宿主在真实 PS5 工作区的保存前后记录存档版本。用户可点 **保存并传回 PS5**：先保存，再检查模块没有待保存修改，随后进入已有的 PS5 传回预览和确认流程。保存或校验失败时不会启动传输。来自外部的独立文件应先导入使用，再连接自己的 PS5 后传回。模块不需要自行弹出传输窗口或调用外部浏览器。

单槽、单游戏和全部解密都交付所选镜像的完整目录，包括各自的 `sce_sys/param.sfo`。一个镜像中可能有多个游戏进度；模块自己识别，不要把 image-000、sdimg_sce_sdmemory 等名字当作进度格式。ASAV ↔ JSAV 等转换由对应游戏解析器完成，保存时保留每个目标文件的原容器及必要元数据。

## 每次请求的边界

| 内容 | 限制 |
| --- | --- |
| 分类目录 | 1～4096 个分类元数据；不带全量 fields / values |
| 页容量 | 1～100 行；无全会话字段数量限制 |
| 总数据量 | 不受 4096 字段或 1 MiB 全量表限制，按页访问 |
| 每页工具、每行按钮 | 各最多 64 个 |
| 单个动作参数 | 最多 128 个 |
| 单次远程目录返回 | 最多 100 个选项；目录总量独立 |
| JSON 请求 | 最多 1 MiB |
| 单次成功响应 | 最多 4 MiB；不要内嵌完整文件或大型图片 |

所有接口只返回单个 JSON 对象。失败使用非 200 状态及 `{"error":"可理解的具体原因"}`。限额约束一次渲染或传输的成本；超限应缩小单页，而不是删掉用户数据。

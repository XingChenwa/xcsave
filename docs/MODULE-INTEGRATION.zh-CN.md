# 模块接入：客户端 1.0.47

模块通过清单声明名称、作者、版本、数据平台、运行系统与入口。模块负责普通数据的读取、校验、编辑、撤销及保存；完整客户端提供界面、工作区副本与模块生命周期管理。本仓库的 Public Core 不包含完整模块宿主。

## 选择界面和入口

| 界面 | `ui` | 接口 |
| --- | --- | --- |
| 内置表单 | `form` | `GET/POST /xcsave/form`，返回字段、当前值和保存结果 |
| 标准编辑器 | `editor` | `/xcsave/editor`，支持分类；v2 支持分页、动作与撤销重做 |
| 内嵌网页 | `web` | 桌面外部程序提供本地网页，或 1.0.47 起使用 WASI 后端和包内 `webRoot` |

桌面原生包使用 `entry.type: "external"`，需要按系统和处理器提供可运行程序及依赖。Windows EXE 无法直接运行在 Mac 或手机上。

四端共用包使用 `entry.type: "wasm"`，可选表单、标准编辑器或完整网页。模块不能监听端口、启动外部程序或依赖系统中的 Python / Node。已有 `http.Handler` 可以通过本仓库的 Go SDK 接入表单和标准编辑器；网页模块按[网页协议](EMBEDDED-WEB.zh-CN.md)提供包内资源和 `/api/` 数据接口。

| 能力 | 最低宿主版本 |
| --- | --- |
| 标准表单 / 编辑器 v1 | `0.1.0` |
| 编辑器 v2 分页与动作 | `0.1.20` |
| WASI，每次请求一个实例 | `1.0.31` |
| WASI，`stdio-stream-v1` 持续会话 | `1.0.46` |
| WASI，完整内嵌网页 | `1.0.47` |

组合使用时声明最高的最低版本。例如持续运行的 v2 编辑器必须填写 `minHostVersion: "1.0.46"`。`module.json` 的 `schemaVersion` 为 **1**、`apiVersion` 为 **2**；编辑器响应的 `schemaVersion: 2` 是另一份协议。

## 制作第一个包

参照 [portable-note](https://github.com/XingChenwa/xcsave/tree/main/examples/portable-note) 编译 Go WASI 模块。把 `module.json`、`module.wasm` 和可选的 `assets/` 放在 ZIP 根目录，避免在 ZIP 外再包一层同名目录。包应提供使用说明、许可证和源码地址。

`platforms` 表示处理的数据平台，`hosts` 表示运行模块的客户端系统；它们互不代替。WASI 发布目标为 **any / wasm32**，只需提交一个 ZIP。服务端识别该目标后，各宿主仍会核对 `hosts` 和 `minHostVersion`。仅为实际验证过的宿主声明支持。

在完整客户端的开发者模块目录中放入模块，刷新、启动后检查读取、修改、保存、停止与重新打开。开发和调试均先使用演示数据与工作副本。

## 数据接口

WASI 的 stdin/stdout 承载 JSON 请求与响应，[协议详见这里](FOUR-PLATFORMS.zh-CN.md)。SDK 会把请求交给已有的 HTTP handler，并带上模块会话的认证头；不会真的启动 HTTP 服务。日志只能写 stderr。

表单响应最少包含 `schemaVersion: 1`、`title`、`fields`、`values`。`POST /xcsave/form` 接收 `values`，校验成功并保存后返回最新表单。

编辑器 v2 的分类元数据、当前页、动作、历史与保存分别对应根接口、`/page`、`/action`、`/history` 和 `/save`。大型数据必须分页。修改动作先进入草稿；失败时保留原数据，保存后重新读取并返回新的版本状态。完整字段定义见[在线 v2 协议](https://xcsave.fun/docs/editor-v2.html)。

## 提交和验收

开发者可通过官网开发者中心提交模块包，并查看审核结果。提交前检查清单、架构、最低版本、SHA-256 和文件体积。

至少验证：安装、读取、修改、取消、非法输入、保存失败、停止、重启回读和版本不兼容。涉及撤销重做时，还要检查多步操作与保存后状态。Android / iOS 的真机验证独立记录，桌面测试结果不能代替移动端验收。

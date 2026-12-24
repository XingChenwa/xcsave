# xcsave 开发者文档

本文对应完整客户端 **1.0.47 / 11498**。公开核心版本为 `1.0.46-public-core.1`，提供通用界面、普通文件管理与主题；模块 SDK 是独立的开发工具，不会使 Public Core 自动获得完整客户端的模块运行功能。

| 入口 | 内容 |
| --- | --- |
| [模块接入](MODULE-INTEGRATION.zh-CN.md) | 选择界面、包结构、开发与验收 |
| [WASI 与持续运行](PORTABLE-MODULES.zh-CN.md) | 四端共用 ZIP、1.0.46 帧协议、文件与内存范围 |
| [完整内嵌网页](EMBEDDED-WEB.zh-CN.md) | 1.0.47 的包内网页、WASI API 与在线资源目录 |
| [客户端交付](RELEASES.zh-CN.md) | 本次 Windows / macOS 产物与 SHA-256 |
| [模块清单 Schema](module.schema.json) | `entry.transport`、运行系统、最低宿主版本 |
| [Go SDK](../module-sdk/wasimodule/serve.go) | 将 `http.Handler` 接入单次或持续运行协议 |
| [备注示例](../examples/portable-note/) | 独立可编译，仅保存演示文字 |
| [在线文档](https://xcsave.fun/docs/) | 完整客户端的标准编辑器、内置表单和网页协议 |

客户端版本、模块版本和 `minHostVersion` 分别管理。一次客户端更新不会替模块修改版本；提交过的模块版本或客户端安装包不可覆盖复用。

公开核心开发：安装前端依赖后执行 `npm --prefix frontend test`、`npm --prefix frontend run build` 与 `go test ./...`。SDK 在 `module-sdk` 下单独执行 `go test ./...`；示例在 `examples/portable-note` 下单独执行 `go test ./...`。

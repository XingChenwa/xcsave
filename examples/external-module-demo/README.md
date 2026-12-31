# 外部模块示例（external-module-demo）

适用于 xcsave 0.1.0 及以上，依赖 Python 3。模块使用 Python 标准库提供本机网页，在 xcsave 内置浏览器中显示。

将 ZIP 解压到模块目录下的独立文件夹，确保目录结构为 `external-module-demo/module.json`、`external-module-demo/server.py` 和 `external-module-demo/assets/`。也可将 `XCSAVE_MODULES_DIR` 设为包含该文件夹的父目录。

在「模块商店 → 已安装」刷新并启动示例，选择不关联存档启动，点击「读取 context」查看宿主信息。收起后再打开可保留当前页面。需要指定存档时，在匹配的工作区中选择「交给模块处理」。列出其他工作区不会切换已关联的存档。

清单使用 `ui: "web"` 和 `entry.openMode: "embedded"`。请允许页面被嵌入，保持导航在当前框架内，不要打开系统浏览器、弹窗或新标签。简单编辑器可以使用[内置表单](https://xcsave.fun/docs/NATIVE-FORM.zh-CN.md)。

## 环境变量

| 变量 | 说明 |
|---|---|
| `XCSAVE_PORT` | 宿主分配的回环端口，`entry.url` 中的 `{port}` 使用同一值 |
| `XCSAVE_BRIDGE_URL` / `XCSAVE_BRIDGE_TOKEN` | Host Bridge 地址与 Bearer 令牌 |
| `XCSAVE_MODULE_ID` / `XCSAVE_MODULE_VERSION` / `XCSAVE_MODULE_DIR` | 模块标识与安装目录 |
| `XCSAVE_DATA_DIR` | 宿主数据目录 |
| `XCSAVE_MODULE_DATA_DIR` | 独立持久数据目录，模块更新时保留 |
| `XCSAVE_HOST_VERSION` | 宿主版本 |
| `XCSAVE_WORKSPACE_ID` / `XCSAVE_WORKSPACE_PATH` / `XCSAVE_WORKSPACE_PACK` | 自动匹配的 Raw 工作区（可能为空） |

`entry.args` 和 `entry.env` 支持 `{port}`、`{bridgeUrl}`、`{bridgeToken}`、`{workspaceId}`、`{workspacePath}`、`{packPath}`、`{moduleDir}`、`{dataDir}` 占位符。

## Host Bridge（示例使用的接口）

所有请求需带 `Authorization: Bearer <XCSAVE_BRIDGE_TOKEN>`（或 `X-XCSave-Bridge-Token`），仅监听 `127.0.0.1`：

- `GET /bridge/v1/context`：宿主版本、数据目录、模块/外部模块、工作区数量与能力列表。
- `GET /bridge/v1/workspaces`：Raw 工作区摘要列表。
- `GET /bridge/v1/workspaces/{id}`：工作区 manifest（镜像、Title ID、检测到的模块等）。
- `POST /bridge/v1/workspaces/{id}/open`：返回工作区 manifest、工作区路径与原始包路径。
- `POST /bridge/v1/workspaces/{id}/open-folder`：在资源管理器打开工作区目录。
- `POST /bridge/v1/workspaces/{id}/return`：检查修改并返回预览 + `confirmationToken`（不加密）。
- `POST /bridge/v1/workspaces/{id}/return/confirm`（body `{"token": "..."}`）：开始加密/传回，返回上传状态。
- `GET /bridge/v1/upload/status`：当前上传状态。

页面只向模块同源后端发请求，后端校验请求来源并代理限定的 Bridge 接口。Bridge 令牌不进入页面。涉及传回的操作仅使用当前关联的工作区。

示例只用于接口演示，不包含游戏解析逻辑。传回需要登录、配对和可用的已修改工作区。真实模块应自行处理存档格式与校验。打包与审核见[开发者指南](https://xcsave.fun/docs/developer-guide.md)。

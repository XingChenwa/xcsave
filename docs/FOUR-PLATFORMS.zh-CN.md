# 四端 WASI 模块与持续运行协议

完整客户端从 **1.0.31** 起支持 WASI；从 **1.0.46** 起支持持续运行的 `stdio-stream-v1`。同一个模块 ZIP 可以使用 `any / wasm32` 发布，供声明在 `hosts` 中的 Windows、macOS、Android 和 iOS 宿主选择。移动端支持仍需真机验收，本次客户端交付仅包含 Windows 和 macOS。

从 **1.0.47** 起还支持 `ui: "web"` 与 `entry.webRoot`，保留完整内嵌网页。网页的静态资源由宿主交付，`/api/` 进入 WASI；[完整声明与限制见网页协议](EMBEDDED-WEB.zh-CN.md)。下方请求示例及限制表适用于表单和标准编辑器。

## 清单

```json
{
  "schemaVersion": 1,
  "apiVersion": 2,
  "id": "portable-note",
  "version": "1.0.0",
  "minHostVersion": "1.0.46",
  "name": "Portable note",
  "authors": [{"name": "Your name"}],
  "platforms": ["pc"],
  "hosts": ["windows", "darwin"],
  "workspaceMode": "none",
  "ui": "form",
  "entry": {"type": "wasm", "command": "module.wasm", "transport": "stdio-stream-v1"}
}
```

`darwin` 表示 macOS。按实际验证结果增加宿主。WASI 入口不填写 URL、args、env 或 workingDir。未填写 `transport` 的旧包仍按单次模式执行；不要在只支持 1.0.31 的包中调用持续运行入口。

## 请求和响应

```json
{"method":"POST","path":"/xcsave/form","query":"","body":{"values":{"note":"hello"}}}
```

```json
{"status":200,"body":{"schemaVersion":1,"title":"Note","fields":[{"id":"note","label":"Note","type":"text"}],"values":{"note":"hello"}}}
```

单次模式的 stdin 是一个 JSON 对象，stdout 是一个响应对象。Go 调用 `wasimodule.Serve(handler)`。每个请求创建新实例，因此草稿需要保存在 `/data`，不能只留在全局变量中。

持续模式调用 `wasimodule.ServeStream(handler)`。**每个**请求和响应都使用 `4 字节小端 uint32 长度 + UTF-8 JSON`，长度只计算 JSON 的字节数。不要使用按行读取、HTTP 报文或裸 JSON 代替帧。宿主串行请求，一个会话只保留一个 WASI 实例，内存中的草稿和撤销历史会保留至停止。返回响应后立即等待下一帧，EOF 时正常退出。

| 限制 | 单次模式 | 持续模式 |
| --- | --- | --- |
| 最低宿主 | 1.0.31 | 1.0.46 |
| 请求 JSON | 1 MiB，封装另有最多 4096 字节 | 同左 |
| 业务响应 JSON | 4 MiB | 4 MiB；含封装的传输帧最多 5 MiB |
| 线性内存 | 128 MiB | 256 MiB |
| 请求时间 | 30 秒 | 初次 90 秒，后续 60 秒 |

stdout 只能输出协议，诊断和日志写 stderr。非法帧、超时、取消或停止会结束会话；下次启动从已保存的数据重新加载。不能依赖进程退出才落盘。

## 文件和环境

| 路径 / 变量 | 用途 |
| --- | --- |
| `/module` | 模块包，只读 |
| `/data`、`XCSAVE_MODULE_DATA_DIR` | 模块独立的持久数据 |
| `/workspace`、`XCSAVE_WORKSPACE_PATH` | 用户关联后的工作副本；未关联时不可假设存在 |
| `XCSAVE_WORKSPACE_ID` | 当前工作区 ID |
| `XCSAVE_MODULE_CONFIG` | 用户保存的模块配置 JSON |
| `XCSAVE_MODULE_TRANSPORT` | 持续模式为 `stdio-stream-v1` |
| `XCSAVE_HOST_OS`、`XCSAVE_HOST_ARCH` | 当前宿主系统与处理器架构 |

WASI 使用解释器，不依赖 JIT。不能打开宿主任意目录、启动原生进程、加载系统动态库或直接进行网络访问。1.0.46 提供的字节查找与标准 SHA-256 导入只处理模块自己的线性内存，不增加权限。

Android 游戏私有目录的访问需要设备具备 Root 并由用户授权，通用模块处理宿主提供的副本。iOS 使用系统文件选择器，只访问本应用和用户授权的文件。平台声明不会自动转换不同游戏或设备的数据格式。

## Go SDK

SDK 位于 [`module-sdk`](https://github.com/XingChenwa/xcsave/tree/main/module-sdk)，只依赖 Go 标准库。示例模块通过本地 `replace` 使用它，执行：

```powershell
cd examples/portable-note
$env:GOOS='wasip1'
$env:GOARCH='wasm'
$env:CGO_ENABLED='0'
go build -trimpath -o module.wasm .
Compress-Archive -LiteralPath module.json,module.wasm -DestinationPath portable-note-v1.0.0-any-wasm32.zip
```

请在单独的终端设置这些构建变量，完成后恢复原环境。发布过的版本号及 ZIP 不可覆盖；修改示例后请先增加模块版本。该示例只保存备注文字，不包含真实游戏解析器。

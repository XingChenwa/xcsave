# 完整网页与四端 WASI 后端

客户端 1.0.47 起，复杂修改器可以保留自己的完整 HTML/CSS/JavaScript 界面，通过 WASI 后端服务数据。无需把所有控件转换成宿主的标准编辑器。Windows、macOS、Android 和 iOS 使用同一个模块包；移动端与真实存档的验收结果须单独记录。

```json
{
  "ui": "web",
  "minHostVersion": "1.0.47",
  "hosts": ["windows", "darwin", "android", "ios"],
  "entry": {
    "type": "wasm",
    "command": "module.wasm",
    "transport": "stdio-stream-v1",
    "webRoot": "ui",
    "webAssets": "web-assets.json",
    "openMode": "embedded"
  }
}
```

这是完整清单的入口片段，其他必需字段仍按模块 Schema 填写。`webRoot/index.html` 必须存在；网页的 CSS、JavaScript、字体与目录数据随 ZIP 完整交付。所有资源和 API 使用相对 URL，例如 `styles.css`、`gallery/thumbs/manifest.json`、`api/state`。避免从 `/` 开始的路径和依赖 `location.origin` 拼接本地资源。宿主给每个会话分配独立的回环来源及随机 URL 前缀，只在内置浏览器显示。

宿主直接发送 `webRoot` 中的静态文件，明确设置 CSS 和 JavaScript 的 MIME 类型。`GET/POST api/*` 经现有的持续运行帧协议发送到 WASI，guest 看到的路径为 `/api/*`。请求和响应仍以四字节小端长度开头，正文是 UTF-8 JSON。模块不需要监听端口。

```json
{"method":"POST","path":"/api/example","query":"","contentType":"application/json","body":{"name":"example"}}
```

普通响应使用 `{"status":200,"body":{...}}`。二进制请求可用 `bodyBase64` 代替 `body`；二进制响应必须声明 `contentType`，并用 `bodyBase64` 代替 `body`。二者不能同时出现。支持 JSON、普通文本、CSV、二进制文件及 PNG/JPEG/WebP 响应。网页模式请求上限 8 MiB、响应正文上限 32 MiB，执行时间每次最多 120 秒；请求串行进入同一个 guest。标准表单和编辑器的原有限制不变。

`webAssets` 可省略。需要按需加载公开图片时，可提供模块内的目录文件：

```json
{"origin":"https://assets.example.com","prefix":"/images/","paths":["thumbs/example.webp"]}
```

未随包交付的 `gallery/thumbs/example.webp` 只会重定向到目录中列出的 HTTPS WebP 地址。宿主不转发工作区内容，也不为 guest 开放网络。浏览器可从同一个声明的 HTTPS 来源按需读取 3D 预览；该来源会加入网页的资源策略。`onlineImages:false` 配置关闭在线图片及该来源的网络许可。不要把存档、账号、令牌或本机路径放进公开资源 URL。

客户端 1.0.57 起使用 WASI 运行库自动选择本机支持的编译执行方式；不支持时继续使用解释器。模块包和协议保持兼容，文件系统、内存及执行时间限制不变。四种宿主环境参数的协议检查不代表在相应设备上实际运行了编译执行方式。

网页请求失败会返回 JSON，`error` 为可直接显示的错误说明，`code` 区分 `module_timeout`（HTTP 504）、`module_stopped`（HTTP 503）和 `module_request_failed`（HTTP 502）。客户端日志只记录模块 ID 与错误类别，不记录会话 URL、请求参数、存档内容或 guest 原始错误输出。guest 异常中止后网页来源仍保留，以便显示错误和重新打开的提示；显式停止模块才关闭网页服务。

停止模块会关闭网页服务和 guest；重新打开从工作副本读取已保存内容。网页应提供加载和失败提示、手机布局、较大数据接口的等待状态，并保留原作的署名及许可。四端协议检查和交叉编译不能替代四端真机验收。

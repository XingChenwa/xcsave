# 内嵌网页

适合需要自定义排版、图表或交互的模块。推荐使用 **0.1.0** 或更高版本。开发者提供 HTML、CSS、JavaScript 和所需后端，xcsave 使用内置浏览器显示页面。

从 0.1.20 起，只有 `editor` 模式进入客户端主工作区。web 模块在独立的内置浏览器视窗打开，收起后保留网页会话；禁止唤起外部浏览器。需要宿主原生编辑控件、动作和分页时，请使用 [标准编辑器 v2](STANDARD-EDITOR-V2.zh-CN.md)。

[下载完整 Python 网页示例](https://xcsave.fun/docs/external-module-demo.zip)

**单槽适配**　关联 PS5 存档时，由模块后端读取 [完整工作区](HOST-BRIDGE.zh-CN.md)，把解析结果交给内嵌页面。页面应区分未关联、文件不完整和格式不支持。单槽无需另选完整备份，网页也无需再次上传文件。

**多种文件格式**　让模块后端识别、校验和封装游戏文件。页面可显示“已找到自动槽，当前模块暂不支持 ASAV”等具体原因，保留其他可编辑槽位。请勿把原始存档或访问令牌传给网页。[查看格式识别与写回示例](HOST-BRIDGE.zh-CN.md#ps5-format-check)

## 四端 WASI 网页（1.0.47）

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

## 1. 桌面外部程序入口

在标准清单中加入以下字段。ZIP 内示例包含完整 module.json、server.py 和 assets。

```json
{
  "ui": "web",
  "minHostVersion": "0.1.0",
  "entry": {
    "type": "external",
    "command": "python",
    "args": ["server.py"],
    "url": "http://127.0.0.1:{port}/",
    "openMode": "embedded",
    "readyTimeoutSeconds": 20
  }
}
```

模块只监听 127.0.0.1 的 `XCSAVE_PORT`，宿主会将 URL 中的 `{port}` 替换成该端口。入口 `GET /` 应在超时前返回 200 和 UTF-8 HTML，探测请求不能触发写入。启动超时可设为 1 至 120 秒。远程入口只接受 HTTPS，不能依赖外部网页访问用户的本机文件或令牌。

## 2. 页面与控件

网页可以使用自己的控件和前端框架。脚本、同源请求、表单与下载可用。请在当前框架内导航，避免弹窗、外部协议、新标签、顶层跳转和依赖浏览器原生弹框。旧清单里的 `openMode: "browser"` 在新版中也只会内嵌。模块不得自行启动系统浏览器。

网页嵌在客户端主工作区。切换页面或点击返回会保留当前页面，可从「正在编辑」标签继续；停止后端会关闭页面。网页需自行处理草稿和保存提示。建议禁用保存期间的重复提交，在后端返回成功后再标记为已保存。

## 3. 调用本机接口

示例用同源后端转发有限的 Host Bridge 请求。页面读取宿主版本的代码如下。

```js
const response = await fetch('/bridge/v1/context', {
  headers: {'X-Module-Request': '1'}
})
if (!response.ok) throw new Error('无法读取宿主信息')
const context = await response.json()
document.querySelector('#version').textContent = context.hostVersion
```

如需单独使用此片段，先在页面添加 `<span id="version"></span>`。示例包的「读取 context」按钮已经实现完整调用。

| 示例页面发给本机后端的请求 | 行为 |
| --- | --- |
| GET /bridge/v1/context | 读取宿主信息 |
| GET /bridge/v1/workspaces | 查看工作区摘要列表，不切换当前存档 |
| POST /bridge/v1/workspaces/{id}/open-folder | 打开当前工作区文件夹 |
| POST /bridge/v1/workspaces/{id}/return | 请求传回预览 |
| POST /bridge/v1/workspaces/{id}/return/confirm | 确认目标和修改后，提交预览令牌 |
| GET /bridge/v1/upload/status | 查看传回状态 |

上表是示例后端的路由。你可以自定义自己的读取和保存接口。示例后端限定 Host、同源请求头、允许的方法和工作区 ID，再使用 `XCSAVE_BRIDGE_URL` 和 `XCSAVE_BRIDGE_TOKEN` 请求 [Host Bridge](HOST-BRIDGE.zh-CN.md)。不要把令牌放在网页、查询字符串或日志中。

## 4. 调试与验收

1. 安装 Python 3，把示例目录放入模块目录，刷新游戏库，启动「外部模块示例」。点击「读取 context」，应显示宿主版本。没有存档时，工作区列表可以为空。
2. 切换到其他应用页面，再从「正在编辑」标签返回，先前读取的结果应保留。停止模块并确认本机后端退出。
3. 出现空白页时，检查入口响应、静态资源相对路径，以及网站是否允许被内嵌。如果第三方网站禁止嵌入，请改用自己有权提供的页面。不要回退到系统浏览器。
4. 出现 401 或 403 时，确认从宿主启动，页面请求指向模块自己的后端，模块后端使用本次启动的 Bridge 令牌。
5. 真实编辑器还应验证读写、重启回读和切换工作区。示例只展示接口调用，不含游戏解析器。[查看打包与审核流程](developer-guide.md)

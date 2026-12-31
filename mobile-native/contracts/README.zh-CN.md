# 原生手机接口契约

本目录从仓库内现有 Go HTTP 处理函数和客户端适配代码提取接口事实，不读取生产配置、会话或用户存档。Android Kotlin 与 iOS Swift 客户端直接调用相同服务，不依赖 Wails 或网页页面树。精确路径、字段和限制见 `api-contract.json`。

三个服务必须分开：xcsave 账号/社区使用 `https://api.xcsave.fun/v2`；SaveNexus 使用 `https://notgot.xyz` 的独立设备授权；SaveNexus CDN 使用 `https://savecdnapi.q2.hk` 的一次性 ticket。账号令牌不会互相替代，CDN 请求不携带任一账号凭据。

`GET /auth/me` 只有 `user` 和 `permissions`；不是登录响应，没有 `token` 或 `signedIn`。xcsave 没有 refresh endpoint，30 天会话失效后重新登录。`GET /saves` 返回裸数组，无分页 envelope；列表条目供详情页使用，`/saves/{id}/preview` 为图片，不是详情 JSON。

SaveNexus 设备授权使用 Bearer，文件任务使用 `X-Worker-Key`；短会话按剩余有效期更新，长期 remember grant 不能擅自换成短会话。授权取消只停止客户端等待，不制造服务端 cancel endpoint。文件任务先提交完整 multipart 的大小/摘要，再传分片，最后完成为任务；只有相同 upload ID 和 index 的分片可重试，不重复创建收费任务。

本机普通导入仍保持旧移动端边界：系统文件选择器授权，复制到私有目录，最多 512 MiB，原件不改；导出用原生分享面板，用户取消不显示“已保存”。文件管理与本地存档无需登录。

原有两个游戏模块作为独立的预编译引擎供 Kotlin/Swift 按需调用。客户端的页面、导航、账号、HTTP、文件生命周期由原生代码负责；引擎和主机协调 FFI 不导入 desktop main、Wails 或网页宿主。现有 PS5 纯包可以独立保留，不能因此重新依赖旧宿主。iOS/Android 不从线上下载代码。完整主机操作/状态/服务回调与旧备份保留见 `CONSOLE-API.zh-CN.md`。

## 仅测试的 mock

`../tests/mock_server.py` 同时启动三个独立的回环服务，可用 `--state-file` 写出端口/测试地址。它不连接生产服务，不实现任何存档加解密，不包含用户数据。生成的 ZIP 只有明确标注的普通文本测试夹具，不能作游戏存档使用。所有 fixture 会话/验证码仅在这个 mock 中有效，不能进入正式应用。

```powershell
python mobile-native/tests/mock_server.py --state-file dist/native-mobile-mock.json
python -m unittest discover -s mobile-native/tests -p "test_*.py" -v
```

正式应用不得自动切换到该 mock，错误或离线也不能显示 fixture 成功。原生设备构建的调试 origin 注入必须受 DEBUG/测试构建限制。

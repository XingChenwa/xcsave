# 仅测试的 PS5 联合夹具

本目录是独立测试模块，正式 Android/iOS 工程不依赖它。它复用已经建立的 `ps5.DTChannel` / Pair / TransferSession / ServeUploadSource 接口，不实现或修改密码算法。测试双方使用原纯协议测试的固定测试参数，只接收标注 `XCSAVE-PS5-MOCK-ONLY` 的 ZIP 包装数据；它不是实际存档加解密服务，不能连接生产账号或真实主机。

游戏数据来自 `mobile-native/engine/testdata/` 已有合成夹具。GTA 的编辑器专用 SFO 缺少分配容量的 padding，因此测试导入时只在已知合成夹具上生成完整的合成 SFO；保留既有游戏测试数据。不会读取用户存档。

## 自动联合回归

```powershell
Set-Location mobile-native/tests/ps5mock
go test ./... -v -count=1 -timeout=65s
```

测试自动启动 TCP/UDP 模拟主机和本机 Service 回调，使用真实 enginebridge 公共接口：

1. 配对、SQLite 用户/游戏目录、目录返回后等待并收到迟到的 cancel，再由下一次请求下载；验证空闲目录会话保留且没有提前结束传输。
2. 下载原件、解包工作副本、以 backupId 打开真实原编辑器、修改数值并保存；传回预览识别相同工作副本中的修改。
3. 预约、测试 ZIP 包装服务、原有 round-trip 核对、完整反向传输、模拟主机逐字节收到实际保存的数据，再完成主机回执。
4. 注入 receipt 故障并重新 configure，独立 retryReceipts 仅补一次回执，不第二次上传/预约；传回 DT 请求保留预约 sid。sealed 后重复 cancel 保留状态、operationId 和回执账本。
5. 预览后数据改变或同槽 SFO 变化时拒绝传回；取消能中止阻塞的服务回调并释放未确认预约。
6. 固定旧版目录只读枚举/完整 ZIP 导出，保留原件和已经编辑的工作副本，不授予新可传回基线。
7. 经公开 console.network 提供原生地址/前缀，在本机非 loopback IPv4 上发出**未指定target的真实定向广播**，临时UDP源端口向远端1006查询，验证源IP及diagnostics。无接口或远端1006占用会明确SKIP，不能算通过；上一轮仅传入target的单播覆盖不足已改正。
8. Android 指定本机 TCP11004/11005、UDP11006，并传入当前native网络profile；模拟PS5保持远端1004/1005/1006。配对与传回由模拟主机动态UDP49152先收到公告，从host-request-port读取11004，再连控制11004/数据11005；不直接向11006伪造SRCH。重载后刷新当前网络，旧备份远端端口不变。

`consolecore` 自己的测试补充系统目录别名、内部链接/记录路径拒绝、取消清理期间阻止新 worker、worker 异常转错误状态、未知持久预约只能显式 abandon 与 confirmed 禁止 release：

```powershell
Set-Location ../../consolecore
go test ./... -v -count=1 -timeout=30s
```

同一目录运行 `go test xcsavebeta/ps5 -v -count=1 -timeout=90s` 验证完整纯协议包：包括选中动态 socket 公告、已知真实搜索抑制全范围公告、独立停止/五分钟等待上限不取消传输、ECONNRESET 仅向原目标重试一次、固定本机端口与远端目的地分离以及端口占用不回退。公告流程与节奏见 `../../contracts/CONSOLE-API.zh-CN.md`。

原生网络修复又加入地址规范化、IPv6免Netlink、逐fd控制与独立HTTP隔离、真实源IP绑定、真实广播、无地址/全send失败/原始errno、原始报文拒绝原因与诊断上限测试。consolecore另测同网幂等、忙时拒绝切网、闲时使旧目录失效且保留备份。完整日志在忽略生成的 `test-output/network-ps5.log`、`network-core.log`、`network-flow.log`；这些本机结果不冒充NDK在手机上的路由验证。

纯协议包公告测试和本目录高端口测试都要使用模拟 PS5 动态 UDP49152，因此应**顺序执行两个测试模块**，不要并行争用该端口。

## 独立启动协议夹具

无需手工编译服务，下面命令会启动合成主机的下载服务并写出端口/身份。客户端必须明确选用测试原生回调（FixedKeys + 标记 ZIP 包装），不能使用生产 SaveNexus。该命令只验证协议库或专用测试构建，不会让正常应用的云服务自动返回假成功。

```powershell
Set-Location mobile-native/tests/ps5mock
go run ./cmd/ps5mock -mode download -work-dir ./test-output -state-file ./test-output/endpoints.json
```

可选 `-mode discover|pair|download|receive`、`-host` 本机绑定 IPv4、`-peer` 测试客户端 IPv4、`-control-port/-data-port/-discovery-port`，默认 1004/1005/1006；`-timeout` 默认 10 分钟。pair/receive 以模拟主机身份连向测试客户端，download/discover 在本机监听。单机同端口两方要按阶段启动，或使用自动测试分配的临时端口；测试服务在下载确认结束后关闭端口，允许客户端启动反向传回。

## 证据边界

Go 回调夹具通过代表协议协调、实际原引擎以及文件来源的联合功能通过；**不代表 Kotlin/Swift 的 HTTP 适配、UI、系统选择器、签名覆盖安装或真实 PS5 已验收**。Android 原生 HTTP 测试、iOS 的 Mac/Xcode 构建和真实手机/主机测试必须单独记录。独立三源 HTTP fixture 另见 `../mock_server.py`。线上观察仅发生在公开 metadata 只读接口，没有发送验证码、真实存档或收费处理任务。

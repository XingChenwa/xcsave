# 原生客户端主机协调接口

Kotlin / SwiftUI 负责客户端、账号、HTTP、文件选择与界面。`mobile-native/consolecore` 是独立协议协调库，通过现有 `xcsavebeta/ps5`、`rawps5`、`savemeta`、`sfo` 纯包完成本地网络、下载副本与传回，不导入 desktop main 或 Wails。所有云端调用通过原生 `Service.Execute(string) string`，协调库不接收、保存账号 token，也不创建 HTTP 客户端。

公开 Go 接口：`Request(string) string`、`SetService(Service)`、`ModuleWorkspace(backupID string) (path, id string, err error)`。enginebridge 将 `console.*` 请求直接委托本库，`SetSaveService` 安装原生回调。

## 请求与状态

统一包络为 `{"ok":true,"status":200,"data":...}` 或 `{"ok":false,"status":400,"error":"..."}`。异步命令返回当前状态；以 `busy` 判断是否还在运行，约每 500ms 读取 `console.status`。`ok:true` 仅代表命令受理，不代表主机操作成功。

| op | 顶层输入 | data / 行为 |
| --- | --- | --- |
| `console.configure` | `dataDir`：私有绝对目录；可选 `localControlPort/localDataPort/localDiscoveryPort` | 创建并规范 `console/` 子目录，保存本机端口并回显 Status；0 保留既有行为 |
| `console.status` | 无 | Status 快照 |
| `console.network` | `androidNetworkHandle` 十进制字符串、`interfaceName?`、`localAddresses:[{address,prefixLength}]` | 仅刷新后续主机操作的网络快照；相同网络幂等，忙时拒绝换网，闲时换网使旧目录失效并提示重读；不重置备份或 configure |
| `console.discover` | 可选 `target` IPv4、`timeoutMs` 250–8000，默认 4000 | 异步 UDP 发现；`discovered` 后 `consoles` |
| `console.pair` | Console 的 `host/hostId/firmware/name?` | 异步配对；`paired`；按主机身份与固件保存前缀 |
| `console.catalog` | Console | 异步读取真实 SQLite；`catalog_ready` 后 `users/entries`；保持控制/数据会话供下一次下载 |
| `console.download` | `owner` 8hex、`titleId`、可选 `entryIds` 数字数组 | 异步下载全部选定目录、备份原件、按镜像调用原生解密并建立工作副本；`downloaded` |
| `console.backups` | 无 | **Backup 裸数组** |
| `console.preview` | `backupId` | 同步 Preview；校验原件、同槽 SFO、工作副本，生成只用一次的确认 token 与预览归档 |
| `console.return` | `backupId/confirmationToken` | 异步校验、预约、加密、回读、真实主机传输；成功为 `returned` 或 `returned_pending_receipt` |
| `console.retryReceipts` | 无 | 异步只重试持久化的确认回执/已放弃预占释放，不上传第二次；`receipts_settled` |
| `console.abandonReturn` | `backupId` | 显式放弃未 confirmed 的旧预占，标记 abandoned 后释放；已 confirmed 的记录拒绝放弃 |
| `console.cancel` | 无 | 在同一互斥区判断是否存在活跃 worker；仅运行中取消并关闭会话，无活跃任务时幂等保留终态和空闲目录通道 |
| `console.close` | 无 | 显式关闭当前连接和已保留的空闲目录会话，取消运行中的任务 |
| `console.legacyBackups` | 无 | `{available:bool,backups:LegacyBackup[]}`，只读旧目录 |
| `console.exportLegacyBackup` | 旧列表的 `backupId` | 异步流式 ZIP；`legacy_exported` 后 Status 的 `exportPath/exportName` 交系统分享 |

Console 的可选 `controlPort/dataPort/discoveryPort` 表示 **PS5 远端**端口，默认 1004/1005/1006。Android configure 显式指定本机控制 11004、数据 11005、发现服务 11006；不能把它们写回 Console 或旧备份来替换远端。pair/return 使用当前 configure 的本机监听，catalog/download 保持远端设置。**主动 discover 按上游使用临时 UDP 源端口**，向远端 1006（或请求显式给定的 discoveryPort）发送；11006 只用于配对/传回服务的监听和公告。iOS/桌面不传本机覆盖，默认行为保持。显式固定端口被占用时报错，不偷偷换端口。

身份为 12hex，固件为 8hex。下载必须使用前一次目录会话中真实返回的用户、游戏与条目；不能拼造主机目录。主机目录原有完整大小检查要求同一游戏的完整备份，客户端应下载该游戏全部条目。尚未解密或账号/目录不一致时显示失败，不生成可传回副本。

Status 的基础字段为 `operationId,busy,state,message,error?,consoles,users,entries,backups,progress`；可选 `workspacePath,workspaceId,preview,exportPath,exportName`、`discoveryDiagnostics`、当前网络字段以及非零本机端口字段 `localControlPort/localDataPort/localDiscoveryPort`。`progress` 为 `bytesDone/bytesTotal/filesDone/filesTotal/phase`。原生 HTTP 上传下载进度由原生服务自行显示。取消后旧 worker 清理完成前，新任务、配置变更、预览和编辑授权仍被拒绝，避免同端口重入。

## 原生选网与发现诊断

Android 在每次用户主机操作前，用系统允许的 Network/LinkProperties 收集选中 Wi-Fi/以太网的 handle、接口名和 IPv4/IPv6 地址前缀，单独调用 console.network。handle 用字符串保留 uint64；IPv6 可带 `%scope`，后端移除地址中的 scope 并保留独立接口名。地址按规范化值排序去重，相同刷新不关闭 catalog；不同网络在 busy 时拒绝，空闲时关闭旧连接并清除目录/预览，保留备份和编辑文件。空 profile 保持其他平台默认行为。

主机 socket 经 Go ListenConfig/Dialer.Control 调用 NDK `android_setsocknetwork`，只绑定该 UDP/TCP/IPv6 socket；不调用 bindProcessToNetwork，SaveNexus 的原生 HTTP 保持自己的网络。IPv4 广播地址由原生前缀计算，按**源 IPv4**分组建立 socket，保留源绑定；主动查询临时端口由系统分配。配置了原生地址时不依赖 Android 受限的 Go net.Interfaces；传回的本机 IPv6 地址也优先取原生快照。

discoveryDiagnostics 字段固定为 `target/localPort/remotePort/routes/sendSuccess/sendFailed/received/parsed/rejected/errors/packetSamples`。`localPort:0` 表示主动查询请求系统分配，routes 中记录实际临时端口。routes 项为 `{localAddress,broadcastAddress,localPort,remotePort,interfaceName?}`；errors 项为 `{stage,localAddress?,destination?,error,errno?}`，最多24项、错误文字最多384字节；packetSamples 为 `{source,bytes,accepted,reason?,payload}`，最多8项、每原始报文样本最多512字节。计数持续累加而样本有界，原始 errno、拒绝原因和响应内容可用于用户显式复制诊断。

缺少原生 IPv4 路由、socket 绑定失败、全体发包失败或致命接收失败会返回失败状态，不再表示为正常的空主机列表。成功发出搜索且正常等待但没有响应，才允许返回正常空列表。本机 fd 控制隔离测试已通过，Android 交叉编译结果以根构建日志为准；手机平台的实际路由与接收仍需真机核对。

## 高端口发现与公告

PS5 原发现请求通常发到 1006，仅改手机监听为 11006 的被动收包不能保证被发现。等待期间由客户端向选定主机公告实际监听端口，保持既有协议记录与设备信息布局。

只在显式配置非 1006 的本机发现端口时启用：向**选定的一台 PS5 单播 IPv4**的动态 UDP 49152–65535 发送既有搜索响应，每 2 秒一轮，每 512 端口暂停 2ms；传回若已收到该主机真实 SRCH 且 60 秒内，只每秒向已知 source 回公告。控制公告写入 11004，数据监听使用连续的 11005；不向未知协议字段塞入数据端口。主机建立连接、取消、关闭或最长 5 分钟等待后停止公告。这个独立公告上限不取消已开始的大文件传输。

仅对旧 ICMP 导致的 ECONNRESET 向同一个 UDP 目标重试一次；可选公告路径的接收侧只对该 reset 继续，其余错误按原分支退出/报错。没有自动 root、iptables、系统端口重定向或修改 PS5 设置。真实 socket 回归验证了动态搜索 socket 接收公告，再按公告连到 11004/11005，同时保持远端 1004/1005/1006；这不是实体 PS5 或 Android 真机已验收的声明。

User 为 `{id,name,accountId?}`。Entry 为 `{id,path,owner,titleId,title,size}`。Backup 为 `{id,createdAt,console,owner,titleId,title,workspaceId,workspacePath,packPath,images,files,bytes,pendingReceipt?}`；时间均为 Unix 秒。Preview 为 `{backupId,confirmationToken,expiresAt,changedImages:[{index,name,beforeSize,size}],files,bytes,hash}`，10 分钟有效且只使用一次。

## 原件与编辑副本

每份新备份在 `dataDir/console/backups/<id>/`：`files/` 保存下载原件；`metadata.db` 保存原主机目录；`decrypted/` 保存服务结果；`workspace/` 是独立可编辑副本；`imported.zip` 是建立工作副本时的原始解包工作区包；`returns/<id>/` 保存单次预览、服务结果与过滤后的目录。`record.json` 记录来源、原 SHA-256、原协议头、原 SFO 摘要和待回执状态。工作副本不能变更同槽 `param.sfo` 或增加其他镜像。

`packPath` 指向原始**解包工作区包**，不是完整加密主机备份。`ModuleWorkspace` 只授权已注册、内部路径合法且不在主机操作中的编辑副本。enginebridge 以 `backupId` 打开该副本并直接保存，不能再克隆到另一个编辑目录，否则传回预览看不到改动。任意 POST 写入前仍须检查授权；下载原件永不交给编辑器。

真实传回完成由既有 `ServeUploadSource` 的全文件/最终头/数据完成/主机正常结束共同判定。服务任务完成不代表主机确认。确认后先持久化 `confirmed`，再发 receipt；回执失败保留记录并显示 `returned_pending_receipt`，下次只补回执。未确认失败会持久化 abandoned 并尝试释放。崩溃留下的未知状态不能自动 receipt；用户显式放弃仅释放服务预占，不能撤回主机已经收到的数据。

## 原生存档服务回调

每次输入均包含 `op` 和 `operationId`，返回同一包络。Execute 在后台工作线程调用；同一个 operationId 可以有多个并发 DT 请求，取消必须覆盖全部请求，不能只保存最后一个连接。Swift 不得在主线程等待回调 semaphore。

| op | 输入字段 | data |
| --- | --- | --- |
| `console.service.identity` | 无其他字段 | `{signedIn:bool,account:服务用户名}` |
| `console.service.derive` | `clientValue/serverValue` 各 32hex、可选 `sid` | `{keys:80hex}`，由服务既有 `key1+key2+nonce1+nonce2` 拼接；不实现算法 |
| `console.service.decrypt` | `inputPath,inputName,outputPath,sid?` | `{path:outputPath}` |
| `console.service.encrypt` | 上述路径、`accountId` 16hex、`sid` | `{path:outputPath}` |
| `console.service.reserve` | `device/account/batch` 各 SHA-256；`files:[{name,version,hash,size}]` | `{sid:32hex,artifact,account:本次请求时的服务用户名}` |
| `console.service.receipt` | `sid,artifact,account` | `{state:"sealed"}` |
| `console.service.release` | `sid,artifact,account` | `{state:"released"}` |
| `console.service.cancel` | `operationId` | `{cancelled:true}` |

文件输入/输出均在 configure 目录内部，输出要求不存在、常规非空文件，返回路径必须与请求精确一致。协调库单文件结果上限 1 GiB；工作镜像内容、传回预约另受既有大小限制。原生可以在自己私有缓存建立 HTTP multipart/下载临时文件，完成后提交到指定新输出路径；取消时删除未提交的半文件。

derive 使用 `POST /slot/api/v1/jobs` multipart `operation=ppr_derive,platform=ps5,client_value,server_value`，轮询完成后读取 JSON 结果。decrypt 为 `operation=decrypt,platform=ps5,include_sce_sys=true`；encrypt 为 `operation=encrypt,platform=ps5,account_id`，通过现有分片上传流程提交单镜像工作区。

`/slot/begin`、`/slot/receipt`、`/slot/cancel` 以及 jobs 使用 `X-Worker-Key`。传回预约后的**所有** jobs 请求，包括 DT derive 的提交/轮询/结果和文件任务/edge-ticket，携带 `X-Moon-Session`。CDN 仍使用全新无账号凭据请求，不能携带该 session。服务用户名与原始请求绑定，不能把旧请求响应写入后来登录的另一个账号；回执必须使用原始服务身份。

## 旧版备份保留

Android 使用 `filesDir/native-console`、iOS 使用 `Application Support/native-console`（`NativeConsole` 也支持）作为 configure 目录。本库只读同级固定 `saves`，不接受任意外部路径。识别旧 `schema:1` 的 `download.json`，不信任其绝对 workspace 值，不跟随链接。LegacyBackup 字段为 `id,titleId,title,owner,createdAt,images,hasRawBackup,hasWorkspace,hasImported,readOnly:true,canReturn:false`。

导出只遍历该旧备份内部既有的 `download.json`、`metadata.db`、`files/`、`local/`，保留已修改工作区和版本对象；不搬移、不删除、不创建新的编辑基线。流式限制为 8192 文件、单文件 1 GiB、总计 4 GiB，取消/失败删除新半成品。结果写入新 `console/exports/`，系统分享取消不表示已经保存。

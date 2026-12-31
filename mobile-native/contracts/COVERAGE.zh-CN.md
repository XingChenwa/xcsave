# 原生重写的功能与验证矩阵

Android 客户端为 Kotlin 原生视图，iOS 为 SwiftUI。账号、页面、HTTP、文件库和系统分享由原生实现；原编辑器与完整 PS5 协调作为独立库，未重新引入 Wails。下表区分源码、构建、自动测试和真机证据，不把 mock 通过当作手机客户端或真实 PS5 验收。

用户已同意本次 iOS 交完整 SwiftUI 源码和 Mac 构建包，并明确标注**尚未在 Mac/Xcode 编译**。没有可安装 IPA 或 iOS 真机通过的声明。Android 本地构建和签名校验已由平台实现者执行，最终版本、安装包、SHA-256 由根交付清单统一记录。

| 原有能力 | 已实现与实际自动检查 | 尚未取得的设备/线上证据 |
| --- | --- | --- |
| 手机 UI、导航、深色、安全区 | Kotlin 原生视图、SwiftUI 页面树，不使用 WebView 宿主；Android 编译通过 | 真机屏幕、旋转/前后台、无障碍；iOS Xcode 构建 |
| 邮箱密码登录/会话 | 精确旧路径与安全存储；Android 实际 Kotlin HTTP 测试覆盖登录、me、退出、存储失败撤销新会话 | 真机 Keychain/Keystore、并发切换和实际账号会话 |
| 验证码/注册/重置/删除 | 两端分用途表单与确认；共享 fixture 覆盖用途/单次消费/条款/删除确认；Android 实际 HTTP 覆盖验证码登录 | 真 SMTP、真机表单和删除操作；未发送线上验证码 |
| 会话恢复/过期 | me 无 token、无 refresh endpoint；旧请求不得覆盖新登录；Android HTTP 验证 Nexus 401 只清理 Nexus 且保留 Hub | 真机长期恢复、过期与并发边界 |
| 系统导入/私有库/导出 | 两端复制私有副本与 512 MiB 导入限制；系统选择/分享 API，原件与可编辑副本分开 | iCloud/Android Provider、大文件、磁盘满、取消与权限恢复 |
| 普通旧文件迁移 | 显式复制已知 profile/mobile-documents，去重映射、保留 createdAt，拒绝链接，不删除旧沙盒 | 真实旧版本覆盖安装与重复迁移 |
| 旧主机备份 | legacyBackups 只读固定 saves；可取消流式 ZIP；模拟验证 raw/metadata/已编辑 workspace 逐字节保留，不创建新可传回基线 | 真实手机旧备份兼容性、大型完整目录分享 |
| 社区列表/详情/下载 | 裸数组、本地详情、必填 size/SHA-256；Android 实际 HTTP 下载并比对长度/摘要 | 真机真实社区下载与分享取消 |
| SaveNexus 授权/续期 | 独立设备码、Bearer/worker-key 分离；Android 实际 HTTP pending→approved、身份、401 清理；共享 fixture 覆盖 renew | 真实设备授权、长期 grant、续期与安全存储 |
| SaveNexus 文件任务 | 单镜像 multipart→init→同 ID 分片→complete→poll→result；Android 实际 HTTP 完整提交/轮询/结果；fixture 拒绝缺片/变片 | 实际服务存档任务、配额、超大文件与线上恢复；未提交真实任务 |
| CDN | 原站票据、无凭据 CDN client、proof/no-store/HEAD 元数据；Android 实际 HTTP 的 CDN 上传/下载及故障回源，跨源凭据拒绝 | 真实 CDN 路由、网络中断与真机结果 |
| 两个标准编辑器 | 原引擎独立编译、原生分类/字段/分页/动作/保存/导出；root 引擎回归；本目录联合测试实际调用 GTA 动作，主机收到字节与保存文件完全相同 | 两端真机与实际用户档；iOS XCFramework 的 Mac 构建 |
| PS5 发现/配对/目录 | 既有纯协议；自动启动 UDP/TCP/DT 模拟主机，实际 SQLite 用户/游戏目录；暂停后下一次请求仍能下载 | 实际 PS5、路由器/热点差异、手机权限与系统网络行为 |
| PS5 下载→解包→工作副本 | 原件/头/摘要/metadata 保留；按真实目录建立副本；ModuleWorkspace 与 backupId 直连引擎 | 真实主机与服务文件互操作 |
| 预览/处理/传回 | 原 SHA/目录/账号/同槽 SFO 检查；一次 token；既有 round-trip；完整 ServeUploadSource；模拟验证保存字节、伴随 SFO、最终头及完成时序 | 真实主机接收、实际服务处理、断线恢复 |
| 预约/回执/取消 | SID 覆盖文件及 return derive；确认才 receipt；持久化故障独立重试不重传；未知预占显式 abandon；confirmed 禁止 release；取消全部并发原生请求、等旧 worker 清理 | 真机后台/崩溃、实际配额和服务账号切换 |
| Save Garage Python 网页模块 | 保留桌面/网页模块；手机不下载解释器或网页代码，线上手机目录实际为空 | 手机未新增 Python 模块，不计入已迁移原生模块 |

## 已实际执行的自动检查

| 命令 / 证据 | 结果 | 证据范围 |
| --- | --- | --- |
| consolecore 内 `go test ./... -v -count=1 -timeout=30s` | 根交付复跑：7 主测试、7 子测试通过，3.108s，无跳过 | OS 路径别名、记录/内部链接、取消清理互斥、迟到取消保留终态/空闲目录、未确认/confirmed 回执边界 |
| tests/ps5mock 内 `go test ./... -v -count=1 -timeout=65s` | 根交付复跑：5 联合测试 + 1 example 通过，3.637s；实际 UDP 发现未跳过；CLI 子包编译 | 实际引擎保存/协议传回；迟到 cancel 后目录仍可下载，sealed 后重复 cancel 不改状态或账本；不是 UI/真机验收 |
| engine 内 `go test ./enginebridge -v -count=1` | 根交付复跑：5 主测试、2 子测试通过，3.064s | 两游戏生命周期、原件保留、边界、无扩展名导入、实际编辑保存导出重开、异常 ZIP |
| 根目录 `python -m unittest discover -s mobile-native/tests -p "test_*.py" -v` | 根交付复跑：12 项通过，2.150s | 三个独立 HTTP fixture 的协议形状、鉴权和隔离 |
| mock CLI `go run ./cmd/ps5mock -mode discover -timeout 300ms ...` | 本机启动、写 endpoints、正常退出通过 | 夹具可独立启动，不自动替代正式服务 |
| Android `app/build/test-results/testDebugUnitTest/TEST-fun.xcsave.mobile.NativeNetworkContractTest.xml` | 修复后独立读取：2 tests、0 skipped/failures/errors，2.178s | 实际 Kotlin AccountClient/SaveNexusClient/NativeHttp 经三源 HTTP；会话、社区、设备授权、分片、CDN/回源与隔离，不是 UI 测试 |
| Android 平台构建/签名 | owner 报告本机 APK/AAR 编译、签名与 zipalign 通过；最终包由根清单核对 | 不代表设备安装或真实 PS5 |
| Android `NativeCancellationContractTest.xml` | 修复后独立读取：2 tests、0 skipped/failures/errors，0.025s；同操作多回调取消与取消标记保留 | 原生 Kotlin 并发契约，非手机生命周期实测 |
| Android `:app:lintDebug` | 针对性修复后通过，0 errors / 6 warnings，57s；日志 `dist/native-mobile-android-lint-fixed.log` | API27 主题分层、调试 XML、轮询 fixedDelay、备份排除和绘图 Path 复用；已有 API33 原生返回回调的旧入口仅局部抑制对应误报，不做全局忽略 |
| iOS `VALIDATION.json`（1.0.73 / 11524） | 26 个 Swift 输入经 Tree-sitter Swift 0.7.4 解析；134 个工程对象、三项 Target、两套 Scheme、四套配置及扩展嵌入检查通过；签名 Profile 预检 9 项合成测试通过；真实状态驱动 ActivityKit 与应用内胶囊 | **未做 Mac 类型编译、XCTest/SwiftPM 执行、模拟器、真机或签名 IPA**；普通签名模式保留基础功能和单播诊断，完整 PS5 模式仍需 Apple 多播授权与新 Profile |

根交付者已在源码冻结后独立复跑，并保存最终日志：`dist/native-mobile-ps5-integration.log`、`dist/native-mobile-console-tests.log`、`dist/native-mobile-engine-tests.log`、`dist/native-mobile-http-contracts.log`，结果见上表。真实实体 PS5、Android 设备/模拟器、iOS 设备/模拟器均未执行；无 Mac 编译、SwiftUI 类型检查、框架链接或 XCTest 执行证据。

Python HTTP fixture 的 ZIP 仅有 `CONTRACT-TEST-ONLY.txt`。Go PS5 fixture 用已有合成引擎数据和明确标记的 ZIP 包装，不提供真实加解密。两个 mock 均不进入正式配置；离线或接口失败不得切为 fixture 成功。

## 源码审查与生产观察边界

针对71真机“搜索不到”反馈的下一轮修复：Android通过console.network提供Network handle和地址前缀；Go只对PS5 socket调用NDK单fd绑定，未整进程改网络。主动查询恢复临时UDP源端口，11006只作配对/传回服务。发现按native源IP和前缀真正发广播、保留errno/收包/拒绝样本，全部发送失败明确失败。此轮纯ps5 29主+6子通过3.819s；core9主+7子通过1.098s；联合6主+example通过4.587s，实际广播未SKIP。日志为 tests/ps5mock/test-output/network-{ps5,core,flow}.log。NDK手机运行与实际用户路由仍待设备验证，不能凭Windows夹具宣布71实机故障已验证解决。

本机高端口一轮新增实测：纯 `xcsavebeta/ps5` 23 个主测试（含 6 个既有字段子测试）通过，4.115s；consolecore 8 主测试 + 7 子测试通过，2.953s；联合 mock 6 项 + example 通过，4.979s，无跳过。新流程在真实 UDP49152 socket 收到来自11006的公告、读取host-request-port后才连11004/11005；远端目录/下载仍使用1004/1005/1006，重载备份不会覆盖本机配置。另验证最近真实SRCH抑制范围公告、选择/取消独立停止、ECONNRESET仅原目标重试一次、固定端口占用不回退。实体PS5及Android设备/模拟器仍未验证，公告采用既有上游网络流程不能替代真机证据。

根交付者在冻结后独立顺序复跑：纯协议 4.182s、核心 2.973s、联合流程 5.551s、编辑库 2.081s，均通过。日志为 `dist/native-mobile-ps5-ports-11522.log`、`native-mobile-core-ports-11522.log`、`native-mobile-ports-flow-11522.log`、`native-mobile-engine-11522.log`。Android Kotlin 的 HTTP 2 项 2.165s、取消 2 项 0.020s，全无失败或跳过；最终归属页面的编译及 Lint 通过，0 errors / 6 warnings（`native-mobile-android-attribution-check.log`）。非交付版 Android 编译预检亦通过（`native-mobile-ports-compile-preflight.log`）。

两端已按审查处理 Hub/Nexus 分源、旧 token 响应保护、401 归属、安全存储失败撤销、下载大小与 SHA、拒绝重定向、CDN 凭据隔离。Android 补同 operationId 多回调集合取消、derive sid 传递、reservation 发起时 provider 身份捕获；Swift 回调按 operationId 管理所有 Task。主机输入上限 1 GiB 与普通库 512 MiB 分开，iOS 下载选中游戏全部 entries。所有 core 路径在 configure 私有根内；先规范系统 `/var` 别名，再拒绝内部链接。

生产观察仅为 `live-schema-observation.json` 的公开只读 GET：capabilities、社区字段/数量、手机模块目录和无凭据 me 的 401。没有发送真实存档、处理任务、验证码、预约、receipt 或 release。

iOS 工程保留本地网络说明，默认 `xcsave-native` 使用普通签名；`xcsave-native-lan` 完整模式请求 multicast entitlement。相应 Apple 授权、Profile 签名与真机行为必须在 Mac 环节确认。详见 `docs/IOS-SIGNING-AND-LAN.zh-CN.md`。旧签名/应用 ID/Team、旧数据保留及重新登录说明见 `MIGRATION.zh-CN.md`。

## iOS 1.0.76 / 11527 补充

1.0.74 / 11525 曾在 Xcode 26.5 / Go 1.27.5 的授权 Mac VM 完成普通版模拟器 XCTest 11 项、SwiftPM 4 项、Release-LAN 真机目标未签名构建及扩展版本/模式核对。此前“无 Mac 编译证据”的描述仅为早期交付记录。本次 1.0.76 新 UI 通过 26 个 Swift 输入与工程结构检查；VM 因宿主内存启动失败，新 UI 尚未 Mac 类型编译或视觉验收。未产生签名 IPA，未做实体 iPhone/PS5 验收。

## 当前交付 1.0.79 / 11530：PS5 设备流程

设备页重写为搜索→点选主机→配对/读取目录→选择用户与游戏→下载副本。搜索无需先连接存档服务；配对与处理时再显示服务入口。没有响应提供重试、已知 IP 与应用设置，诊断、回执及旧版备份放入高级区域。切换主机清空旧目录归属与预览，下载必须先读取当前主机目录。

附近发现使用与电脑版一致的现有 PS5 UDP 协议，完整功能选择 `xcsave-native-lan` Scheme；可运行 `05-open-ps5-xcode.command` 准备并打开工程，然后在 Xcode 顶栏选择此 Scheme。标准 `xcsave-native` 仍只有指定 IP 诊断，点击附近搜索会明确说明版本限制。真机需要 Apple 已批准的 Multicast Networking Profile 与本地网络许可，不能靠打开系统开关或输入 IP 替代。

本版完整 LAN 的 Release-LAN/iphoneos 未签名编译通过，标准版 iOS26.5 模拟器 XCTest 12项通过（含切换主机清理/下载归属保护），主App及扩展版本与LAN模式检查通过。Windows版本/自检、26个Swift输入与工程结构、9项合成Profile测试及现有发现协议测试通过。没有实体PS5/真机搜索验收、签名IPA或上架；此前章节为历史记录，以当前VALIDATION.json为准。

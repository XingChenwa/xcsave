# xcsave iOS 原生客户端



这是独立的 Swift / SwiftUI iPhone 与 iPad 客户端工程。账号、URLSession 网络、Keychain、文件库、文件授权、分享、导航和主题由 Swift 实现；不启动 Wails、WebView、Flutter、网页 UI 或 Python。

原有两项游戏编辑与 PS5 协议通过随应用编译的 `XCSaveEngine.xcframework` 调用。库复用已有 Go 游戏引擎和纯 PS5 协调逻辑，原生客户端持有云服务授权；库仅经受控回调请求服务，不持有 xcsave 或 SaveNexus 的登录令牌。

此前 1.0.74 / 11525 已在用户授权的 Mac 虚拟机中使用 Xcode 26.5 / Go 1.27.5 完成普通版模拟器构建、完整局域网版真机目标编译和链接，以及 11 项 XCTest、4 项 SwiftPM 测试。交付包含 SwiftUI 源码和 Mac 构建输入，尚未在实体 iPhone 或 PS5 验收，也没有已签名可安装 IPA。

## 工程入口

- Xcode 工程：`xcsave-native.xcodeproj`
- 标准共享 Scheme：`xcsave-native`（Debug / Release）
- 完整局域网 Scheme：`xcsave-native-lan`（Debug-LAN / Release-LAN）
- 应用 Target：`xcsave`；模块名：`XCSave`
- 单元测试 Target：`XCSaveTests`
- 最低部署目标：iOS 16；Swift 语言模式：5
- Bundle ID：`fun.xcsave`
- 本机库位置：`Frameworks/XCSaveEngine.xcframework`

正式版本从仓库中心清单 `desktop-wails/beta/channel.json` 同步到 `Config/Version.xcconfig`；本目录不会自行升版。增加 Swift/ObjC 文件或更新版本后，在仓库根目录运行：

```sh
python3 mobile-native/ios/scripts/generate_project.py
python3 mobile-native/ios/scripts/generate_project.py --check
```

脚本直接生成 Xcode 工程，无需 XcodeGen 或 CocoaPods。原生目录自带完整 AppIcon、BrandIcon、许可和测试资源；独立源码包没有旧 Wails 资源目录时，脚本复用本目录已有资产。

Mac 构建先按根目录原生构建脚本生成 XCFramework，再用 Xcode 打开工程。未签名模拟器构建示例：

```sh
xcodebuild -project mobile-native/ios/xcsave-native.xcodeproj \
  -scheme xcsave-native -configuration Debug \
  -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath mobile-native/ios/DerivedData \
  CODE_SIGNING_ALLOWED=NO build
```

测试应选择真实可用的模拟器 destination，然后执行同一 Scheme 的 `test`。`Tests/CoreTests.swift` 提供 7 项测试，覆盖深链、64 位整数、文件名边界、导入/导出原件保护、下载摘要失败、URL 边界和编译引擎的两项合成工作区。1.0.74 这组 XCTest 已在 iOS 26.5 模拟器执行通过。 测试游戏工作区为合成输入，不是真实用户存档。

`Tests/CancellationRegistryTests.swift` 另有 4 项纯注册器测试：取消先于注册不创建任务、同一操作的全部任务被取消、任务清理不撤销取消标记、取消历史有界且重复取消不挤出记录。`Package.swift` 仅包含这个 Foundation 注册器，可在有 Swift 5.9+ 工具链的环境运行 `swift test --package-path mobile-native/ios`，无需 SwiftUI 或 XCFramework。1.0.74 已在 Mac 执行这 4 项 SwiftPM 测试通过。

## 原生界面与流程

底部导航为首页、存档、设备、模块、我的。系统字体、浅深主题、安全区、导航、搜索、表单、键盘、文件选择器与分享面板由 iOS 呈现；iPad 分享有明确的 popover 锚点。取消分享只关闭界面，不记录“保存成功”。

设备页显示三个操作阶段、清楚的当前状态、保留副本说明与可展开的连接诊断；无响应不会被当作已经拒绝权限。单播诊断展示实际发送、接收及解析计数，错误限制数量和长度，不展示服务凭据或完整网络包。

账号支持邮箱密码登录、验证码登录、邮箱注册、重置密码、退出及验证邮箱注销。仅会话保存在 Keychain，不保存密码；旧请求的 401 不会清掉后来建立的新会话。

普通文件按副本导入，上限 512 MiB。导入、校验和参数文件准备在后台执行；SHA-256 校验失败不提交文件。可修改名称、备注、收藏，按文件名/备注检索，并通过系统分享导出。下载社区文件同时核对服务记录的长度与 SHA-256。

模块使用原生 v1 表单或 v2 分页界面，提供分类、搜索、筛选、数值/开关/选项/多选、目录选项、系统文件/文件夹选择、撤销重做、修改记录、保存及导出。JSON 整数先按 Int64/UInt64 解码并原样编码，不经 Double 舍入只读或未知整数。编辑器只由明确关闭或确认放弃释放；临时 Picker/Sheet 不销毁草稿。传回前需保存并关闭编辑器。

## PS5 与存档服务

完整局域网模式的设备流程包含发现或手动填写主机、按主机/固件配对、读取用户/游戏、下载该用户所选游戏的完整目录、建立工作区、原生编辑、传回改动预览及确认。完整目录保留原始 metadata 大小关系，避免部分目录被冒充成可传回的完整游戏。标准模式只提供指定私有 IP 的单播诊断，不启用广播发现、配对、主机目录与存档下载或传回。

下载得到的原加密文件和工作副本分开保存；编辑器通过 `backupId` 绑定已注册副本，保存结果会进入传回预览。`packPath` 的分享文案是“原始工作区包”，不把这个解包工作区 ZIP 称为完整加密主机原件。

SaveNexus(CN) 使用独立设备授权、到期/续期管理、磁盘 multipart、分片上传、真实任务轮询及结果下载。普通文件处理合计 512 MiB；主机回调允许单个输入到 1 GiB，实际完整 multipart 仍受服务上限约束。初始化与完成请求不盲目重试，仅同一上传 ID 的同一分片按策略重试。结果最多 1 GiB。

CDN 分片与结果使用单独无 Cookie 的客户端，只发一次性 ticket；不转发 Bearer、Worker Key、Moon Session、Origin 或 Range。结果先读原站 HEAD，核对 CDN 的 Proof/no-store、长度和 ETag，再提交完整新文件。业务拒绝不会被当作传输成功。

服务回调在后台线程等待独立异步 Task，主线程不执行 Semaphore 等待。操作取消按 operationId 取消对应网络 Task。传回的预占、主机确认、回执、取消及失败恢复由协议核心按实际状态控制；可重试已确认回执，显式释放未确认预占，不伪造主机成功。

空闲设备页不反复扫描目录；仅进行中的本机操作按 500 ms 更新状态。

## 旧版数据

“存档 → 复制旧版存档”仅从本应用已有 `Application Support/profile/mobile-documents` 验证并复制普通导入文件，以旧 ID 去重，保留原创建时间；不移动或删除旧件。旧钥匙串引用不拼接或破解，需重新登录。

设备页只读列出 `Application Support/saves` 的旧主机备份。完整 ZIP 导出由协议核心写入 `native-console/exports`，直接交系统分享，不受普通文件库 512 MiB 导入限制。旧包缺少新格式的来源基线时不会被伪装成可传回副本。

## Apple 签名与实际网络条件

未签名构建不需要在源码包中放证书或密码。真机安装、IPA 分发需要持有者自己的 Apple Team、证书及 Provisioning Profile，本目录没有提供这些资料。

工程保留 `NSLocalNetworkUsageDescription`，签名按两个明确模式分开：

| Scheme | 配置 | 用途 | 多播签名要求 |
| --- | --- | --- | --- |
| `xcsave-native` | Debug / Release | 账号、文件库、模块、存档服务、指定 IP 单播诊断 | 不申请多播 entitlement |
| `xcsave-native-lan` | Debug-LAN / Release-LAN | 上述功能和完整 PS5 流程 | `com.apple.developer.networking.multicast = true` 必须包含于对应 Profile |

默认使用标准模式，避免没有多播授权的 Team 在构建普通文件/模块功能时被无条件阻挡。完整模式保留原多播 entitlement；`XCSAVE_LAN` 编译条件和 `XCSaveLANEnabled` 配置同时启用，业务层也阻止标准模式调用完整主机流程。**选择完整模式不代表已经得到 Apple 批准。** 真机广播或多播需要相应授权与签名，本地网络隐私许可另由用户控制。[Apple 多播 entitlement 文档](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.networking.multicast)、[本地网络隐私说明](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy)

截图中的 `Missing Multicast Networking` 表明当前所选 Profile 不含所需 entitlement。若账号尚未获授权，需由账户持有者按 Apple 流程申请；若已获授权，则为 `fun.xcsave` 启用该 capability，重新生成并下载匹配 Team、App ID、证书及设备的描述文件，再由 Xcode 重新选择。截图不能证明账号是否已经批准，改 Team 名称、手动填 IP 或修改源码都不会向旧 Profile 添加授权。不要复用旧 ZIP 的 `DerivedData`、描述文件或手工改生成出的签名 plist。

Mac 可先执行无敏感输出的结构预检：

```sh
python3 mobile-native/ios/scripts/check-provisioning.py \
  --profile '/path/to/app.mobileprovision' --mode lan --bundle-id fun.xcsave
```

可加 `--team-id` 核对预期 Team；扩展的 Profile 应单独用其 Bundle ID 检查。其他平台只能通过 `--decoded` 读取已解码 plist。检查覆盖有效期、平台、Team/App ID 前缀一致性、Bundle ID 和 LAN 多播授权，不打印 Name、UUID、Team ID、设备列表或证书；它不会验证 Apple 信任链、证书私钥、设备注册或最终安装。合成预检测试为 `python3 mobile-native/ios/scripts/test-provisioning.py`。

标准模式的指定 IP 诊断只接受当前本机 Wi-Fi/以太网子网中的 RFC1918 或 IPv4 link-local 单播地址，严格拒绝域名、空值、广播/多播、网络边界及保守排除的 `.0` / `.255` 地址，不回落到广播。异常网段可用已授权的完整局域网构建排查。即使指定 IP 有响应，也不代表完整配对、主机监听和传回的所有网络要求已满足。保持应用在前台进行主机任务；实时状态展示不会让应用获得无限后台执行时间。

`Config/Signing.local.xcconfig.example` 可复制为同目录 `Signing.local.xcconfig`，填写自己的 `DEVELOPMENT_TEAM`，主 App 和扩展共同继承。该本地配置和密钥、证书、Profile 不会被打包。Mac 验证入口为 `python3 mobile-native/ios/scripts/verify-mac.py`；默认检查两个 Scheme 的未签名模拟器构建和扩展嵌入/版本/模式，`--release` 加入 Release 与 Release-LAN，`--test-destination 'platform=iOS Simulator,id=<UUID>'` 选择真正可用的模拟器执行 XCTest。Mac 编译与测试证据见 VALIDATION.json；实体设备和完整 PS5 流程仍需另行验证。

实时活动采用独立 WidgetKit 扩展 `fun.xcsave.liveactivity`，最低 iOS 16.2；App 仍以 iOS 16 为最低目标，通过可用性判断调用 ActivityKit。锁屏展示由系统控制，灵动岛还需要支持机型和用户允许实时活动。仅用户启动的真实任务触发活动，显示阶段及整数百分比，不包含账号、IP、路径或服务凭据；异常状态提示回应用确认。此功能不依赖多播签名，不使用推送服务，也不会让主机传输无限后台运行。

详细签名分流与截图处理说明见仓库 [iOS 签名与局域网说明](../../docs/IOS-SIGNING-AND-LAN.zh-CN.md)。

## 已做与待做验证

本轮 Windows 侧以 Tree-sitter Swift 0.7.4 解析 26 个 Swift 输入，并检查生成工程一致性、版本、plist、资源、两套共享 Scheme、三项 Target、四套配置、共享模型成员及扩展嵌入关系。签名预检另有 9 项合成 Python 测试；这些检查不代表 SwiftUI 类型编译、XCTest 或真机运行通过。详细结果见 `VALIDATION.json`。

纯游戏引擎、纯 PS5 协调及模拟主机的端到端结果以根目录 `mobile-native/tests`、`mobile-native/consolecore` 与 `mobile-native/engine` 的执行记录为准。这些核心检查验证对应字节与副本行为；Mac 编译与模拟器测试另有记录，均不能代替实体 PS5/iPhone 验收。

已执行 Mac 编译、上述 XCTest 与 SwiftPM 测试；后续仍需 iPhone/iPad 实机交互及真实 PS5 与服务账号的存档回读、传回、断网/取消与待回执恢复验收。

打开工程前可运行 `python3 mobile-native/ios/scripts/prepare-xcode.py --team-id YOURTEAMID --open`。该入口补齐缺少的 XCFramework、检查平台 slices 并将 Team 写入本机 Signing.local.xcconfig；03-open-xcode.command 同样会先准备引擎再打开。不要将证书、私钥或本机签名文件加入交付包。

## 1.0.76 / 11527 界面与操作调整

首页改为四项快捷操作的工作台，存档支持全部/收藏筛选和左滑分享，详情先展示导出与编辑，设备页显示下一步并收起高级项，编辑页底栏提供撤销、重做、保存与分享。配色、边框和间距统一，保留深色、大字体与 iPad 自适应。

本版通过 26 项 Swift 输入语法与 Xcode 工程结构检查。上述 Mac 编译及 11+4 项测试属于 1.0.74，不代表本版新界面已通过类型编译或模拟器视觉验收；本轮 VM 启动受到宿主内存资源限制，尚待 Mac 复核。本机原 8 GiB VM 配置已恢复。

## 当前交付 1.0.79 / 11530：PS5 设备流程

设备页重写为搜索→点选主机→配对/读取目录→选择用户与游戏→下载副本。搜索无需先连接存档服务；配对与处理时再显示服务入口。没有响应提供重试、已知 IP 与应用设置，诊断、回执及旧版备份放入高级区域。切换主机清空旧目录归属与预览，下载必须先读取当前主机目录。

附近发现使用与电脑版一致的现有 PS5 UDP 协议，完整功能选择 `xcsave-native-lan` Scheme；可运行 `05-open-ps5-xcode.command` 准备并打开工程，然后在 Xcode 顶栏选择此 Scheme。标准 `xcsave-native` 仍只有指定 IP 诊断，点击附近搜索会明确说明版本限制。真机需要 Apple 已批准的 Multicast Networking Profile 与本地网络许可，不能靠打开系统开关或输入 IP 替代。

本版完整 LAN 的 Release-LAN/iphoneos 未签名编译通过，标准版 iOS26.5 模拟器 XCTest 12项通过（含切换主机清理/下载归属保护），主App及扩展版本与LAN模式检查通过。Windows版本/自检、26个Swift输入与工程结构、9项合成Profile测试及现有发现协议测试通过。没有实体PS5/真机搜索验收、签名IPA或上架；此前章节为历史记录，以当前VALIDATION.json为准。

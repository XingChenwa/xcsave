# xcsave SwiftUI 源码与 Mac 构建包



本包包含完整 iOS 工程、两项编辑器及完整 PS5 协调的独立本机库源码。此前 1.0.74 / 11525 已在用户授权的 Mac 虚拟机中使用 Xcode 26.5 / Go 1.27.5 编译普通版模拟器与完整局域网版真机目标，执行 11 项 XCTest 和 4 项 SwiftPM 测试通过。尚未在实体 iPhone / PS5 验收，也没有已签名可安装 IPA；具体版本和证据见 VALIDATION.json。

Mac 需安装 Xcode 及其命令行工具、Go 1.26 或更高版本、Python 3.10 或更高版本，并允许首次下载 Go 依赖。构建不需要 Node、Wails、CocoaPods 或 XcodeGen。

1. 解压到普通可写目录，先阅读 `mobile-native/ios/README.zh-CN.md`。
2. 运行 `01-build-simulator.command`，或在本目录终端执行 `python3 scripts/build-native-mobile.py ios --target simulator`。脚本先构建 `XCSaveEngine.xcframework`，再构建 SwiftUI 应用。
3. 需要设备未签名构建时运行 `02-build-device-unsigned.command`。
4. 运行 `03-open-xcode.command`：先检查或生成 XCFramework，再生成并打开工程；选择自己可用的模拟器执行 Scheme `xcsave-native` 的测试。请先将 ZIP 解压到 Mac 本地可写目录，勿直接从不允许执行的共享盘运行 .command。
5. 默认 `xcsave-native` Scheme 为标准模式，不要求多播签名，可先编译与使用账号、文件、模块、存档服务，并对同一局域网的指定私有 IP 做单播诊断。
6. 完整 PS5 流程使用 `xcsave-native-lan` Scheme 和 Debug-LAN / Release-LAN 配置。可运行 `04-build-device-lan-unsigned.command`，或执行 `python3 scripts/build-native-mobile.py ios --target device --network-mode lan`。未签名构建不能安装；真机还需要持有者自己的 Apple Team、证书、设备注册和包含 `com.apple.developer.networking.multicast = true` 的适用描述文件。

可复制 `mobile-native/ios/Config/Signing.local.xcconfig.example` 为同目录的 `Signing.local.xcconfig`，仅填写自己的 `DEVELOPMENT_TEAM`。主 App 与实时活动扩展继承同一 Team，不需要改生成工程的 Bundle ID。该本地文件、证书和 Profile 均不进入交付源码包。

也可在包根目录执行 `python3 mobile-native/ios/scripts/prepare-xcode.py --team-id YOURTEAMID --open`，将 YOURTEAMID 替换成自己的十位 Team ID。此入口只在缺少 XCFramework 时生成引擎，校验真机/模拟器 slices，并让主 App、扩展和测试共同继承本机 Team；不会创建证书或自动提交 App。重新生成工程前请把签名选择写入这个本机配置，避免只给一个 Target 选 Team。

完成引擎与工程准备后，在 Mac 运行 `python3 mobile-native/ios/scripts/verify-mac.py`，检查两个 Scheme 的未签名模拟器编译、嵌入扩展、版本及模式。加 `--release` 还会覆盖 Release / Release-LAN；需要运行 XCTest 时，加 `--test-destination 'platform=iOS Simulator,id=<可用模拟器 UUID>'`。本包附带检查工具，不表示已经在当前 Windows 环境执行了 Mac 验证。

若 Xcode 显示 `Missing Multicast Networking`，当前所选 Profile 没有此授权。普通功能可选标准 Scheme 继续编译；完整模式不能靠删除 entitlement、输入主机 IP 或手工编辑 Profile 解决。由账户持有者确认 Apple 账号授权，为 `fun.xcsave` 启用 capability 并重新生成 Profile；账号尚未获批则先按 Apple 流程申请。重新选 Profile 后可运行：

```sh
python3 mobile-native/ios/scripts/check-provisioning.py \
  --profile '/path/to/app.mobileprovision' --mode lan --bundle-id fun.xcsave
```

实时活动扩展的 Bundle ID 为 `fun.xcsave.liveactivity`，必须与主 App 使用相同 Team、保持版本一致，并有自己的适用描述文件；它不申请主 App 的多播 entitlement。主 App Profile 不能作为扩展 Profile 使用。详见 `mobile-native/ios/README.zh-CN.md` 的签名说明。

本机预检不读取开发者账号、不保存 Profile 或证书，也不证明 Apple 已授予账号权限、最终签名已通过或真机可用。主机任务应保持应用前台；灵动岛/锁屏实时活动的展示不提供持续后台网络执行权限。

版本来自 `desktop-wails/beta/channel.json`。源码清单 `NATIVE_IOS_SOURCE_MANIFEST.json` 记录逐文件 SHA-256，包外同名 `.sha256` 记录整包摘要。

账号、界面、文件和网络由 Swift 实现；独立 Go 库保留现有游戏编辑与 PS5 协议。合成档与模拟主机回归只证明核心库的对应流程，不代表手机及真实 PS5 已完成验收。

## 1.0.76 / 11527 界面与操作调整

首页改为四项快捷操作的工作台，存档支持全部/收藏筛选和左滑分享，详情先展示导出与编辑，设备页显示下一步并收起高级项，编辑页底栏提供撤销、重做、保存与分享。配色、边框和间距统一，保留深色、大字体与 iPad 自适应。

本版通过 26 项 Swift 输入语法与 Xcode 工程结构检查。上述 Mac 编译及 11+4 项测试属于 1.0.74，不代表本版新界面已通过类型编译或模拟器视觉验收；本轮 VM 启动受到宿主内存资源限制，尚待 Mac 复核。本机原 8 GiB VM 配置已恢复。

## 当前交付 1.0.79 / 11530：PS5 设备流程

设备页重写为搜索→点选主机→配对/读取目录→选择用户与游戏→下载副本。搜索无需先连接存档服务；配对与处理时再显示服务入口。没有响应提供重试、已知 IP 与应用设置，诊断、回执及旧版备份放入高级区域。切换主机清空旧目录归属与预览，下载必须先读取当前主机目录。

附近发现使用与电脑版一致的现有 PS5 UDP 协议，完整功能选择 `xcsave-native-lan` Scheme；可运行 `05-open-ps5-xcode.command` 准备并打开工程，然后在 Xcode 顶栏选择此 Scheme。标准 `xcsave-native` 仍只有指定 IP 诊断，点击附近搜索会明确说明版本限制。真机需要 Apple 已批准的 Multicast Networking Profile 与本地网络许可，不能靠打开系统开关或输入 IP 替代。

本版完整 LAN 的 Release-LAN/iphoneos 未签名编译通过，标准版 iOS26.5 模拟器 XCTest 12项通过（含切换主机清理/下载归属保护），主App及扩展版本与LAN模式检查通过。Windows版本/自检、26个Swift输入与工程结构、9项合成Profile测试及现有发现协议测试通过。没有实体PS5/真机搜索验收、签名IPA或上架；此前章节为历史记录，以当前VALIDATION.json为准。

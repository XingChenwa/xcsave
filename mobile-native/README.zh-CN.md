# xcsave 原生移动客户端



Android 手机服务监听控制 11004、数据 11005、发现 11006；主动搜索单独使用临时 UDP 源端口，PS5 目标端口保持原设置。端口方向及主动公告见 [Android 高端口说明](../docs/ANDROID-HIGH-PORTS.zh-CN.md)，平台选网与诊断见 [安卓发现修复](../docs/ANDROID-DISCOVERY-REPAIR.zh-CN.md)。

Android 客户端使用 Kotlin 和 Android 原生控件；iOS 客户端使用 Swift、SwiftUI 与系统文件面板。页面、导航、账号、文件库和 SaveNexus HTTP 由各端原生代码负责。手机应用不启动 Wails，不加载网页前端或通用模块解释器。

已有游戏编辑器与 PS5 协议作为独立本机库保留：`engine/enginebridge` 通过绑定接口给 Kotlin/Swift 返回结构化数据，`consolecore/` 复用现有纯 PS5/文件格式代码。库不持有云账号令牌；需要存档服务时回调原生客户端的 `SaveService`。这样保留已验证的协议与存档校验，同时让两端使用各自的系统 UI。

```mermaid
flowchart LR
  A[Android · Kotlin 原生界面] --> E[本机引擎接口]
  I[iOS · SwiftUI] --> E
  A --> H[xcsave HTTPS API]
  I --> H
  E --> G[GTA 标准编辑器 / 仁王 3]
  E --> P[PS5 协议与工作区]
  P --> C[原生 SaveService 回调]
  C --> N[SaveNexus / CDN]
  P --> PS[局域网 PS5]
```

## 源码与入口

| 目录 | 内容 |
| --- | --- |
| `android/` | Android Studio / Gradle 工程，Kotlin 原生 UI、安全存储、文件库、服务客户端、设备向导及前台任务 |
| `ios/xcsave-native.xcodeproj` | 可由 Xcode 打开的原生工程，shared scheme 为 `xcsave-native` |
| `ios/XCSave/` | SwiftUI 页面、URLSession、Keychain、文件库、原生编辑器、设备与服务状态 |
| `engine/` | 绑定接口、已编译游戏引擎、原工作副本不改写与导出测试 |
| `consolecore/` | PS5 配对、目录、下载、预览、传回、回执、取消与旧备份访问 |
| `contracts/` | 现有三源接口、凭据边界、迁移说明与功能覆盖 |
| `tests/` | 本机 HTTP 契约服务、纯协议模拟主机与完整链路测试 |

内置编辑器为 GTA VI 标准编辑器和仁王 3，原引擎版本分别为 1.1.2 和 1.0.3。Save Garage Python 网页模块本次仍只在桌面端运行，不将桌面解释器或可下载代码放进手机。

## PS5 完整流程

原生设备向导覆盖发现或指定 IP 查找、配对、读取用户与游戏、选择条目下载、服务处理为工作副本、原生模块编辑、修改预览、用户确认传回，以及主机确认后的服务回执。取消与失败不显示成功；未确认的预占可以显式放弃，已由主机确认的记录只能补交回执，不能当作未使用释放。

下载原文件、原始解包结果和可编辑工作副本分别保存。编辑器通过 `backupId` 打开该备份的受控工作副本，保存与传回预览读取相同文件。普通文件库导入的工作区仍先克隆，避免直接修改用户导入的原件。预览绑定文件摘要和有效期，文件或同槽元数据变动后拒绝沿用旧确认。

Android 长任务使用用户启动的 `dataSync` 前台服务和通知取消，结束后释放 Wi-Fi/唤醒锁。iOS 显示前台要求并处理后台到期取消；不承诺系统允许任意时长的后台主机传输。iOS 真机广播需要实际具备相应本地网络权限及 Apple 允许的 multicast entitlement，声明权限本身不等于已经取得签名授权。

## 构建

客户端版本由 `desktop-wails/beta/channel.json` 统一管理。按根目录 AGENTS.md 在正式交付时只升一次，再构建所有目标。旧 Wails 移动构建脚本保留为 `scripts/*wails*legacy.py` 供历史参考；默认入口已切换到原生客户端。

```powershell
# Android 开发构建：需要 JDK 17、Android API 36 与 NDK
python scripts/build-mobile.py android --debug --sdk-root <SDK路径>

# 本机已缓存依赖时
python scripts/build-mobile.py android --debug --offline --sdk-root <SDK路径>

# Windows 上生成完整 SwiftUI / 本机库的 Mac 构建输入
python scripts/package-ios-mac.py
```

macOS 上解压交付包后运行 `01-build-simulator.command`，或使用 `python3 scripts/build-native-mobile.py ios --target simulator`。设备未签名构建使用 `02-build-device-unsigned.command`；在真实设备安装需要持有者在 Xcode 中选择 Apple Team 和适用的描述文件。库由固定版本 Go Mobile 工具生成，客户端不需要 Node、WebView 或桌面应用运行。

Android 开发包继续使用原开发签名与应用标识 `fun.xcsave`，正式签名使用持有者已有密钥。iOS 使用同一 Bundle ID / Team 来保留升级路径。不要为解决签名冲突而先卸载旧版；先核对签名并保留存档。

## 数据与验证

普通存档的旧版本私有目录可显式复制迁移，保留原件与时间。旧 `saves` 主机备份提供只读识别和完整 ZIP 导出，不盲目重建来源、丢弃已有修改或伪造可传回基线。新账号存储不解析旧 Wails 安全存储引用，需要重新登录 xcsave 并授权 SaveNexus；本机文件不依赖登录。

回归包括真实 Kotlin HTTP 客户端对本机三源服务、两个游戏引擎实际编辑保存导出、PS5 配对与目录、延迟选择下载、同副本编辑和完整反向传回、回执故障恢复、取消与旧资料导出。测试使用合成档和本机模拟主机，不连接真实 PS5、不发送线上处理任务。

Windows 可实际构建和验证 APK 签名/包体，并执行本机协议回归；Swift 语法、Xcode 结构检查不代表已经完成 Mac 编译。Android/iOS 真机文件面板、系统权限、前后台、真实服务授权及实体主机验收需分别记录，不能由 mock 成功替代。

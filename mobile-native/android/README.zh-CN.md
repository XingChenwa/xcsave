# Android 原生客户端



独立 Kotlin 客户端，UI 使用 Android 原生 View、系统文件选择器、系统分享与系统浅深色主题。主程序没有 Wails、WebView、HTML/JS 前端或解释器。已验证的游戏编辑器与 PS5 协议以独立本机 AAR 提供，保留既有实现，通过有界 JSON 调用；账号、文件库和 SaveNexus HTTP 由 Kotlin 执行。

## 功能

- 工作台、本地存档、游戏模块、设备与我的五区，原生表单/弹窗和 48dp 触控区域。
- 密码登录、验证码登录、邮箱注册、重置、注销与退出；只在 Android Keystore 保护的私有存储保存会话，不持久保存密码。
- 系统导入/导出/分享，普通文件最多 512MiB；旧 `filesDir/profile/mobile-documents` 明确复制导入，不移动旧件，保留时间并记录已迁移 ID。
- 两个内置游戏模块的标准编辑器 v1/v2：分类、受控分页/查询、原生字段、目录选择、系统文件/目录选择、条件控制、修改记录、撤销/重做、保存与工作区导出。整数使用 Long，后台不经过 JavaScript 数值转换。
- 完整 PS5 设备向导由 `console.*` 协议库状态驱动：发现、配对、用户/游戏、下载、工作副本、编辑、确认传回与服务回执。不会用上传云任务成功替代 PS5 接收确认。
- 安卓手机服务监听固定为控制 TCP `11004`、数据 TCP `11005`、发现 UDP `11006`，通过 `console.configure` 的 `localControlPort/localDataPort/localDiscoveryPort` 明确传入。主动搜索从所选局域网接口的系统临时 UDP 端口发出，PS5 目标端口仍属于主机信息。旧备份传回也使用当前手机配置，不从备份恢复本机监听端口；不会自动回退低端口。
- 每次主机网络操作前通过 Android `ConnectivityManager/LinkProperties` 选择非 VPN 的 Wi-Fi 或以太网，使用实际 IPv4/IPv6 地址与前缀，不要求互联网验证。向 `console.network` 提交 Network handle 后，由本机协议库绑定每个主机 socket；不改变账号及 SaveNexus 的进程默认网络。Wi-Fi/多播锁在发包前取得，按独立操作租约回收。设备页可复制最多 32KiB 的网络诊断，仅含网络/权限/发现收发信息，不读取会话存储。
- 配对/传输任务使用 dataSync 前台服务，用户可通过通知取消；保持 Wi-Fi/部分唤醒锁，任务结束或系统超时后释放。
- SaveNexus 独立设备授权、短会话续期、分片上传、CDN 临时票据/证明及回源、状态查询、结果下载。Hub Bearer、Nexus WorkerKey 和 CDN 的无凭据请求分别隔离。
- 云回调按 operationId 跟踪多个并发请求，取消会断开同一任务的全部连接；预占身份捕获于发送前，确认回执只能由原服务账号完成。
- 旧主机备份只读列出/导出完整 ZIP，直接通过已知 core exports 目录的只读 FileProvider 分享或流式写入用户选定位置，不通过普通 512MiB 文件导入路径。旧包不自动获得新传回资格。

## 构建

JDK 17、Android SDK 36、AGP 9.0.1、Gradle 9.2.1，使用 AGP 内置 Kotlin。AAR 由仓库统一构建脚本生成在 `app/libs/xcsave-engine.aar`。版本从 `desktop-wails/beta/channel.json` 读取，不在此独立递增。正式交付统一由仓库根版本流程准备。

```powershell
$env:JAVA_HOME='C:/Program Files/Java/jdk-17'
$env:ANDROID_HOME='<Android SDK路径>'
.\gradlew.bat --no-daemon :app:assembleDebug
```

开发 APK 位于 `app/build/outputs/apk/debug/app-debug.apk`。在现有工作区会优先复用 `dist/.android-mobile/debug.keystore`，保持与旧调试 APK 同证书，防止用户被迫卸载丢失私有数据。发布签名须通过 `ANDROID_KEYSTORE_FILE / ANDROID_KEYSTORE_PASSWORD / ANDROID_KEY_ALIAS / ANDROID_KEY_PASSWORD` 提供；release 不回退到 debug 签名。

本环境可离线使用已缓存依赖：`GRADLE_USER_HOME=D:/xcsave-desktop/dist/.gradle-mobile`，增加 `--offline --init-script D:/xcsave-desktop/dist/.mobile-toolchain/local-maven.init.gradle`。`build-tools/maven-proxy.py` 仅为首次缺少 Kotlin/JUnit 依赖时的本机开发辅助，不在 APK 中运行。

## 可复验检查

```powershell
python build-tools/test-native-http.py --offline --init-script D:/xcsave-desktop/dist/.mobile-toolchain/local-maven.init.gradle
.\gradlew.bat --no-daemon :app:lintDebug --offline --init-script D:/xcsave-desktop/dist/.mobile-toolchain/local-maven.init.gradle
```

HTTP 集成执行真实 Kotlin `AccountClient/SaveNexusClient`，使用仓库共享的三个独立回环测试服务，验证登录/验证码/me/注销、社区大小和 SHA、设备授权、分片、CDN 故障回源/证明、结果下载、会话隔离与安全存储失败撤回。普通 Gradle 单元测试在未显式配置 fixture 时跳过网络用例，不能把跳过当成通过；脚本明确注入仅本机 fixture，不存在生产离线回落。

取消回归覆盖同一 PS5 操作中的并发请求和单个请求结束后的其他请求继续可取消。APK 构建、签名、16KiB ZIP 对齐与包内无网页资源可以在本机核验；这不代表 Android/PS5 真机 UI 与实际用户存档已经验收。本环境没有已连接 Android 设备或模拟器，最终记录必须继续明确这一边界。

## 官方参考

- [AGP 内置 Kotlin](https://developer.android.com/build/migrate-to-built-in-kotlin)
- [系统文件访问](https://developer.android.com/training/data-storage/shared/documents-files)
- [局域网权限](https://developer.android.com/privacy-and-security/local-network-permission)
- [前台服务超时](https://developer.android.com/develop/background-work/services/fgs/timeout)

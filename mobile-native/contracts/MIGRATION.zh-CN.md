# 原生手机客户端的旧数据与账号

新客户端的宿主和 UI 使用 Kotlin / SwiftUI。已有游戏编辑器可以作为独立引擎库调用，账号、页面、网络和文件生命周期不再依赖 Wails 网页宿主。存档服务、xcsave 账号和存档文件仍是不同的数据边界。

## 已核对的旧目录

旧 Go 客户端由 Wails 取得系统沙盒根目录，再追加 `profile`。以下路径都是本应用自己的私有目录，不是其他应用的目录。

| 数据 | Android | iOS |
| --- | --- | --- |
| 系统导入的普通文件副本 | `filesDir/profile/mobile-documents/<32hex>/data` | `Application Support/profile/mobile-documents/<32hex>/data` |
| 普通文件元数据 | 同目录 `metadata.json`，`id/name/size/createdAt`，时间为 Unix 秒 | 同左 |
| 主机备份 | `filesDir/saves` | `Application Support/saves` |
| 模块数据 | `filesDir/profile/module-data` | `Application Support/profile/module-data` |
| 会话文件引用 | `filesDir/profile` 中的安全存储引用 | `Application Support/profile` 中的安全存储引用 |

新原生存档库采用自己的元数据格式。不能将“新目录为空”说成“旧存档已丢失”，也不能自动清理旧 `profile`、`saves` 或 `module-data`。

普通文件副本可以通过应用内显式迁移入口复制到新存档库：只枚举已知旧目录，验证 ID、文件类型、路径、无符号链接、512 MiB 大小限制及实际字节数；复制成功后记录旧 ID 到新 ID 的映射，重复执行跳过已完成记录。保留旧文件与元数据，不搬移、不删除、不把旧 ZIP 解压为可执行模块。

主机页提供 `console.legacyBackups` 和 `console.exportLegacyBackup`：只读已知同级旧 `saves`，识别 `schema:1` 的 download manifest，复制完整旧备份的原件、metadata 和 `local/`（含已编辑工作区/版本）到新 exports ZIP。不移动或删除旧数据，也不从旧已编辑副本重新生成基线。列表明确 `readOnly:true,canReturn:false`；来源不足的旧记录不能冒充新可传回备份。实现及合成数据导出回归见 `CONSOLE-API.zh-CN.md`、`../tests/ps5mock/`。

## 更新签名与安装标识

旧 Android 应用 ID 为 `fun.xcsave`。旧 Windows 构建脚本将 `ANDROID_USER_HOME` 指向 `dist/.android-mobile`，其中的开发签名与普通系统默认开发签名可能不同。新 APK 必须在交付前使用 `apksigner verify --print-certs` 比对旧包和新包的公开证书 SHA-256。正式发布继续使用持有者原签名，不生成新生产身份来冒充可覆盖更新。

同应用 ID、兼容签名和更高 versionCode 可以进行保留沙盒的覆盖安装，但旧数据仍需由新客户端识别。同应用 ID 而签名不一致时系统会拒绝安装；不要让用户直接卸载旧版来解决，这会删除私有存档。先保持旧版可用、从旧版导出，或交付明确分开的开发包。

iOS 继续使用持有者的同一 Bundle ID 和 Apple Team 来归档签名。不同 Team/应用标识、卸载重装或更换 Keychain access group 会影响沙盒和钥匙串，不应宣称自动保留。Windows 上的源码构建包不等于可安装 IPA，也不代表真机更新验证通过。

## 账号与服务重新连接

旧 Go 宿主将会话保存为 Wails 安全存储中的随机引用；新的 Keychain/Keystore 使用独立存储名称。新版不解析旧引用来绕过系统安全存储，也不搬运密码。用户重新登录 xcsave 邮箱账号，并在需要时重新授权独立的 SaveNexus 账号。相同服务器账号保留原 UID、公开编号与已有社区内容，不创建替代账号，不合并邮箱身份。

本机普通存档无需登录，退出登录/删除服务器账号不会删除存档副本。账号删除须使用当前邮箱的独立删除验证码，并在明确确认后调用既有接口。网络失败不能被写成账号已删除，取消分享面板不能被写成文件已保存。

## 尚需真机核对

交付应分别记录普通文件迁移、覆盖安装签名、Keychain/Keystore、文件选择/分享取消、旋转及前后台、Nexus 授权/续期和真实主机配对传输。编译成功、mock 响应或静态按钮均不能替代这些检查。

# 客户端 GitHub 交付

本仓库仅交付完整客户端与客户端构建依赖。`module-server/`、服务端部署脚本、服务器 `.env`、数据库、用户会话、存档、构建缓存、历史安装包、个人 Xcode 配置和签名材料不进入仓库。

架构和常用命令以根目录 README 为准。桌面界面通过 Wails 绑定调用 Go 宿主；共享协议库提供版本、下载、模块和标题数据；原生移动界面调用独立的 Go 本机库。业务 API 与软件更新独立：账号/商店仍连接原业务服务，版本及 Windows/macOS 安装包切换到 GitHub Releases。

客户端每次交付递增补丁号和十进制构建号一次。GitHub 构建使用已准备好的版本，在 Windows runner 执行：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows-installer.ps1 -Prepared
```

本机普通开发继续使用 `wails3 build`。未准备版本的本机 Windows 正式打包使用原命令（不带 `-Prepared`），由脚本自动升版。已经准备或构建失败重试时必须带 `-Prepared`，禁止重复升版和复用已发布包。

发布仅上传匹配当前标签的 Windows 安装器、macOS Universal ZIP/DMG 及对应 SHA-256。上传草稿后验证 GitHub asset 的大小和 digest，全部符合后公开；已有 Release 不覆盖。随后调用实际 Go 更新查询检查上一版、本版行为。Actions artifacts 包含 Android 开发包和 iOS 模拟器包，不把它们当作正式移动端发行。

原生 Android 正式签名和 iOS 真机发行仍需持有者签名。不要把私钥、证书、开发者账户或令牌写进源码；后续配置只能使用 GitHub 加密 Secrets / Environments。默认客户端更新匿名请求公开 Releases，不内置 GitHub 私有仓库凭据。

`1.0.90 / 11541` 的 Windows x64 与 macOS Universal 迁移安装包已上架原更新通道。旧桌面版可通过原有更新检查获取此版本，无需先从 GitHub 手动下载安装。原更新通道提供的包与 GitHub Releases 中的包大小和 SHA-256 完全一致；升级到此版本后，后续桌面更新通过 GitHub 获取。GitHub Releases 也保留手动下载入口。已验证旧版能发现更新，且 `1.0.90` 不重复提示。本次迁移版本未新增强制更新要求，历史版本已有的最低版本策略保持不变。

## 发布已验证构建

也可以在 Actions 运行 `Publish verified client build`，填入已完成 Windows/macOS 构建的运行 ID。工作流核对主分支来源、构建提交与两项构建结果，再下载该运行的原始安装包，创建指向构建提交的版本标签并发布。这种方式复用已经测试和校验的包，不重复构建或覆盖旧包。

CI 元数据验证使用 runner 的临时凭据避免共享出口的匿名 API 限额，凭据仅注入临时 Go 测试传输层，不进入客户端构建。客户端更新请求仍为匿名，发布后另从独立网络核对匿名更新发现。重复验证已公开的版本只检查原文件，不覆盖安装包或修改已发布内容。

> 当前 GitHub 构建与更新流程见 [GitHub 客户端交付](GITHUB-CLIENT-RELEASES.zh-CN.md)。下文旧 API 上架说明仅用于迁移历史已安装客户端。

# xcsave 客户端版本与 Windows 发布

客户端使用独立的 [版本清单](../desktop-wails/beta/channel.json)。每轮客户端交付将补丁号和十进制构建号各加 1。构建号至少保留四位，Windows 版本资源的第四段使用其十进制值。

规则示例：`1.0.0 / 11451` → `1.0.1 / 11452` → `1.0.2 / 11453`；实际当前版本以 [`beta/channel.json`](../desktop-wails/beta/channel.json) 为准。

更新接口比较三段软件版本。构建号用于定位具体程序。发布过的版本不能再次打包覆盖。客户端升级不改变服务端、外部模块或模块的最低宿主版本。

1.0.59 / 11510 起应用标识统一为 `fun.xcsave`，iOS 开发构建为 `fun.xcsave.dev`。旧安装包与历史记录仍保留原标识。移动系统会将新标识作为独立应用，旧应用数据不自动迁移；桌面默认资料与备份目录也改用新标识，原目录不会移动或删除。安装器只在新旧注册项指向同一程序路径时清理旧的卸载列表项。

1.0.64 / 11515 起，桌面默认存档目录调整为 `Documents/xcsave/save`，目录名与应用标识独立管理。应用标识和资料目录仍为 `fun.xcsave`；已保存的自定义存档路径继续生效，原目录文件不会移动或合并。

1.0.65 / 11516 起，使用默认目录时，存档库与工作区还会识别 `Documents/fun.xcsave/save` 和 `Documents/com.xiaohaweb.save/save` 中的已有备份。新下载写入 `Documents/xcsave/save`，不搬动或覆盖旧文件；显式自定义目录保持自己的扫描范围。

## 构建

日常调试在 `desktop-wails` 运行 `wails3 build`。正式交付在仓库根目录运行以下命令。

```powershell
node --test scripts/client-version.test.mjs
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows-installer.ps1
node scripts/client-version.mjs --check
```

默认打包会自动升版一次，同步 Go、Wails、Windows 主程序、NSIS 和其他平台清单。脚本检查主程序 `-version` 和 Windows 版本资源。校验成功后才把暂存安装包移到目标文件名，同名文件会阻止打包。

- 需要指定版本时（例如 0.1.29 / 0129 之后的 1.0.0 / 11451），先运行 `node scripts/client-version.mjs --set <版本> <构建号>`，再用 `-Prepared` 打包。版本号和构建号都必须高于当前值，之后恢复每次各加 1。
- 升版后构建中断，可在同一命令末尾加 `-Prepared` 重试。已生成安装包后如需修改客户端，应开始下一次交付。
- 分开构建时先执行一次 `node scripts/client-version.mjs --next`，构建主程序后用 `-SkipBuild -ExecutablePath <exe路径>` 打包。这个选项只接受与清单完全一致的预构建程序。
- 主程序保存在 `desktop-wails/bin/release-<build>/xcsave.exe`。安装器位于 `dist/xcsave-v<version>-windows-amd64-setup.exe`。同名 `.sha256` 保留这个版本的摘要，`dist/SHA256SUMS-windows-installer.txt` 指向本地最新构建。
- 应用标识和单实例 ID 为 `fun.xcsave`，默认安装到 `%LOCALAPPDATA%\Programs\xcsave`，数据目录为 `%APPDATA%\fun.xcsave\profile`。安装器请求客户端自动退出；遇到未保存编辑或正在运行的任务时保留现场，完成操作后重试。0.1.28 及之前的旧客户端不识别退出请求，需要在首次升级时自行退出一次。

## 上架与验证

0.1.28 起，安装器注册的 `xcsave://modules/<模块ID>` 可以打开客户端模块商店并定位该模块。首次启动和正在运行时均可接收，下载仍由用户在客户端确认，需要登录时在客户端提示。链接只接受模块 ID，不接受下载地址、命令、文件路径或登录令牌；不会自动安装或运行模块。旧的 `xcsave://open` 继续只显示窗口。

官网会显示“在客户端中下载”、打开请求提示及重试入口，公开安装包至少为 0.1.28 时才推荐它用于此流程。浏览器可能要求用户允许打开客户端。若只唤起窗口，应先安装新版客户端。0.1.29 / 0129 起产品名称为 xcsave，主程序为 xcsave.exe，通道为 stable。应用标识与现有数据目录保持不变，不迁移其他旧应用的数据。该轮按用户要求只交付本地安装包，不上架。

0.1.29 起支持 `xcsave://saves/<48 位存档 ID>`。官网存档页登录后可直接下载 ZIP，也可以打开客户端详情，由用户确认下载、登录和选择替换目标。审核人员仍可在后台检查原包。

安装目录包含 xcsave.exe、uninstall.exe、licenses/LICENSE.txt 与 licenses/NOTICE.txt。前端与运行资源内嵌在程序中；用户存档、模块和配置属于独立数据目录。安装器不再交付 SOURCE-SECRETS-NOTICE.txt、VERSION.txt 或开发 Markdown，升级只清理已知旧交付文件，卸载保留用户额外文件与数据。

构建不会自动推送到线上。通过[管理中心](https://savexq.xcsave.fun/yuanshen)登记 Windows x64 安装包，核对版本、大小和 SHA-256 后上架。网站提供的手动安装文件与应用内更新使用同一份安装包。

管理中心的「软件更新 → 更新方式」可逐版选择。非强制更新每次启动在右下角提示一次，关闭提醒只对本次运行有效。若客户端低于最低可用版本，或仍落后于已生效的强制更新，需安装最新版后继续使用。已收到的强制策略会保留到检查成功或版本升级，检查失败可重试。软件更新始终允许访客下载。

验证 `https://api.xcsave.fun/v2/app-updates` 时携带 `current`、`channel`、`os=windows`、`arch=amd64`。分别用上一版和当前版查询，确认上一版能发现新版，当前版不会重复提示。下载返回的 `release.downloadUrl` 并与本地安装包核对 SHA-256。旧地址 `https://saveapi.xiaohaweb.com/v1/app-updates` 仅由服务端继续兼容已安装的老客户端。

以下示例在 Windows 上模拟从 0.1.2 升级。下一次上架后，将环境变量中的上一版本改为实际版本。测试会在临时目录下载并校验安装包，不会启动安装程序。

```powershell
cd desktop-wails
$version = (Get-Content -Raw -Encoding UTF8 beta/channel.json | ConvertFrom-Json).version
$env:XCSAVE_LIVE_STORE_URL = 'https://api.xcsave.fun'
$env:XCSAVE_LIVE_PREVIOUS_VERSION = '0.1.2'
$env:XCSAVE_LIVE_INSTALLER = (Resolve-Path "../dist/xcsave-v$version-windows-amd64-setup.exe").Path
go test . -run '^TestLiveDistributionReadOnly$' -count=1 -v
```

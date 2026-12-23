# xcsave Public Core

可独立构建的本地文件与主题界面，使用 Vue 3、TypeScript、Go 和 Wails 3。

这是根据项目所有者确认的范围整理的**开源候选源码**，只包含通用界面、主题与普通文件管理。它由原项目 1.0.38 阶段拆分整理，版本标识为 `public-core-dev`；不是完整客户端 1.0.45 的源码或安装包。尚未上传 GitHub。

## 功能

- 使用系统对话框选择本地目录，浏览、搜索和打开文件夹。
- 只读预览不超过 512 KiB 的 UTF-8 文本。
- 按源目录分别存放 ZIP 备份，以及导出普通文件夹 ZIP。
- 跟随系统或手动选择中英文、浅色和深色。
- 修改颜色、导航文字、本地背景图，导入和导出主题 JSON。

此目录不包含服务端、数据库、部署脚本、SSH/Tunnel 配置、服务器登录资料、账户授权数据、真实用户存档或原仓库 Git 历史。也不提供受保护存档的解密、重签、账号转换或改区功能。仅保留项目所有者同意公开的官网、API 和更新域名，见 `frontend/src/public-config.ts`。

## 构建与验证

最低 Go 版本为 1.26，本次验证使用 Go 1.27.4、Node.js 26.13.1 及 npm，Wails 版本固定于 `go.mod`。Windows 桌面运行需要 WebView2。其他系统需要相应的 Wails 原生构建环境；本候选版的原生构建和自检仅在 Windows 验证。

在此目录执行：

```powershell
npm --prefix frontend ci
npm --prefix frontend test
npm --prefix frontend run build
go test ./...
New-Item -ItemType Directory -Force build | Out-Null
go build -tags production -trimpath -o build/xcsave-public-core.exe .
.\build\xcsave-public-core.exe -version
.\build\xcsave-public-core.exe -selftest
```

`Taskfile.yml` 提供同等任务。前端绑定已包含在源码内；修改 Go 的公开方法后，可以使用与 `go.mod` 匹配的 Wails 3 CLI 执行 `wails3 generate bindings -ts -i -clean=true`，然后重新构建前端。

只查看浏览器演示：

```powershell
npm --prefix frontend run dev
```

打开终端显示的本地地址并加上 `?demo=1`。演示目录和归档结果均为虚构数据，浏览器演示不会备份本机文件；实际文件操作需运行桌面程序。程序不自动请求公开服务地址，点击官网按钮时才交给系统浏览器打开官网。

## 本地数据

主题与语言保存在本地 WebView 存储。所选背景图片嵌入主题数据，不上传服务器。备份位于系统用户配置目录下的 `xcsave-public-core/backups/folder-<目录摘要>/`；每次创建新的 ZIP，不覆盖旧备份。可使用 `XCSAVE_PUBLIC_DATA_DIR` 指定候选版自己的数据位置。

归档会拒绝源目录中的符号链接和特殊文件；如果文件在归档期间变化，会删除本次不完整的归档并报错。目录浏览最多 10,000 个条目，文本预览限制 512 KiB。程序不提供文件删除、覆盖、文本编辑或 ZIP 解压。

## 主题

`examples/themes/` 包含纯颜色主题示例。格式为 `xcsave-public-core-theme`，`version` 为 `1`，与完整客户端主题包格式独立。

允许的颜色字段为 `accent`、`bg`、`surface`、`text`、`muted`、`border`，只接受六位十六进制颜色；文字字段为 `files`、`themes`、`settings`、`tagline`，按纯文本显示。背景只接受本地 PNG、JPEG、WebP 数据，不执行主题脚本、HTML 或任意 CSS。选择图片上限 8 MiB，导入主题文件上限 12 MiB。

## 公开前检查

请将候选源码 ZIP 解压到一个新的空目录，单独初始化新仓库。不要把原项目的 `.git`、备份、构建结果、用户数据或部署文件复制进来。`.gitignore` 只影响未追踪文件，不能清除已有提交中的信息。

源码归档提供 `SOURCE_MANIFEST.json`，记录本次纳入文件的大小与 SHA-256。审计结果是本次范围内的模式扫描与构建验证，不是对未来修改或所有潜在秘密的保证。

## 许可

项目代码沿用 GNU GPL v3，全文见 `LICENSE`。第三方依赖保持其各自许可，见 `NOTICE` 和 `third_party/`。候选源码不附带原项目的第三方角色图片、游戏图片或粉丝主题素材。

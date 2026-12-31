# 用 AI 把存档编辑器迁移到 xcsave

已经有一个能用的存档编辑器（命令行工具、网页、桌面程序或一组脚本）时，可以让 AI 编程助手把它改造成 xcsave 模块。Claude Code、Cursor、Codex、Copilot 这类能读写整个项目的助手都适用。下面的提示词可以直接复制，把尖括号里的内容换成自己的信息。

**AI 负责协议适配这类重复工作，存档格式是否正确由你负责。** AI 没见过你的游戏存档，它会按源码里的逻辑去写，也会在缺少依据时编造范围和偏移。每一步都要用真实样本验证，不要跳过第 4 步。

## 迁移什么，不迁移什么

只迁移编辑功能。下载、解密、加密、备份和传回主机已经由 xcsave 完成，原编辑器里对应的部分应当删掉，而不是搬过来。

| 原编辑器里的部分 | 处理方式 |
| --- | --- |
| 存档解析、字段读写、校验和与封装 | 保留，这是模块的核心 |
| 编辑界面 | 换成 xcsave 的标准编辑器或表单；想保留原网页界面时用内嵌网页 |
| PS5 连接、配对、传输 | 删除，由 xcsave 提供 |
| 存档服务登录、解密、加密、重签 | 删除，由 xcsave 提供 |
| 备份管理、下载记录、自动更新、托盘 | 删除，由 xcsave 提供 |
| 打开系统浏览器、弹窗、新标签 | 删除，模块不允许这样做 |

## 开始之前

1. **确认许可。** 迁移别人的编辑器前，先读它的许可证。GPL 等许可要求保留署名、公开修改后的源码并沿用同一许可。在 `module.json` 的 `authors` 里写上原作者，`license` 与原项目保持一致。
2. **准备样本。** 每种支持的格式至少一份解密后的存档，不含个人账号信息。再准备一份用原编辑器改过的存档，用来对比结果。
3. **把资料交给 AI。** 原编辑器源码、xcsave 的开发文档和一个官方示例。AI 读不到这些内容时，会按自己的想象去写接口。

下面是文档的 Markdown 原文和示例包的链接，每一步的提示词里都已经带上。Markdown 原文比网页更适合 AI 阅读。

| 资料 | 链接 | 用途 |
| --- | --- | --- |
| 接入与上架 | <https://xcsave.fun/docs/developer-guide.md> | 清单字段、环境变量、打包和上架流程 |
| 标准编辑器 | <https://xcsave.fun/docs/STANDARD-EDITOR.zh-CN.md> | 标准编辑器的接口和字段约定 |
| 标准编辑器 v2 | <https://xcsave.fun/docs/STANDARD-EDITOR-V2.zh-CN.md> | 数据量大、需要分页或动作按钮时使用 |
| 内置表单 | <https://xcsave.fun/docs/NATIVE-FORM.zh-CN.md> | 只有一页设置时使用 |
| 内嵌网页 | <https://xcsave.fun/docs/EMBEDDED-WEB.zh-CN.md> | 保留原有网页界面时使用 |
| Host Bridge | <https://xcsave.fun/docs/HOST-BRIDGE.zh-CN.md> | 工作区目录、格式识别、写回和传回 |
| 清单格式 | <https://xcsave.fun/docs/module.schema.json> | `module.json` 的字段定义 |
| 标准编辑器示例 | <https://xcsave.fun/docs/standard-editor-demo.zip> | 可运行的参考实现，鉴权和 HTTP 处理可以照抄 |
| 分页编辑器示例 | <https://xcsave.fun/docs/paged-editor-demo.zip> | 标准编辑器 v2 的参考实现 |
| 内置表单示例 | <https://xcsave.fun/docs/native-form-demo.zip> | 内置表单的参考实现 |
| 内嵌网页示例 | <https://xcsave.fun/docs/external-module-demo.zip> | 内嵌网页和 Host Bridge 调用的参考实现 |

有些 AI 助手不能联网，或者打不开 ZIP。这种情况下把上面的文件下载下来，和原编辑器源码放在同一个项目目录里，再把提示词里的链接换成本地路径。

## 选择界面模式

| 原编辑器的样子 | 建议 | 清单 `ui` |
| --- | --- | --- |
| 多个分类、多个存档槽，字段是数值、开关、下拉 | [标准编辑器](STANDARD-EDITOR.zh-CN.md) | `editor` |
| 上万条数据，或者有“补满”“解锁全部”这类操作 | [标准编辑器 v2](STANDARD-EDITOR-V2.zh-CN.md) | `editor` |
| 只有十几个设置项 | [内置表单](NATIVE-FORM.zh-CN.md) | `form` |
| 已有网页界面，带图表、地图或 3D 预览 | [内嵌网页](EMBEDDED-WEB.zh-CN.md) | `web` |
| 命令行转换工具，没有界面 | 后台任务，或用表单包一层 | `none` 或 `form` |

拿不准时选标准编辑器。界面、搜索、撤销重做和保存都由 xcsave 提供，AI 要写的代码最少，出错的地方也最少。

## 第 1 步：让 AI 读懂原编辑器

先要方案，不要代码。这一步能看出 AI 是否真的理解了存档格式。

```text
我要把现有的存档编辑器迁移成 xcsave 的外部模块。这一步只做分析，不要写代码。

请先阅读：
1. 原编辑器源码：<目录或仓库地址>
2. xcsave 开发文档（Markdown 原文，请逐个打开读完）：
   - 接入与上架：https://xcsave.fun/docs/developer-guide.md
   - 标准编辑器：https://xcsave.fun/docs/STANDARD-EDITOR.zh-CN.md
   - 标准编辑器 v2：https://xcsave.fun/docs/STANDARD-EDITOR-V2.zh-CN.md
   - 内置表单：https://xcsave.fun/docs/NATIVE-FORM.zh-CN.md
   - 内嵌网页：https://xcsave.fun/docs/EMBEDDED-WEB.zh-CN.md
   - Host Bridge 与工作区：https://xcsave.fun/docs/HOST-BRIDGE.zh-CN.md
   - module.json 字段定义：https://xcsave.fun/docs/module.schema.json
3. 官方示例（ZIP，内含 module.json 和 server.py）：
   https://xcsave.fun/docs/standard-editor-demo.zip

打不开某个链接时直接告诉我，不要凭印象补全文档内容。

然后给出迁移方案，包含：
- 原编辑器读取和写入哪些文件，如何识别格式（文件头、版本号、校验和、加密或压缩）。
- 可以编辑的值有哪些，各自的类型、取值范围和相互约束，并指出源码里的依据。
- 建议的界面模式（editor / form / web / none）和理由。字段超过 4096 个，或者需要分页、
  动作按钮时，使用标准编辑器 v2。
- 分类、存档槽和字段的划分草案，以及字段 id 的命名规则。
- 哪些代码可以原样复用，哪些要重写。
- 原编辑器里属于连接主机、解密加密、备份、更新的部分，这些由 xcsave 提供，列出来准备删除。
- 原项目的许可证，以及再发布时要履行的义务。
- 你不确定、需要我确认或补充样本的地方。

约束：不要猜测存档格式。源码里找不到依据的内容，明确标为“未确认”。
```

逐条核对方案里的“依据”。AI 说某个字段是 32 位整数、范围 0 到 999999 时，打开它指出的那行源码看一眼。

## 第 2 步：生成能启动的模块骨架

先用假数据把接口跑通，再接真实解析。这样出了问题能分清是协议没对上，还是存档没读对。

```text
按确认过的方案生成一个 xcsave 外部模块，目录名为 <模块 id>。这一步只做骨架，数据先用内存里的假值。

接口以这些文档为准，与下面的要求有出入时以文档为准并告诉我：
- 标准编辑器：https://xcsave.fun/docs/STANDARD-EDITOR.zh-CN.md
- 数据量大或需要动作按钮时：https://xcsave.fun/docs/STANDARD-EDITOR-V2.zh-CN.md
- 清单字段：https://xcsave.fun/docs/developer-guide.md
  和 https://xcsave.fun/docs/module.schema.json
- 参考实现：https://xcsave.fun/docs/standard-editor-demo.zip

module.json
- schemaVersion 为 1，apiVersion 为 2，id 为 "<模块 id>"，version 为 "1.0.0"。
- ui 为 "editor"。minHostVersion 为 "0.1.0"；使用标准编辑器 v2 时为 "0.1.20"。
- platforms 为 ["ps5"]，titleIds 为 <真实的 Title ID 列表>，workspaceMode 为 "required"。
- capabilities 为 ["edit", "inspect", "verify"]。
- authors 写明原作者和我，language 写实际使用的语言，license 与原项目一致。
- entry.type 为 "external"，command 和 args 指向后端程序，
  url 为 "http://127.0.0.1:{port}/"，openMode 为 "embedded"。

后端（语言：<语言>，尽量只用标准库）
- 只监听 127.0.0.1，端口取环境变量 XCSAVE_PORT。
- 每个请求都校验请求头 Authorization，它应当等于 "Bearer " 加上环境变量 XCSAVE_MODULE_TOKEN 的值，
  不匹配返回 401。
- GET /xcsave/editor 返回完整文档：schemaVersion、title、categories、values。
  每个分类有 id、slot、group、name、fields。GET 不写任何文件。
- POST /xcsave/editor 接收 {"workspaceId": "...", "values": {...}}：
  先核对 workspaceId 与环境变量 XCSAVE_WORKSPACE_ID 一致，再校验全部字段。
  成功返回与 GET 相同结构的新文档，失败返回 4xx 或 5xx 和 {"error": "具体原因"}。
- 请求和响应都是 UTF-8 JSON，单次不超过 1 MiB。不使用重定向。

禁止
- 不要调用系统浏览器、弹窗或新标签。
- 不要把令牌写进 URL、网页或日志。
- 不要硬编码端口、绝对路径或我电脑上的目录。
- 不要引入需要用户另外安装的依赖；确实需要时在 README 里写明。

最后写一段说明：怎样把这个目录放进 xcsave 的模块目录，在「模块商店 → 已安装」刷新并启动，
以及启动后应该看到什么。
```

在 xcsave 里装上并启动。能看到分类和假数据、保存后不报错，再继续下一步。启动超时先看「设置 → 客户端日志」里来源为“模块”的记录。

## 第 3 步：接入真实的解析和写回

```text
把假数据换成真实的存档解析和写回，复用原编辑器的这些代码：<要复用的文件或函数>。

工作区目录、格式识别和写回流程以这份文档为准，先读完再动手：
https://xcsave.fun/docs/HOST-BRIDGE.zh-CN.md

找到存档
- 从环境变量 XCSAVE_WORKSPACE_PATH 读取工作区根目录，
  核对 workspace.json 的 id 与 XCSAVE_WORKSPACE_ID 一致。
- 遍历 workspace.json 的 images，按 titleId 过滤，用 根目录 / prefix / leaf 定位镜像目录，
  把整个目录交给解析器。
- 检查同一镜像里的 sce_sys/param.sfo。缺失或无效时说明是哪个文件，不要从别的镜像补。
- 没有工作区时提示用户选择备份，不要回退到其他存档，不要扫描别的备份。

读取
- 按文件头和结构校验识别格式，不要只看文件名、扩展名或存档服务的名字。
- 一个镜像可能有零条、一条或多条进度，不要把镜像数当成槽位数。
- 某个槽位未识别、暂不支持或校验失败时分别给出提示，其他槽位照常可用，该槽位禁止写入。
- 为每个文件记下相对路径、原始格式和内容摘要。

写回
- 写入前复核工作区 ID、同槽 param.sfo 和原文件摘要。文件已被其他程序改动时返回 409，
  提示重新打开。
- 先在临时文件里按原格式生成结果，重新解析并核对改动，通过后再替换目标文件。
  替换后回读失败就恢复原始字节。
- 只改用户编辑的数据。保留 sce_sys、未知文件和原目录结构，不要重建整个目录。
- 原编辑器会重算的校验和、长度字段和封装，这里同样要重算。
- 不要修改 workspace.json、环境变量 XCSAVE_WORKSPACE_PACK 指向的原始包或其他备份。

字段
- 字段 id 以英文字母开头，只含字母、数字、点、下划线、短横线，不超过 64 个字符，
  并加槽位前缀保证全局唯一。
- 类型、最小值、最大值和选项都取自原编辑器的校验逻辑。找不到依据的范围不要编造，
  把字段设为只读并说明原因。

完成后列出：复用了哪些原代码，改了什么，哪些行为和原编辑器不一样。
```

## 第 4 步：测试和自查

让 AI 写测试，但结果要你自己看。“不改动直接保存，文件逐字节相同”这一条最能发现问题。

```text
为这个模块写自动化测试并逐条自查。样本在 <样本目录>，里面没有个人信息。

测试
- 读取样本得到的每个字段值，与原编辑器读出来的一致。
- 不做任何修改直接保存，输出文件与原文件逐字节相同。
- 修改几个字段后保存再读取，只有这几个字段变了。
- 用原编辑器打开保存后的文件，能正常读取。
- 缺少 param.sfo、文件头不对、文件被截断、workspaceId 不匹配、令牌错误：
  各自返回明确的错误，并且没有写入任何文件。

自查，逐条回答“是 / 否 / 不适用”并给出代码位置
- 是否只监听 127.0.0.1，并使用 XCSAVE_PORT？
- 是否每个请求都校验了令牌？
- GET 是否完全不写文件？
- 是否有写到工作区和 XCSAVE_MODULE_DATA_DIR 以外的路径？
- 是否有地方输出了令牌或存档内容？
- 是否依赖了没有随包提供的运行时或文件？
- 是否还留着原编辑器里连接主机、解密加密、自动更新的代码？

然后生成 README.md（使用方法、依赖、测试方式、源码地址）和投稿说明。
投稿说明按 https://xcsave.fun/docs/developer-guide.md 里的“投稿说明模板”填写，
如实写明哪些只在本机测试过，哪些在真实 PS5 上验证过。打包要求也以这份文档的第 3 节为准。
```

测试全部通过后，在 xcsave 里用一份真实备份走完整流程：打开、修改、保存、停止、重新打开确认数值还在。传回主机前先确认有原始备份。**本机回读通过只说明模块能重新打开文件，游戏是否接受要在真实主机上验证。**

## 保留原有网页界面

原编辑器的网页界面想原样保留时，把第 2 步的提示词换成下面这段，第 3、4 步照常使用。

```text
按确认过的方案，把原编辑器的网页界面迁移成 xcsave 的内嵌网页模块，目录名为 <模块 id>。

先读完这些资料，与下面的要求有出入时以文档为准并告诉我：
- 内嵌网页：https://xcsave.fun/docs/EMBEDDED-WEB.zh-CN.md
- Host Bridge 与工作区：https://xcsave.fun/docs/HOST-BRIDGE.zh-CN.md
- 清单字段：https://xcsave.fun/docs/developer-guide.md
- 参考实现：https://xcsave.fun/docs/external-module-demo.zip

module.json
- 与标准模块相同，但 ui 为 "web"，minHostVersion 为 "0.1.0"。
- entry.url 为 "http://127.0.0.1:{port}/"，openMode 为 "embedded"，readyTimeoutSeconds 为 20。

后端
- 只监听 127.0.0.1 的 XCSAVE_PORT。GET / 在超时前返回 200 和 UTF-8 HTML，这个请求不能写入任何文件。
- 页面、脚本和样式都由这个后端提供，使用相对路径，不依赖外部 CDN。
- 读写工作区的接口由后端实现，校验请求来自同源页面。
- Host Bridge 的地址和令牌（XCSAVE_BRIDGE_URL、XCSAVE_BRIDGE_TOKEN）只留在后端，
  页面需要时通过后端转发，不要把令牌放进网页、查询字符串或日志。

页面
- 所有导航都留在当前页面内。不使用 window.open、target="_blank"、外部协议链接、
  顶层跳转和浏览器原生弹框。
- 区分“未关联存档”“文件不完整”“格式不支持”三种状态并分别提示。
- 页面自己处理草稿和保存提示。保存期间禁止重复提交，后端返回成功后才标记为已保存。
- 不要让用户在网页里再次上传存档文件，存档由后端从工作区读取。

删除原网页里连接主机、登录存档服务、下载备份、检查更新的入口和代码。
```

## 常见问题

| 现象 | 通常的原因 | 怎么跟 AI 说 |
| --- | --- | --- |
| 启动后一直等待，最后超时 | 没监听 `XCSAVE_PORT`，或路径不是 `/xcsave/editor` | 把客户端日志里模块的记录贴给它，要求对照文档检查端口、路径和鉴权 |
| 显示“已关联存档”但没有进度 | 没按 `images` 的 `prefix` 和 `leaf` 定位，或用文件名硬编码 | 要求打印它实际查找的目录和找到的文件，不输出文件内容 |
| 保存后游戏不认 | 校验和、长度字段或封装没重算 | 让它对比“原编辑器保存的文件”和“模块保存的文件”的差异，逐段解释 |
| 不改动保存，文件却变了 | 解析时丢了未知字段，或重建了整个文件 | 要求只在原字节上修改目标位置，未知数据原样保留 |
| 字段范围看起来是随便写的 | 源码里没有依据，AI 自己补的 | 要求给出每个范围对应的源码位置，给不出的改成只读 |
| 代码里出现打开浏览器或访问外网 | 从原编辑器照搬了更新或登录逻辑 | 要求删除，并重新做一遍第 4 步的自查 |

## 让已有模块同时支持 Windows 和 macOS

先按[跨平台开发指南](developer-guide.md#cross-platform)确定发布目标。将下面的要求追加到迁移任务中。

```text
检查 module.json 中的 entry.command、args 和 workingDir，列出随包解释器、原生扩展和动态库。
保留模块 ID、存档平台和界面协议。找出依赖 Windows 的部分，说明哪些源码可以复用。
如需原生程序，按目标构建。只有 Windows EXE 且缺少源码时，报告缺少的文件和替代方案。
按 windows/amd64、darwin/amd64、darwin/arm64 分别准备可以运行的包。只打包有对应依赖的目标。
每份清单使用一个入口，保留 Mac 程序的执行位。检查 ZIP 根目录、程序架构和依赖。
用模拟数据逐项验证启动、保存、停止和重开。分开记录已生成的包、通过真机验证的目标和未验证项。
```

## 交付之前

- 在一台没有开发环境的电脑上解压安装包并启动，确认没有依赖开发机上的文件。
- 自己读一遍 AI 写的写回代码。这一段出错会损坏存档，不能只看测试通过。
- 投稿说明里写明模块由 AI 辅助迁移、原项目地址和许可证，以及实际测试过的范围。
- 按[开发与上架指南](developer-guide.md)打包、托管并提交审核。

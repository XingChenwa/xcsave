# xcsave 客户端主题

从 1.0.29 起，客户端默认使用标准外观，不预装主题。升级时保留浅色、深色或跟随系统的偏好，以及自行安装的主题。此前使用预装主题的用户会回到标准外观，可从商店安装或从本地重新导入。

## 浏览和投稿

从「资源 → 主题商店」或「设置 → 主题商店」打开商店。商店只列出服务端审核上架的主题。还没有上架主题时会显示空列表，离线时可以在「我的主题」中使用已安装的主题或导入本地文件。

点「投稿主题」前往官网开发者中心的[我的主题](https://xcsave.fun/submit?tab=themes)，使用有投稿权限的账号上传 ZIP 或 JSON。可选填简介、最多 8 个标签和一张不超过 4 MiB 的封面。管理中心的「主题管理」审核通过后，客户端刷新商店即可看到。新主题使用作者自己的 ID，更新时用同一个作者账号、保留原 ID 并提高主题版本号。独立示例包的 ID `xcsave.senren-banka` 也按这个流程投稿。

打开主题详情时，客户端会下载主题包进行校验和预览。商店的下载量包含这类预览。备份服务端时请一并保存 `HUB_DATA_DIR/themes`。

## 使用独立主题包

1. 在「设置」中选择「导入主题」，打开[《千恋＊万花》1.1.1 独立主题包](../examples/themes/senren-banka.xcsave-theme.zip)，无需解压。也可以在作者投稿并通过审核后，从商店中选择该主题安装。
2. 点「安装并应用」。浅色模式下的背景为樱花山道，深色模式下为月夜灯火，中文侧栏的分组和菜单文字以「喵」结尾。点「恢复默认外观」可停用主题并保留已安装的副本。
3. 从商店详情选择「自定义副本」，或在设置中编辑本地主题。在图片区域选择「工作区背景」并切换浅色或深色，点击「替换图片」选择本机图片。展开「图片效果」可调整亮度、模糊、对比度和饱和度。
4. 点「在工作台试用」查看实际界面，再点「返回编辑」保留草稿并结束试用。草稿只暂存在内存中，退出前请点「安装并应用」或「导出 ZIP」。

## 图片来源

`spring.webp` 和 `lanterns.webp` 是为本主题生成的两幅原创风景插图，尺寸均为 1586 × 992 像素。

这是非官方主题。下表中的角色、宣传图和装饰来自[《千恋＊万花》电视动画官网](https://senren.deregula.com/)，著作权标注为 © YUZUSOFT・JUNOS INC.／ウェイブ。素材使用原文件，位置和裁切由客户端显示时控制。尚未核实再分发授权，项目代码许可不涵盖这些素材。

下表的相对路径以 [官网图片目录](https://senren.deregula.com/wp-content/themes/senren207/assets/img/) 为起点。

| 本地文件 | 用途 | 原始文件 |
| --- | --- | --- |
| `hoori.webp` | 工作台横幅 | `kv/kv-01.webp` |
| `yoshino.webp` | 侧栏头像 | `character/face-01.webp` |
| `shrine-maiden.webp` | 侧栏背景 | `character/char-01.webp` |
| `kazari.webp` | 主机与存储卡片 | `deco/deco-kazari.webp` |
| `washi.webp` | 顶栏和纸纹理 | `washi-tex.webp` |
| `flower.png` | 工作台图标 | [站点图标](https://senren.deregula.com/wp-content/uploads/2026/11/cropped-senren_mark-192x192.png) |
| `logo.webp` | 设置页标题图，仅随应用提供 | `logo.webp` |

## 制作本地主题

主题编辑器支持 26 个界面区域。每个区域可使用一张主图和三层叠图，支持单独指定深色模式的图片。

1. 展开「设置 → 本地主题」，点「新建主题」，或使用已安装主题旁的铅笔再次编辑。
2. 选择「界面区域 → 工作台横幅」，点「选择图片」。拖动滑块调整不透明度和位置，或选择「自定宽度」。点已有缩略图可以在其他区域复用图片。
3. 在「图层」里增加叠图。需要在深色模式换图时选择「深色专用」。展开「区域配色、圆角与阴影」可单独调整颜色和样式。右侧同时预览两种模式。
4. 在「工作台」中修改名称，在「文字和作者」中修改作者、ID 和中英文文字。编辑已安装主题时，同一 ID 会更新原主题。想保留原主题时请先改 ID。复制 JSON 仅复制配置。
5. 导出前检查图片列表。未使用的图片也会写入 ZIP，点击「清理未使用图片」可以去掉它们。若同名 ZIP 已存在，请另选文件名。

## 用文件夹制作

参考[独立主题源文件](../examples/themes/senren-banka/theme.json)。将 `theme.json` 和 `images/` 目录一起压缩成 ZIP。允许外面多一层主题文件夹。

```text
senren-banka.xcsave-theme.zip
├── theme.json
└── images/
    ├── flower.png
    ├── hoori.webp
    ├── kazari.webp
    ├── lanterns.webp
    ├── shrine-maiden.webp
    ├── spring.webp
    ├── washi.webp
    └── yoshino.webp
```

下例为横幅设置背景图并将文字靠右，在主机与存储卡片上放置浅色装饰。

```json
{
  "visuals": {
    "hero": {
      "image": "images/hoori.webp",
      "layout": "wide", "align": "right",
      "y": 11, "brightness": 111, "radius": 18
    },
    "workbench.device": {
      "image": "images/kazari.webp", "scale": 39, "x": 96, "y": 44, "opacity": 15
    }
  }
}
```

| 位置 | `visuals` 下的键 |
| --- | --- |
| 工作区、侧栏、顶栏、品牌图标 | `background`、`sidebar`、`topbar`、`logo` |
| 工作台横幅、主机与存储、最近存档、快捷操作、我的编辑器 | `hero`、`workbench.device`、`workbench.history`、`workbench.quick`、`workbench.editors` |
| 卡片、通用按钮、主要按钮、选中导航、搜索框 | `card`、`button`、`primary`、`active`、`search` |
| 侧栏图标 | `nav.workbench`、`nav.library`、`nav.saves`、`nav.pc`、`nav.community`、`nav.devices`、`nav.store`、`nav.themes`、`nav.modules`、`nav.developer`、`nav.updates`、`nav.settings` |

区域名里的点属于键名。例如 `"nav.library"` 是一个完整的键。在 `visuals` 里它控制图标，在 `text` 里它控制菜单文字。

| 属性 | 用法 |
| --- | --- |
| `image`、`darkImage` | 使用 `images/文件名`，区分大小写。深色模式优先使用 `darkImage`，缺省时沿用 `image`。只设置 `darkImage` 时浅色模式不显示这一层 |
| `fit` | `cover` 填满裁切，`contain` 完整显示，`stretch` 拉伸，`tile` 平铺，`original` 原始尺寸。默认 `cover` |
| `x`、`y`、`opacity` | 0–100 的整数。位置默认 50、50，即居中。图片不透明度默认 100，不影响上层控件与文字 |
| `scale` | 可选，10–300 的整数，按区域宽度的百分比缩放。设置后覆盖 `fit` 的尺寸规则，平铺仍可重复 |
| `layers` | 最多三项，从下到上依次叠在主图之上。每一项使用上面的图片属性，至少提供一张图 |
| `blur`、`brightness`、`contrast`、`saturation` | 整个区域的图片效果，写在区域上，不能写进单个图层。模糊为 0–24 像素，亮度与对比度为 20–200%，饱和度为 0–200%。均为整数，百分比省略百分号 |
| `fillOpacity` | 区域底色不透明度，0–100 的整数。调整图片本身请使用 `opacity` |
| `layout`、`align` | 仅适用于 `visuals.hero`。横幅布局可选 `classic`（分栏）或 `wide`（全宽），文字位置可选 `left` 或 `right` |
| `color`、`text`、`border` | 区域底色、文字色和边框色，使用 `#RRGGBB`。深色可用 `darkColor`、`darkText`、`darkBorder` 覆盖。部分控件有自己的文字色 |
| `radius`、`shadow` | 区域圆角 0–48 像素。阴影为 `none`、`soft`、`raised`，省略则保留原样 |

**文件限制**　配置上限 64 KiB，ZIP 上限 14 MiB。图片支持 PNG、JPEG、WebP，最多 24 张，每张最多 4 MiB，合计最多 12 MiB。每张不超过 1600 万像素，长边不超过 8192 像素，所有图片合计不超过 4000 万像素。请使用单层 `images/` 目录，文件名可用中英文、数字、空格、点、下划线和短横线，不能以点或空格开头，完整相对路径最长 128 个字符。避免只用大小写区分文件名。

## 纯 JSON 主题

1. 复制下方的最小示例，另存为 `my-theme.xcsave-theme.json`。文件大小上限为 64 KiB。
2. 更改 `id`、`name`、`author` 和配色。建议在 ID 前加上自己的工作室名称，避免与别人的主题重名。
3. 展开「设置 → 本地主题」，导入文件并检查预览。确认安装后会立即启用。再次导入同一 ID 的文件会更新该主题，原来的版本不会另存。
4. 切换浅色、深色和语言，检查侧栏、工作台、按钮与输入框。插件启用时会使用它的强调色。恢复默认外观或移除当前插件，即可重新使用原有个人配色。

客户端最多保留 16 个主题。主题数据仅存于当前客户端本地，不会随存档或账号同步。建议保留 JSON 原件，方便在其他电脑安装。

## 最小示例

```json
{
  "schema": 1,
  "id": "studio.lake",
  "name": "湖蓝",
  "author": "Studio",
  "version": "1.0.0",
  "light": { "accent": "#126A98" },
  "dark": { "accent": "#71CEFA" },
  "text": {
    "zh-CN": { "nav.saves": "我的存档", "workbench.title": "今天玩什么" },
    "en": { "nav.saves": "My saves", "workbench.title": "What to play" }
  }
}
```

## 字段

| 字段 | 必填 | 约束 |
| --- | --- | --- |
| `schema` | 是 | 数字 `1` |
| `id` | 是 | 1–64 个字符，首位为小写英文字母，后续可用小写字母、数字、点、下划线、短横线 |
| `name`、`author` | 是 | 各 1–48 个字符 |
| `version` | 是 | 三段十进制数字，如 `1.0.0`。每段 0–99999，不加前导零 |
| `light`、`dark` | 是 | 对应浅色和深色模式。两个对象均须提供 `accent` |
| `radius` | 否 | 0–20 的整数，默认 10。主要卡片以此为基准，按钮按比例缩小 |
| `font` | 否 | `system`（默认）、`serif` 或 `mono`。使用系统已有字体 |
| `fontSize` | 否 | 12–16 的整数，默认 14。工作台及部分导航和控件以此调整字号 |
| `text` | 否 | 以 `zh-CN` 和 `en` 为语言键的对象。未指定的文案沿用当前语言的内置翻译 |

每组配色仅接受六位十六进制颜色 `#RRGGBB`。可选的背景和正文色默认值如下。

| 颜色键 | 含义 | 浅色默认 | 深色默认 |
| --- | --- | --- | --- |
| `accent` | 强调色 | 必填 | 必填 |
| `bg` | 页面背景 | `#F1F5FB` | `#0C1018` |
| `panel` | 卡片、侧栏和顶栏 | `#FFFFFF` | `#151B27` |
| `text` | 正文 | `#142034` | `#F4F7FD` |

客户端自动生成悬停、按下、弱化文字与边框等样式。浅色界面请用深色文字，深色界面请用浅色文字。正文与页面、卡片及自动生成的选中背景之间的对比度须至少为 4.5∶1。遇到对比度提示，请先尝试只保留两组强调色，再逐项调整。

## 可替换文字

| 位置 | 键 | 单条上限 |
| --- | --- | --- |
| 侧栏品牌名、搜索框 | `nav.brand`、`nav.search` | 16 字符 |
| 侧栏分组 | `nav.workspace`、`nav.resources` | 24 字符 |
| 工作区 | `nav.workbench`、`nav.library`、`nav.saves`、`nav.pc`、`nav.community`、`nav.devices` | 24 字符 |
| 资源和设置 | `nav.store`、`nav.themes`、`nav.modules`、`nav.developer`、`nav.settings`、`nav.updates` | 24 字符 |
| 侧栏支持入口（客户端 1.0.28 起） | `nav.support` | 24 字符 |
| 工作台标题、空状态 | `workbench.title`、`workbench.emptyTitle` | 48 字符 |
| 主机与存储、本地存储 | `workbench.devices`、`workbench.storage` | 48 字符 |
| 最近存档、最近打开、我的编辑器、快捷操作 | `workbench.backups`、`workbench.recent`、`workbench.games`、`workbench.quick` | 48 字符 |
| 空状态说明 | `workbench.emptyHint` | 120 字符 |

文案须为非空单行纯文本。首尾空白自动去除，不允许尖括号、控制字符或双向控制符。狭窄窗口下建议缩短菜单文案。主题只改变指定区域的外观。登录、授权、删除和更新确认等提示保留原文。主题不执行脚本或任意 CSS，不加载远程图片或字体。主题本身无法读写存档。

## 维护主题引擎

Rust 源码位于 [desktop-wails/ui-core](../desktop-wails/ui-core/src/theme.rs)。客户端使用随包分发的 WebAssembly 文件解析主题、校验文案和生成颜色。TypeScript 层负责本机存储、切换外观与通知界面。应用启动时会重新校验本机保存的主题，跳过损坏项，当前主题失效时恢复默认外观。

如修改 Rust 源码，在仓库根目录执行以下命令重建客户端内置的 WebAssembly 文件并运行测试。

```powershell
rustup target add wasm32-unknown-unknown
cargo test --locked --lib --manifest-path desktop-wails/ui-core/Cargo.toml
npm --prefix desktop-wails/frontend run build:ui-core
node --test desktop-wails/frontend/src/theme/engine.test.mjs
```

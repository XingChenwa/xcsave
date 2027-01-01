# xcsave

### 面向桌面与手机的 PS5 存档工作台

[English](README.md) · [下载](https://github.com/XingChenwa/xcsave/releases) · [官网](https://xcsave.fun) · [QQ 群：752968020](https://qm.qq.com/q/nJ9rKw3tcW)

**xcsave 用于管理、备份和编辑受支持的 PlayStation 5 游戏存档。** 通过局域网连接 PS5，整理存档库、准备编辑副本、使用对应的游戏模块修改内容，并在传回主机前预览和确认。

同时提供兼容 PC 存档的工作流程，包括查找存档目录、创建备份、导入导出，以及通过游戏模块编辑。

## 主要功能

| 方向 | 功能 |
| --- | --- |
| **引导式存档** | 独立页面分步引导：连接服务、备份，从存档库、本地文件或社区选择替换内容并确认传回 |
| **诊断日志** | 英文日志、按问题和服务筛选、导出当前筛选记录 |
| **PS5 存档** | 主机发现与配对、浏览存档、传输、备份管理及传回流程 |
| **存档库** | 搜索、分类整理、导入文件、保留工作副本和导出备份 |
| **游戏编辑器** | 安装兼容模块，通过标准编辑器、表单或内嵌界面修改受支持的内容 |
| **PC 存档** | 查找兼容目录、准备编辑副本、预览替换结果和导出文件 |
| **社区** | 浏览模块和共享存档；下载模块、主题和社区存档包需要登录账号 |
| **外观** | 明暗外观、主题包和工作台定制 |

编辑范围由游戏模块和存档格式决定。每个模块分别声明支持的游戏、存档版本、字段和操作。

## PS5 存档的使用流程

1. **连接主机**：让 PS5 与客户端处于同一局域网，发现或填写主机地址，完成配对。
2. **创建备份**：浏览主机存档，选择游戏或槽位并下载备份。
3. **准备工作副本**：创建可编辑工作区；对应流程需要时，使用已配置的存档服务处理。
4. **编辑存档**：打开兼容的游戏模块，修改受支持的内容并保存副本。
5. **预览并传回**：检查传输预览，确认目标存档，再传回 PS5。

也可以从导入的存档文件开始。PC 存档流程面向支持的本机目录，提供备份、导出与替换预览。

## 平台与下载

- **Windows / macOS**：使用 Go 和 Wails 构建桌面应用。Releases 提供 Windows 安装器和适用于 Intel / Apple silicon 的 macOS 通用包。
- **Android**：Kotlin 与 Android 原生控件。
- **iOS**：SwiftUI 原生应用。

桌面包见 [Releases](https://github.com/XingChenwa/xcsave/releases)。Android 开发 APK 和 iOS 模拟器包见 [Actions 构建产物](https://github.com/XingChenwa/xcsave/actions)。Windows 包未做代码签名，macOS 包为 ad-hoc 签名且未公证；正式 Android / iOS 真机发行需要相应的持有者签名。

## 开发

桌面宿主使用 **Go 1.26 / Wails 3.1**，界面使用 **Vue 3 / React 19 / TypeScript**，主题引擎使用 **Rust / WebAssembly**。手机端使用原生界面，通过 Go 桥接库复用存档与主机功能。

安装 Go 1.26、Node.js 22 及 Wails 所需的平台依赖，保留现有同级目录结构：

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
npm --prefix desktop-wails/frontend ci
npm --prefix desktop-wails/frontend run build
cd desktop-wails
wails3 build
```

目录结构与详细说明见[桌面开发指南](desktop-wails/README.md)、[原生移动端指南](mobile-native/README.zh-CN.md)及[发布指南](docs/GITHUB-CLIENT-RELEASES.zh-CN.md)。

## 许可

应用代码采用 [GNU GPL v3.0](LICENSE)，客户端依赖许可见 [NOTICE](NOTICE)。

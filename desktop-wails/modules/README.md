# 游戏模块目录

宿主不再内置任何游戏模块（GTA6 已删除）。当前支持两条接入路径，详见 [`docs/game-modules/MODULE-INTEGRATION-GUIDE.zh-CN.md`](../../docs/game-modules/MODULE-INTEGRATION-GUIDE.zh-CN.md)。

## 路径 A：编译期 Go 模块（旧契约，保留）

在 `modules/<id>/` 中提供 `module.json`、`module.go`（实现 `gamemodule.GameModule`）与资产/测试，并在 `modules/register.go` 的 `RegisterAll` 注册。本目录当前为空（仅保留说明）。注意新 PS5 下载/上传默认走 Raw 流程；`PS5SaveAdapter` 等旧适配器保留给旧记录/自定义流程。

## 路径 B：外部模块（推荐，自带 UI/后端）

外部模块不放在本仓库，而是放在宿主模块目录：

- 默认：`%APPDATA%\fun.xcsave\profile\modules`（可用环境变量 `XCSAVE_MODULES_DIR` 覆盖）；
- 每个子目录一份 `module.json`（`schemaVersion: 1`、`apiVersion: 2`、`entry.type: "external"`）与模块自己的后端/UI/资产；
- 游戏库启动模块后端并注入 Host Bridge 和工作区环境变量。网页只使用内置浏览器，表单模式由宿主绘制。
- 模块后端通过 Host Bridge 读写 Raw 工作区并调用 PS5 传回；游戏格式解析/编辑完全归模块。

可运行示例包括[内嵌网页](../../examples/external-module-demo/README.md)和[内置表单](../../examples/native-form-demo/README.md)。

## 文档

- [模块接入说明（当前宿主）](../../docs/game-modules/MODULE-INTEGRATION-GUIDE.zh-CN.md)
- [模块平台 v2 设计基线](../../docs/game-modules/MODULE-PLATFORM-V2.zh-CN.md)
- [v0.1 编译期 Go 模块契约（历史参考）](../../docs/game-modules/README.zh-CN.md)

## 注意

- 用户可在游戏库的「发现与下载」安装审核上架的模块。
- PS5 Raw 下载/传回由宿主完成；模块不要自行实现 PS5/DT/GarlicSaves/下载/传回/更新器。
- 外部模块是受信原生进程，当前没有 OS 沙箱；上架前需要人工审核。

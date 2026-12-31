# 四端模块示例

同一份 `module.wasm` 在 Windows、macOS、Android 和 iOS 的 xcsave 1.0.31 及以上版本运行。示例用宿主表单读写备注，不包含真实游戏解析器。

在仓库根目录执行 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-portable-module.ps1`，把生成的 ZIP 导入客户端。发布目标为 `any / wasm32`。

安卓启动模块前需要在已 Root 的设备上手动授权。iOS 只能访问本应用和用户授权的文件。支持相同模块并不代表不同游戏平台的存档格式可以互换。

`main.go` 使用 `modulehub/wasimodule.Serve` 适配标准 HTTP handler，可替换为已有的 Go 解析器及表单、标准编辑器接口。详情见 [四端模块开发说明](../../docs/game-modules/FOUR-PLATFORMS.zh-CN.md)。

# xcsave 客户端交付

- 每轮客户端修改完成后都要交付下一个版本。默认补丁号和十进制构建号各加 1，构建号至少四位。例如 `0.1.1 / 0101` 后是 `0.1.2 / 0102`。同一次交付只递增一次，已发布的包和版本号禁止复用。
- 在仓库根目录运行 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows-installer.ps1` 自动升版并构建。普通开发和测试使用 `wails3 build`。已升版但构建中断时用 `-Prepared` 重试。详见 [发布流程](docs/DESKTOP-BETA-CHANNEL.zh-CN.md)。
- 交付前用 `node scripts/client-version.mjs --check`、主程序 `-version` 和 `-selftest` 核对版本，保留对应安装包及 SHA-256。上架后检查上一版能发现更新，本版不重复提示。服务端版本、模块版本与最低宿主要求独立管理。

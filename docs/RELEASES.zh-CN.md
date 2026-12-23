# 客户端交付：1.0.46 / 11497

本次使用已完成的 Windows 与 macOS 客户端构建，不重新生成安装包。公开源码版本为 `1.0.46-public-core.1`，与完整客户端的功能范围分别说明。

[GitHub 发布页](https://github.com/XingChenwa/xcsave/releases/tag/1.0.46)

| 文件 | 大小（字节） | SHA-256 |
| --- | ---: | --- |
| `xcsave-v1.0.46-windows-amd64-setup.exe` | 15369174 | `730bebf5e9378146787b5aa4f64f602926165895d6d1dd96745a36c669bcdadd` |
| `xcsave-v1.0.46-macos-universal.dmg` | 25927289 | `fe15c7ae63d1fa5031da8f0dd87c5b858fa6222cdb59d24f03970a75a50536ca` |
| `xcsave-v1.0.46-macos-universal.zip` | 25420600 | `63d4a4c94a569901b13f1f4c37f60480f3a9d0fc86e964b8f456f1c14bac4ce4` |

本次 GitHub 产物仅包含 Windows 和 macOS，附 SHA-256 清单。macOS 通用包包含 Intel 与 Apple Silicon 程序，使用临时签名，尚未完成 Apple 公证与 Mac 真机验收。

完整客户端 1.0.46 增加 WASI 持续运行模式。模块使用该能力时，应独立增加模块版本并声明最低宿主 `1.0.46`。模块的自动化协议测试不等于所有游戏数据和移动端真机已经验证。

Windows 主程序已完成 `-version` 和 `-selftest` 核对。

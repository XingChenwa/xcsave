# 标准编辑器示例

需要 xcsave 0.1.0 或更高版本和 Python 3，使用标准库。把整个目录放进「开发者接入 → 打开模块目录」，确保 `standard-editor-demo/module.json` 与 `server.py` 同级。在「游戏库 → 独立工具」刷新，启动「标准编辑器示例」。

1. 在存档 A 的「角色资料」中点击「套用进阶预设」，检查右侧修改清单。试一次撤销和重做。
2. 切换到存档 B，修改「显示设置」里的界面缩放。切回 A，确认草稿仍在。
3. 选择「导出字段」可另存 JSON 快照。点击「保存全部」，停止后再次启动，检查两个存档槽。

示例只写入模块数据目录的 `editor-values.json`，不会改动真实游戏文件。接入真实游戏时请替换 `load_values` 和 `save_values`，校验工作区、格式与版本后再写回。

[标准编辑器协议](https://xcsave.fun/docs/STANDARD-EDITOR.zh-CN.md) · [开发、调试与上架](https://xcsave.fun/docs/developer-guide.md)

示例包含行和卡片两种布局、滑块、分段选择、多行备注和跨槽应用。要关联真实 PS5 存档，需提供 titleIds 并把 workspaceMode 从 none 改成 required。

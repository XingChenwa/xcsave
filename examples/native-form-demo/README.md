# 内置表单模块示例

需要 Python 3，不提供 HTML，也不调用任何浏览器。将本目录放到 xcsave 模块目录，刷新后启动「内置表单示例」。宿主绘制文本、整数、开关、下拉选择和只读字段，后端负责校验及原子保存。

`module.json` 使用 `ui: "form"`、`entry.openMode: "embedded"`，最低宿主为 `0.1.0`。后端监听 `XCSAVE_PORT`，实现 `GET /xcsave/form` 和 `POST /xcsave/form`，使用 `XCSAVE_MODULE_TOKEN` 校验 Bearer 令牌。模块不需要处理 CORS，因为表单请求由宿主后端转发。

示例将配置写到 `XCSAVE_MODULE_DATA_DIR/form-values.json`，不会修改游戏存档。真实编辑器应自行读取 `XCSAVE_WORKSPACE_PATH` 下的游戏文件，完成业务校验后保存，再由宿主发起 PS5 传回。

完整协议见 [内置表单接口](https://xcsave.fun/docs/NATIVE-FORM.zh-CN.md)。

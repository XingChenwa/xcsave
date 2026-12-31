# 内置表单接口

适用于 xcsave 0.1.0 及以上。模块后端可以使用任意语言，只需在本机提供 JSON 接口。宿主负责绘制表单、校验输入和显示保存结果。无需 HTML、前端框架或浏览器。

下载 [Python 表单示例](https://xcsave.fun/docs/native-form-demo.zip)，解压到模块目录下的独立文件夹，安装 Python 3 后在「游戏库 → 独立工具」刷新并启动。修改等级、保存、停止，再次启动即可查看保存结果。示例仅写入模块数据目录。

**单槽适配**　关联 PS5 存档时，模块后端从 [完整工作区](HOST-BRIDGE.zh-CN.md) 读取所选镜像及同槽 `sce_sys/param.sfo`。先确认格式再生成表单。保存时核对 `workspaceId` 和目标文件，识别失败时不要用默认值覆盖存档。

**多种文件格式**　同名文件可能采用不同封装。由后端识别并保留原格式，表单只展示已解析的值。保存后从磁盘重新读取并核对，再返回最新字段。[查看格式识别与写回示例](HOST-BRIDGE.zh-CN.md#ps5-format-check)

## 启动与认证

在 [模块清单](module.schema.json) 的顶层设置下列字段，保留标准的名称、作者、平台与版本信息。

```json
{
  "minHostVersion": "0.1.0",
  "ui": "form",
  "entry": {
    "type": "external",
    "command": "python",
    "args": ["server.py"],
    "url": "http://127.0.0.1:{port}/",
    "openMode": "embedded"
  }
}
```

仅监听 127.0.0.1 的 `XCSAVE_PORT` 端口。宿主在入口路径后追加 `/xcsave/form`，例如入口为 `/editor/` 时，实际接口为 `/editor/xcsave/form`。不支持重定向。

每次请求都要校验 `Authorization: Bearer <XCSAVE_MODULE_TOKEN>`。该令牌随启动变化，与调用 Host Bridge 的令牌分开使用。不要记录或传给网页。不需要开启 CORS。请求和成功响应使用 UTF-8 JSON，单次上限 1 MiB。

## 读取表单

`GET /xcsave/form` 应返回 HTTP 200 和完整表单。启动探测和保存前的校验也会调用 GET，请保持读取操作没有副作用。

```json
{
  "schemaVersion": 1,
  "title": "角色设置",
  "description": "修改后点击保存。",
  "fields": [
    {"id":"player","label":"名字","type":"text","required":true},
    {"id":"level","label":"等级","type":"integer","min":1,"max":100},
    {"id":"scale","label":"缩放","type":"number","min":0.5,"max":2},
    {"id":"enabled","label":"启用提示","type":"boolean"},
    {"id":"mode","label":"模式","type":"select","options":[{"label":"普通","value":"normal"},{"label":"困难","value":"hard"}]},
    {"id":"slot","label":"存档槽","type":"text","readOnly":true}
  ],
  "values": {"player":"示例","level":3,"scale":1.5,"enabled":false,"mode":"normal","slot":"A"}
}
```

每张表单包含 1 到 200 个字段。字段 id 用字母开头，后续可用字母、数字、点、下划线和短横线，最长 64 个字符，不能重复。可用 `help` 补充说明，`required` 标记必填，`readOnly` 标记只读。字段和提示均按纯文本显示。

| 类型 | 值 |
| --- | --- |
| text | 字符串，最多 65,536 字节 |
| integer | 绝对值不超过 9007199254740991 的整数，更长的标识用 text |
| number | 有限数字，和 integer 一样可设置 min 和 max |
| boolean | true 或 false，必填时允许 false |
| select | 1 到 500 个不同的非空字符串选项，提交对应 value |

## 保存修改

宿主在保存前重新获取字段定义，校验后向同一路径发送 POST。没有关联存档时 workspaceId 为空字符串。非必填数字和下拉框清空时值为 null。

```json
{
  "workspaceId": "",
  "values": {"player":"示例","level":4,"scale":1.5,"enabled":true,"mode":"normal","slot":"A"}
}
```

模块后端必须再次验证工作区与启动时的 `XCSAVE_WORKSPACE_ID` 一致，并校验字段、范围和只读值。仅在写入成功后返回 HTTP 200，以及包含最新 values 的完整表单，可附加 `"message":"修改已保存"`。失败时返回 4xx 或 5xx 和 `{"error":"具体原因"}`，宿主保留草稿。

从 0.1.20 起，表单显示在独立的内置表单视窗；只有 editor 模式进入主工作区。收起视窗会保留当前会话与草稿，停止后会话失效。演示配置可放在 `XCSAVE_MODULE_DATA_DIR`，真实游戏的修改应写入当前工作区，保留原始备份。传回流程见 [Host Bridge 接口](HOST-BRIDGE.zh-CN.md)。

## 在标准编辑器中打开

希望使用主工作区三栏编辑界面，请显式声明 `ui:editor` 并实现 `/xcsave/editor`。form 模式不再提供“使用标准编辑器”的临时转换。小型字段表可用 [v1](STANDARD-EDITOR.zh-CN.md)，大型数据、通用按钮、目录与文件选择请使用 [v2 分页协议](STANDARD-EDITOR-V2.zh-CN.md)。

## 调试与发布

将示例等级改为 101，确认无法提交。改成 42 并切换难度，点击「撤销未保存修改」，确认字段回到原值。再次改成 42，保存后停止并重新启动，应读到 42。若出现 401，请检查是否误用了 Bridge 令牌。需要多分类和跨槽位编辑时，请使用[标准编辑器](STANDARD-EDITOR.zh-CN.md)。验证完毕可按[开发与上架指南](developer-guide.md)打包和投稿。

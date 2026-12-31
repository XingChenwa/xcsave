# Host Bridge 参考

<a id="pc-workspace"></a>

## GTA6 PC 工作区

宿主在 `context` 的能力列表中声明 `pc-workspace`。当 `XCSAVE_WORKSPACE_PLATFORM=pc` 时，`XCSAVE_WORKSPACE_TITLE_ID` 为 `GTA6`，`XCSAVE_WORKSPACE_ID` 以 `pc-` 开头。每次选槽启动都会创建独立副本。通过「继续编辑」可以再次打开同一份副本。

```text
XCSAVE_WORKSPACE_PATH/
└─ SARC数字槽号~目录后缀/
   └─ v1/
      ├─ 0
      ├─ 1
      └─ manifest
```

保留原目录名、所有数字文件和 `manifest`。客户端支持四位槽号，后缀可省略或使用波浪号加 16 位十六进制字符。每个槽位限 64 MiB。未知布局、文件不完整和多个同号目录会阻止写回。宿主校验文件复制结果，游戏内格式校验由模块负责。

原生 PC 模块的副本没有 `workspace.json` 和原始 ZIP。使用传入的 ID 请求 `GET /bridge/v1/workspaces/{id}` 可读取清单。返回的 `host` 为 `pc`、`localOnly` 为 `true`，`workspaceDir` 指向上图中的副本根目录。工作区列表与主机传回接口仅用于 PS5。模块只保存副本，由用户在客户端预览并确认写回。

### 现有 GTA VI 编辑器的本地兼容模式

从 1.0.20 开始，客户端还可为已安装的 `gta6-standard-editor` 和 `gta6-story-editor` 创建独立的本地工作区。此兼容模式只用于这两个编辑器。新模块应直接声明 PC 支持，使用上面的槽位目录。

兼容工作区中有 `workspace.json`，以及 `image-000/pc-save/` 下的剧情副本和供模块识别游戏的标题信息。ASAV v1 保持原格式。ASAV v2 通过客户端校验后以 JSAV 副本交给编辑器，导出或写回时按原模板保存为 ASAV v2。工作区没有账号信息、主机地址或传回包，标题信息不会写入 PC 槽位。

单独选择的 ASAV 文件只能另存。完整槽位在预览时重新核对原始文件和配套文件，确认时再次校验来源与目标。槽位变化或配套文件格式未知时，客户端会停止写回。

<a id="ps5-workspace"></a>

## PS5 工作区与单槽适配

**把整个镜像目录交给存档编辑器。** 标准编辑器、内置表单和内嵌网页的模块后端都可以读取这些文件。宿主负责选择范围、请求存档服务、保留原件和准备工作副本。模块决定如何识别游戏格式、解析进度、组合关联文件、校验修改并保存。

### 1. 找到用户选中的目录

从 `XCSAVE_WORKSPACE_PATH` 读取根目录，核对 `workspace.json` 的 `id` 与 `XCSAVE_WORKSPACE_ID` 一致。需要存档的模块请设置 `"workspaceMode": "required"`。允许独立启动的模块在没有工作区时应提示选择备份。不要回退到最近的存档。

目录结构中的 `<prefix>` 和 `<leaf>` 都取自本次工作区清单。下图用省略号表示游戏自己的文件和子目录，编辑器应接收整个镜像目录。

```text
local/
├─ imported.zip                       原始导入包，只读
└─ workspace/                         XCSAVE_WORKSPACE_PATH
   ├─ workspace.json                  宿主清单，只读
   └─ <prefix>/
      └─ <leaf>/                      交给游戏解析器的目录
         ├─ sce_sys/
         │  ├─ param.sfo              单槽必需，必须来自该镜像
         │  └─ …                      保留其他系统文件
         └─ …                         保留游戏文件和原目录结构
```

下例只展示定位目录所需的字段。示例中的目录名和 Title ID 仅用于说明，代码应以清单中的实际值为准。

```json
{
  "id": "ws-123456789abc",
  "images": [
    {"index": 0, "prefix": "image-000", "leaf": "sdimg_example", "entryId": 7, "titleId": "PPSA00001"}
  ]
}
```

- 按 `images[].titleId` 过滤游戏，用 `工作区根目录 / prefix / leaf` 定位。一次全部解密可能出现同名目录。请用工作区 ID、`prefix` 和 `leaf` 共同定位，保存前再次核对。
- `index` 是工作区内的顺序。单槽只提供选中的镜像，原主机上的其他槽位不在这个工作区。一个镜像可以包含零条、一条或多条可编辑进度。
- **解密范围**　`decryptScope` 是可选字段。`slot` 表示单槽，`game` 表示单游戏，`all` 表示全部。0.1.5 已支持这三种选择，但清单中没有这个字段。始终以 `images` 为准，避免根据镜像数量推断范围。
- 单槽需要非空的 `sce_sys/param.sfo`。当前客户端导入单槽解密结果时会检查这个文件，缺失时保留原始备份。模块打开已有工作区时也要检查。缺失、内容无法解析或游戏标识不符时说明原因并停止写入该镜像，禁止从其他槽位补文件。

### 2. 通用目录定位示例

下面的 Python 3 示例只定位目录和检查同一镜像的 SFO。把 `PPSA00001` 换成模块支持的 Title ID。正式接入时，将 `folder` 交给自己的游戏解析器。它可以读取多个文件、遍历子目录，或从一个文件里解析多条进度。

```python
import json
import os
import re
from pathlib import Path

def images_for(title_ids):
    path = os.getenv("XCSAVE_WORKSPACE_PATH")
    wid = os.getenv("XCSAVE_WORKSPACE_ID")
    if not path or not wid:
        raise ValueError("请先关联存档")
    root = Path(path).resolve(strict=True)
    manifest = root / "workspace.json"
    if manifest.resolve() != manifest:
        raise ValueError("工作区清单路径异常")
    ws = json.loads(manifest.read_text(encoding="utf-8"))
    if ws.get("id") != wid:
        raise ValueError("工作区已变更，请重新打开")

    for image in ws["images"]:
        if image["titleId"] not in title_ids:
            continue
        prefix, leaf = image["prefix"], image["leaf"]
        if not re.fullmatch(r"image-[0-9]{3,}", prefix):
            raise ValueError("镜像编号无效")
        if not leaf or leaf.endswith((".", " ")) or re.search(r"[/\\:\x00]", leaf):
            raise ValueError("镜像目录名无效")
        folder = root / prefix / leaf
        if folder.resolve() != folder or not folder.is_dir():
            raise ValueError("镜像目录不存在或发生重定向")
        yield image, folder

for image, folder in images_for({"PPSA00001"}):
    sfo = folder / "sce_sys" / "param.sfo"
    if sfo.resolve() != sfo or not sfo.is_file() or not sfo.stat().st_size:
        print(image["prefix"], "请检查同槽 sce_sys/param.sfo")
        continue
    print(image["prefix"], "已定位镜像目录")
    # 在此把 folder 交给对应游戏的解析器，保留全部子目录和文件。
```

示例不判断游戏文件能否编辑。正式模块应验证 SFO、游戏版本和实际格式，读取文件时检查路径边界并处理读写异常。没有匹配的 Title ID 时提示选择支持的游戏。某个镜像没有可编辑进度时说明原因，让用户继续处理其他支持的镜像。

<a id="ps5-format-check"></a>

### 3. 按文件识别游戏格式

存档服务负责 PS5 镜像层。模块后端在工作区内识别游戏文件，按需解码、编辑和封装。单槽、单游戏、全部解密与本地导入共用这套读取逻辑。不要用当前连接的服务来推断旧备份的文件格式。

**以 GTA VI 为例。** 确认游戏 ID 和同槽 SFO 后，模块可检查自动槽 `memory.dat` 或手动槽文件（如 `SARC0001`）。下面的函数读取已打开的二进制文件的前四个字节，再恢复原来的读取位置。文件头只用于选择解析器，允许编辑前还须校验版本、长度、结构和完整性。

```python
def gta_vi_story_format(stream):
    position = stream.tell()
    try:
        stream.seek(0)
        header = stream.read(4)
    finally:
        stream.seek(position)
    if len(header) < 4:
        raise ValueError("剧情文件过短，无法读取文件头")
    if header == b"JSAV":
        return "JSAV"
    if header == b"ASAV":
        return "ASAV"
    raise ValueError("当前模块不支持该剧情文件格式")
```

| 识别结果 | 打开时 | 保存时 |
| --- | --- | --- |
| JSAV（GarlicSaves 实测） | 校验游戏数据并解析进度 | 将修改后的 JSAV 写回原相对路径。保留原有的 `chives.dat` 和 `chives.json` |
| ASAV（SaveNexus(CN) 实测） | 校验容器，保留原始字节作为该槽的模板，在内存中解出 JSAV | 用同槽模板重新封装、校验并解码回读。示例自动槽的物理长度固定为 2 MiB，不能用内部 JSAV 直接覆盖 |
| 格式未知、模块缺少对应解析器或校验失败 | 分别提示未识别、暂不支持或校验失败，允许继续打开其他可用槽位 | 保留原件，禁用该槽的写入 |

以上文件名和格式规则仅用于 GTA VI。其他游戏应按各自的文件结构处理。服务附带文件随返回包而异。不要把 `chives.dat` 设为所有镜像的必需文件，也不要从别的槽位复制模板。

### 4. 保存与验收

1. 打开时为每个文件记录工作区 ID、镜像目录、相对路径、原始格式和磁盘内容摘要。容器解码后的编辑数据应与磁盘原件分开保存。
2. 写入前复核工作区、同槽 SFO 和原文件摘要。若其他程序已修改文件，停止写入并提示重新打开。
3. 在临时文件中生成原格式的结果，校验容量和完整性。重新解析并核对修改，成功后替换目标文件。若替换后回读失败，恢复该文件的原始字节。

仅修改用户选中的游戏数据。保留 `sce_sys`、服务附带文件和未知文件，避免重建整个目录。不要修改 `workspace.json`、`XCSAVE_WORKSPACE_PACK` 指向的原始包或其他备份。保存后重新读取验证，通过下方接口预览并由用户确认传回。日志和网页响应中不要包含令牌、账号信息或原始存档内容。

若清单中 `localOnly` 为 `true`，这份本地导入的副本没有关联主机。可以在本机编辑和保存。需要传回时，请用户选择「导入到自己的 PS5」，先配对再选择目标用户。目标 PSN 账号可以不填。客户端读取存档目录和槽位信息后即可预览并确认传回，不必先备份主机上的当前存档。本机读取 GTA VI 的 ASAV 剧情文件时会自动解成 JSAV；写回自己的 PS5 时再按主机槽位模板转回目标格式。

| 测试输入 | 预期结果 |
| --- | --- |
| 单独选择原列表末尾的镜像 | 从本次 `images` 找到完整目录，不依赖原顺序或其他槽位 |
| 不同游戏使用完全不同的目录、文件名和文件头 | 各模块按自己的格式识别，未知文件保持原样 |
| 同一镜像缺少 SFO 或 SFO 无效 | 指出对应文件，不借用其他镜像的元数据 |
| 单游戏有多个镜像，部分无法识别 | 可以打开支持的进度，逐项说明其余镜像的状态 |
| 全部解密后不同游戏有同名镜像 | 按 Title ID 和路径区分，保存并重开后只有目标数据改变 |
| 同一 GTA VI 槽位分别提供 JSAV 与 ASAV | 两份可读进度一致。同样的修改保存并重开后，进度一致且各自保留输入格式 |
| 同一份服务返回包分别通过单槽、单游戏、全部流程导入 | 目标文件内容一致，模块按文件选择相同的解析器 |
| 一个槽位有有效的 ASAV 但无 `chives.dat`，另一个槽位校验失败 | 第一个槽位可正常打开，第二个槽位提示校验失败且文件保持原样 |

本地回读通过只能证明模块能重新打开文件。PS5 传回和游戏内加载需另行验证，并在投稿说明中注明实际测试范围。

## Host Bridge 接口

Host Bridge 是桌面端的本机接口，监听 `127.0.0.1` 随机端口。模块从环境变量 `XCSAVE_BRIDGE_URL`、`XCSAVE_BRIDGE_TOKEN` 读取连接信息，每次请求附带 `Authorization: Bearer <token>`。令牌由模块后端保管，重启宿主会更新。不要上传到模块服务端。

| 方法和路径 | 结果 |
|---|---|
| `GET /bridge/v1/context` | 宿主版本、模块目录、能力与工作区数量 |
| `GET /bridge/v1/workspaces` | `{workspaces: [...]}` 工作区摘要 |
| `GET /bridge/v1/workspaces/{id}` | 工作区 manifest |
| `POST /bridge/v1/workspaces/{id}/open` | 工作区 manifest、`workspaceDir`、`packPath` |
| `POST /bridge/v1/workspaces/{id}/open-folder` | 在文件管理器打开工作区 |
| `POST /bridge/v1/workspaces/{id}/return` | 检查修改并生成传回预览、`confirmationToken` |
| `POST /bridge/v1/workspaces/{id}/return/confirm` | JSON `{"token":"预览返回的令牌"}`，用户确认后开始传回 |
| `GET /bridge/v1/upload/status` | 传回进度和最终状态 |

将上表路径追加到环境变量给出的服务地址。工作区 ID 作为单个 URL 路径段进行编码。JSON 请求使用 `Content-Type: application/json`。错误为 `{error, status}`。令牌无效返回 401。

保存修改后先请求 `return`，向用户显示变更、目标主机和用户。得到明确确认后再请求 `return/confirm` 并查询上传状态。预览不会开始加密或连接 PS5。传回需要宿主已连接 GarlicSaves 或 SaveNexus(CN)、已配对 PS5、存在真实修改且设备可连接。

`return/confirm` 的请求体可包含 `{"token":"预览返回的确认令牌","verifyRoundTrip":true}`。`verifyRoundTrip` 默认 `false`，仅在用户选择额外重新解密校验时设为 `true`。基本的备份、加密结果与传输目录检查仍会执行。


在客户端「设置 → 客户端日志」或模块管理的「查看运行日志」中查看记录。可按来源筛选「模块」，搜索模块 ID 或版本，导出当前记录交给反馈者。

默认只保留本次会话最近 1,000 条记录。用户勾选「保存日志到本机」后，此后产生的记录会追加到宿主数据目录的 `logs/client.jsonl`，自动轮换并保留一份旧文件。停止保存后不再写入新日志，已有文件由用户手动清空。

宿主记录模块启动、界面就绪、超时、进程退出状态和常见异常类型。模块标准输出和错误输出只保留异常类型与输出量统计，原文可能包含令牌或存档内容，因此不写入日志。新版本不会清空、复用旧的 `external-<id>.log` 文件，也不会将它们附在导出文件中。排查模块内部的数据格式时，开发者应提供不含账号、凭据或存档内容的错误提示。

可运行的调用示例见[内嵌网页示例包](https://xcsave.fun/docs/external-module-demo.zip)中的 server.py。另见[内嵌网页说明](EMBEDDED-WEB.zh-CN.md)。

# 新游戏模块模板

当前仓库没有内置参考模块（GTA6 已按要求删除）；下面是最小骨架，用于理解需要改动的位置。当前宿主状态、接入路径与 PS5/工作区交接见 [`MODULE-INTEGRATION-GUIDE.zh-CN.md`](MODULE-INTEGRATION-GUIDE.zh-CN.md)，模块目录说明见 [`desktop-wails/modules/README.md`](../../desktop-wails/modules/README.md)。

## 1. 目录

```text
desktop-wails/modules/your-game/
├─ module.json
├─ module.go
├─ README.md
├─ assets/{cover.png,icon.png}
├─ testdata/…
└─ module_test.go
```

## 2. `module.json`

```json
{
  "schemaVersion": 1,
  "id": "your-game",
  "name": { "zh": "你的游戏", "en": "Your Game" },
  "shortName": { "zh": "YG", "en": "YG" },
  "subtitle": { "zh": "PS5 · 存档编辑", "en": "PS5 · save editing" },
  "description": { "zh": "一句话说明模块能力。", "en": "One-line module description." },
  "platforms": ["ps5"],
  "version": "1.0.0",
  "apiVersion": 1,
  "minHostVersion": "0.8.0",
  "entry": { "type": "go" },
  "default": false,
  "capabilities": ["view", "edit", "export", "undo", "redo"],
  "saveExtensions": ["zip", "sav"],
  "titleIds": ["PPSA00000"],
  "categoryCount": 12,
  "docs": "modules/your-game/README.md",
  "artMode": "photo",
  "assets": { "cover": "assets/cover.png", "icon": "assets/icon.png" },
  "slotPattern": "^SAVE\\d{2}$",
  "slotLabels": { "AUTO": { "zh": "自动保存", "en": "Autosave" } },
  "autosaveSlots": ["AUTO"],
  "authors": ["Your Name"],
  "license": "MIT"
}
```

不需要的字段可以省略；`slotPattern` 用于宿主 PS5 备份扫描/上传差异中的槽位识别，`slotLabels` 用于显示名，`autosaveSlots` 用于自动保存提示。没有 PS5 槽位概念的模块可以省略这三项。

## 3. `module.go`

```go
package yourgame

import (
    "embed"
    "path/filepath"

    "xcsavebeta/gamemodule"
)

//go:embed module.json
var manifestJSON []byte

type Module struct {
    manifest gamemodule.Manifest
    opened   *gamemodule.OpenResult
    // your engine/session fields
}

var _ gamemodule.GameModule = (*Module)(nil)

func New() (*Module, error) {
    manifest, err := gamemodule.ParseManifest(manifestJSON)
    if err != nil {
        return nil, err
    }
    return &Module{manifest: manifest}, nil
}

func (m *Module) Manifest() gamemodule.Manifest { return m.manifest }

func (m *Module) OpenPath(path string) (gamemodule.OpenResult, error) {
    // Parse the save, build slots/groups/sections from your engine.
    _ = filepath.Base(path)
    return gamemodule.OpenResult{}, nil
}

func (m *Module) View(slot, section string, query map[string]string) (map[string]any, error) {
    // Return ViewDef-compatible JSON: rows / tools / total / search / categories.
    return map[string]any{"rows": []any{}, "total": 0}, nil
}

func (m *Module) Apply(slot string, operations []map[string]any) (map[string]any, error) {
    // Apply atomically; on error leave the working copy unchanged.
    return map[string]any{"ok": true}, nil
}

func (m *Module) Undo(slot string) (map[string]any, error) { return map[string]any{"ok": true}, nil }
func (m *Module) Redo(slot string) (map[string]any, error) { return map[string]any{"ok": true}, nil }

func (m *Module) ExportSlot(slot, target string) (gamemodule.ExportResult, error) {
    return gamemodule.ExportResult{Path: target}, nil
}

func (m *Module) Close() error {
    m.opened = nil
    return nil
}
```

需要 PS5 支持时再实现可选接口：

- `MatchesSave(path) bool`：按扩展名/文件头声明自己认识的存档；
- `Sections() (gamemodule.SectionsResult, error)`：打开前返回静态分类；
- `ExportWholeForUpload(packPath, outputPath) error`：传回时导出整包；
- `ValidatePack(path) error`：导入包落盘前校验；
- `PS5SaveAdapter`（`BuildImportPack` / `BuildUploadWorkspace` / `VerifyUploadRoundTrip`）：由模块处理游戏专属的 PS5 存档字节格式，例如 GTA VI 的 JSAV/ASAV/SFO/`chives.dat`。宿主只负责通用传输、镜像记录、加解密任务和文件安全校验；当前仓库没有内置参考实现，接口定义见 [`gamemodule/types.go`](../../desktop-wails/gamemodule/types.go)。

## 4. 注册与构建

在 `desktop-wails/modules/register.go` 增加：

```go
module, err := yourgame.New()
if err != nil { return err }
if err := registry.Register(module); err != nil { return err }
```

然后在 `desktop-wails/frontend` 运行 `npm run build`（会自动运行 `scripts/generate-game-modules.mjs` 生成前端模块目录与资产），再从游戏库确认新模块出现。

## 5. 检查清单

- [ ] `module.json` 通过 `gamemodule.ValidateManifest`
- [ ] `module_test.go` 覆盖打开、视图、编辑、批量失败、撤销/重做、导出
- [ ] `go test ./... -count=1` 通过
- [ ] `npm run build` 通过，游戏库/工作台/搜索显示新模块
- [ ] 截图与已知限制已写入 `docs/game-modules/`

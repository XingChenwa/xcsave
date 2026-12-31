"""Standalone xcsave editor demo. Python 3, standard library only."""
import hmac
import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

TOKEN = os.environ["XCSAVE_MODULE_TOKEN"]
WORKSPACE = os.environ.get("XCSAVE_WORKSPACE_ID", "")
DATA_FILE = Path(os.environ["XCSAVE_MODULE_DATA_DIR"]) / "editor-values.json"
DEFAULTS = {}
CATEGORIES = []


def add_slot(prefix, slot, name, level):
    DEFAULTS.update({
        prefix + ".name": name, prefix + ".level": level, prefix + ".mode": "normal",
        prefix + ".extras": "[]", prefix + ".note": "", prefix + ".scale": 1.0, prefix + ".tips": True, prefix + ".slot": slot,
    })
    CATEGORIES.extend([
        {
            "id": prefix + ".profile", "slot": slot, "summary": [prefix + ".name", prefix + ".level", prefix + ".mode"], "group": "角色", "name": "角色资料", "icon": "person", "layout": "rows",
            "description": "修改当前角色，或将同一项应用到其他存档槽。",
            "fields": [
                {"id": prefix + ".slot", "section": "基本资料", "label": "存档名称", "type": "text", "readOnly": True},
                {"id": prefix + ".name", "label": "昵称", "maxLength": 40, "type": "text", "required": True},
                {"id": prefix + ".level", "label": "等级", "section": "成长与难度", "unit": "级", "syncKey": "level", "control": "slider", "type": "integer", "required": True,
                 "min": 1, "max": 100, "help": "可填 1 到 100 的整数"},
                {"id": prefix + ".mode", "label": "难度", "control": "segments", "syncKey": "difficulty", "type": "select", "required": True,
                 "options": [{"label": "普通", "value": "normal"}, {"label": "进阶", "value": "advanced"}]},
            ],
            "actions": [{"label": "套用进阶预设", "confirm": "将当前槽位的等级改为 30 并切换难度？可以撤销。", "set": {prefix + ".level": 30, prefix + ".mode": "advanced"}}],
        },
        {
            "id": prefix + ".display", "slot": slot, "group": "偏好", "name": "显示设置", "icon": "style", "layout": "table",
            "fields": [
                {"id": prefix + ".scale", "label": "界面缩放", "section":"显示/大小", "step": 0.05, "control": "slider", "syncKey": "scale", "type": "number", "min": 0.5, "max": 2, "required": True},
                {"id": prefix + ".tips", "label": "显示新手提示", "section":"显示/提示", "type": "boolean", "syncKey": "tips"},
                {"id": prefix + ".extras", "label": "提示范围", "type": "text", "section":"显示/提示", "control": "multiselect",
                 "visibleWhen":{"field":prefix + ".tips","equals":True},
                 "options":[{"label":"地图","value":"map"},{"label":"物品","value":"bag"}]},
                {"id": prefix + ".note", "section":"备注", "label": "存档备注", "type": "text", "control": "textarea", "maxLength": 200},
            ],
        },
    ])


add_slot("a", "存档 A", "小满", 8)
add_slot("b", "存档 B", "向阳", 12)


def validate(values):
    if not isinstance(values, dict) or set(values) != set(DEFAULTS):
        raise ValueError("字段不完整或包含未知字段")
    for prefix in ("a.", "b."):
        name, level, scale = (values[prefix + key] for key in ("name", "level", "scale"))
        if not isinstance(name, str) or not 1 <= len(name.strip()) <= 40:
            raise ValueError("昵称需要 1 至 40 个字符")
        if type(level) is not int or not 1 <= level <= 100:
            raise ValueError("等级无效")
        if type(scale) not in (float, int) or not 0.5 <= scale <= 2:
            raise ValueError("缩放比例无效")
        if values[prefix + "mode"] not in ("normal", "advanced") or type(values[prefix + "tips"]) is not bool:
            raise ValueError("难度或提示开关无效")
        if not isinstance(values[prefix + "note"], str) or len(values[prefix + "note"]) > 200:
            raise ValueError("备注无效")
        extras = json.loads(values[prefix + "extras"])
        if not isinstance(extras, list) or any(x not in ("map", "bag") for x in extras) or len(extras) != len(set(extras)):
            raise ValueError("提示范围无效")
        if abs(scale * 20 - round(scale * 20)) > 1e-6:
            raise ValueError("请按 0.05 的步长调整缩放")
        if values[prefix + "slot"] != DEFAULTS[prefix + "slot"]:
            raise ValueError("存档名称只读")


def load_values():
    if not DATA_FILE.exists():
        return dict(DEFAULTS)
    values = json.loads(DATA_FILE.read_text(encoding="utf-8"))
    if isinstance(values, dict):
        for prefix in ("a.", "b."):
            values.setdefault(prefix + "note", "")
            values.setdefault(prefix + "extras", "[]")
    validate(values)
    return values


def save_values(values):
    validate(values)
    DATA_FILE.parent.mkdir(exist_ok=True, parents=True)
    temporary = DATA_FILE.with_suffix(".tmp")
    temporary.write_text(json.dumps(values, ensure_ascii=False), encoding="utf-8")
    temporary.replace(DATA_FILE)


class Handler(BaseHTTPRequestHandler):
    def reply(self, status, body):
        raw = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(raw)

    def handle_editor(self):
        if not TOKEN or not hmac.compare_digest(self.headers.get("Authorization", ""), "Bearer " + TOKEN):
            return self.reply(401, {"error": "模块会话无效"})
        if self.path != "/xcsave/editor":
            return self.reply(404, {"error": "接口不存在"})
        try:
            message = ""
            if self.command == "POST":
                length = int(self.headers.get("Content-Length", "0"))
                if not 0 < length <= 1048576:
                    raise ValueError("请求大小无效")
                body = json.loads(self.rfile.read(length))
                if not isinstance(body, dict) or body.get("workspaceId") != WORKSPACE:
                    raise ValueError("工作区不匹配")
                save_values(body.get("values"))
                message = "已保存两个模拟存档槽。"
            self.reply(200, {"schemaVersion": 1, "title": "旅行手记", "message": message,
                             "description": "修改只写入演示数据。", "categories": CATEGORIES, "values": load_values()})
        except (ValueError, TypeError) as error:
            self.reply(400, {"error": str(error)})
        except OSError:
            self.reply(500, {"error": "无法读写演示配置，请检查模块数据目录。"})

    do_GET = do_POST = handle_editor

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    HTTPServer(("127.0.0.1", int(os.environ["XCSAVE_PORT"])), Handler).serve_forever()

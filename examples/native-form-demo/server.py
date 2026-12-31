"""Host-rendered form example, Python 3 stdlib only; no HTML or browser calls."""
import hmac
import json
import os
from pathlib import Path
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT = int(os.environ.get('XCSAVE_PORT', '48766'))
TOKEN = os.environ.get('XCSAVE_MODULE_TOKEN', '')
DATA_DIR = Path(os.environ.get('XCSAVE_MODULE_DATA_DIR', str(Path(__file__).parent / '.data')))
DATA_FILE = DATA_DIR / 'form-values.json'
DEFAULTS = {'player': '演示玩家', 'level': 1, 'enabled': False, 'difficulty': 'normal', 'account': '示例只读值'}
FIELDS = [
    {'id': 'player', 'label': '玩家名字', 'type': 'text', 'required': True},
    {'id': 'level', 'label': '等级', 'type': 'integer', 'min': 1, 'max': 100, 'required': True},
    {'id': 'enabled', 'label': '启用演示选项', 'type': 'boolean'},
    {'id': 'difficulty', 'label': '难度', 'type': 'select', 'options': [
        {'label': '普通', 'value': 'normal'}, {'label': '困难', 'value': 'hard'}]},
    {'id': 'account', 'label': '只读说明', 'type': 'text', 'readOnly': True},
]

def load_values():
    if DATA_FILE.is_file():
        return {**DEFAULTS, **json.loads(DATA_FILE.read_text(encoding='utf-8'))}
    return dict(DEFAULTS)

def document(message=''):
    return {'schemaVersion': 1, 'title': '内置表单演示',
            'description': '宿主绘制表单；保存演示配置到模块数据目录，不会修改游戏存档。',
            'message': message, 'fields': FIELDS, 'values': load_values()}

def validate(values):
    if set(values) != set(DEFAULTS):
        raise ValueError('字段不完整或包含未知字段')
    if not isinstance(values['player'], str) or not values['player'].strip() or len(values['player']) > 100:
        raise ValueError('玩家名字需要 1～100 个字符')
    if type(values['level']) is not int or not 1 <= values['level'] <= 100:
        raise ValueError('等级必须是 1～100 的整数')
    if type(values['enabled']) is not bool or values['difficulty'] not in ('normal', 'hard'):
        raise ValueError('开关或难度无效')
    if values['account'] != DEFAULTS['account']:
        raise ValueError('只读字段不能修改')

class Handler(BaseHTTPRequestHandler):
    def reply(self, status, value):
        data = json.dumps(value, ensure_ascii=False).encode('utf-8')
        self.send_response(status)
        self.send_header('Content-Type', 'application/json; charset=utf-8')
        self.send_header('Cache-Control', 'no-store')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def authorized(self):
        return bool(TOKEN) and hmac.compare_digest(self.headers.get('Authorization', ''), 'Bearer ' + TOKEN)

    def do_GET(self):
        if not self.authorized():
            self.reply(401, {'error': '需要模块会话令牌'})
        elif self.path != '/xcsave/form':
            self.reply(404, {'error': '未知接口'})
        else:
            self.reply(200, document())

    def do_POST(self):
        if not self.authorized():
            self.reply(401, {'error': '需要模块会话令牌'})
            return
        if self.path != '/xcsave/form':
            self.reply(404, {'error': '未知接口'})
            return
        try:
            length = int(self.headers.get('Content-Length', '0'))
            if not 0 < length <= 1048576:
                raise ValueError('请求大小无效')
            body = json.loads(self.rfile.read(length))
            if body.get('workspaceId', '') != os.environ.get('XCSAVE_WORKSPACE_ID', ''):
                raise ValueError('工作区与模块启动时不一致')
            values = body['values']
            validate(values)
            DATA_DIR.mkdir(parents=True, exist_ok=True)
            temporary = DATA_FILE.with_suffix('.tmp')
            temporary.write_text(json.dumps(values, ensure_ascii=False), encoding='utf-8')
            temporary.replace(DATA_FILE)
            self.reply(200, document('演示配置已保存，重新打开模块后仍会保留。'))
        except (ValueError, KeyError, TypeError) as error:
            self.reply(400, {'error': str(error)})

    def log_message(self, format, *args):
        pass  # Tokens and user values are not written to logs.

if __name__ == '__main__':
    HTTPServer(('127.0.0.1', PORT), Handler).serve_forever()

"""Standard editor v2: a real 23,760-row paged model and server-side actions.
Only demo values are written; this module never accesses PS5 save files.
"""
import copy
import hmac
import json
import os
from pathlib import Path
from threading import RLock
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

COUNT = 23760
LOCK = RLock()
ROOT = Path(os.environ.get('XCSAVE_MODULE_DATA_DIR', '.'))
DEST = ROOT / 'demo-values.json'
try:
    BASELINE = json.loads(DEST.read_text('utf-8'))
except (OSError, ValueError):
    BASELINE = {}
VALUES = copy.deepcopy(BASELINE)
UNDO, REDO = [], []
REVISION = 1

def state(message=''):
    return dict(revision=str(REVISION), dirty=VALUES != BASELINE,
                changeCount=len(set(VALUES) | set(BASELINE)) if VALUES != BASELINE else 0,
                undoCount=len(UNDO), redoCount=len(REDO), message=message)

def command(id, label, fields=None, values=None, **extra):
    return dict(id=id, label=label, mutates=True, fields=fields or [], values=values or {}, **extra)

def page(q):
    if q.get('categoryId') != 'stats':
        raise ValueError('分类不存在')
    offset, limit = int(q.get('offset', 0)), int(q.get('limit', 40))
    if offset < 0 or offset > 100000000 or not 1 <= limit <= 100:
        raise ValueError('分页范围无效')
    search = str(q.get('search', ''))[:512].lower()
    ids = [i for i in range(COUNT) if search in f'统计 {i + 1}'.lower()]
    rows = []
    for i in ids[offset:offset + limit]:
        value = VALUES.get(str(i), i)
        rows.append(dict(id=f'r{i}', title=f'统计 {i + 1}', description=f'当前值：{value}', actions=[
            command('edit', '修改数值', [dict(id='value', label='数值', type='integer', min=0, max=1000000)], dict(value=value))]))
    return dict(categoryId='stats', state=state(), offset=offset, limit=limit, total=len(ids), rows=rows,
                actions=[command('all', '全部设为 100', confirm='这将修改所有 23,760 项，包括未加载的页面。'),
                         command('choose', '选择统计项', [dict(id='item', label='统计目录', type='select', picker='catalog')], dict(item='0'))])

def body(handler):
    size = int(handler.headers.get('Content-Length', '0'))
    if not 0 < size <= 1024 * 1024:
        raise ValueError('请求过大或为空')
    return json.loads(handler.rfile.read(size))

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass  # Never log bearer tokens, save contents or request bodies.

    def send(self, data, status=200):
        raw = json.dumps(data, ensure_ascii=False).encode('utf-8')
        self.send_response(status)
        self.send_header('Content-Type', 'application/json; charset=utf-8')
        self.send_header('Content-Length', str(len(raw)))
        self.send_header('Cache-Control', 'no-store')
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        self.handle_editor(False)

    def do_POST(self):
        self.handle_editor(True)

    def handle_editor(self, post):
        global VALUES, BASELINE, REVISION
        token = os.environ.get('XCSAVE_MODULE_TOKEN', '')
        if not token or not hmac.compare_digest(self.headers.get('Authorization', ''), 'Bearer ' + token):
            self.send(dict(error='会话认证失败'), 401)
            return
        with LOCK:
            try:
                parsed = urlparse(self.path)
                path = parsed.path
                if not post:
                    if path == '/xcsave/editor':
                        self.send(dict(schemaVersion=2, title='分页标准编辑器示例', state=state(),
                                       description='23,760 项模拟统计数据；按页读取，原生动作与远程选项。',
                                       categories=[dict(id='stats', name='全部统计', group='示例', slot='模拟存档')]))
                        return
                    if path != '/xcsave/editor/page':
                        self.send(dict(error='接口不存在'), 404)
                        return
                    query = {k: v[0] for k, v in parse_qs(parsed.query).items()}
                    query['search'] = query.pop('q', '')
                    self.send(page(query))
                    return
                payload = body(self)
                if payload.get('workspaceId', '') != os.environ.get('XCSAVE_WORKSPACE_ID', '') or payload.get('revision') != str(REVISION):
                    self.send(dict(error='会话版本已变化，请刷新'), 409)
                    return
                if path in ('/xcsave/editor/action', '/xcsave/editor/options'):
                    current = page(payload['query'])
                    row_id, action_id = payload.get('rowId', ''), payload.get('actionId')
                    actions = current['actions'] if not row_id else next((r['actions'] for r in current['rows'] if r['id'] == row_id), [])
                    action = next((a for a in actions if a['id'] == action_id), None)
                    if not action:
                        raise ValueError('动作不属于当前页')
                    if path.endswith('/options'):
                        if action_id != 'choose' or payload.get('fieldId') != 'item':
                            raise ValueError('目录字段无效')
                        search = str(payload.get('search', ''))[:512]
                        matches = [dict(label=f'统计 {i + 1}', value=str(i)) for i in range(COUNT) if search in f'统计 {i + 1}']
                        start = int(payload.get('offset', 0))
                        if start < 0:
                            raise ValueError('分页无效')
                        self.send(dict(options=matches[start:start + 100], offset=start, total=len(matches)))
                        return
                    values = payload.get('values', {})
                    if set(values) != {f['id'] for f in action['fields']}:
                        raise ValueError('动作参数不完整')
                    next_values = copy.deepcopy(VALUES)
                    if action_id == 'edit':
                        value = values['value']
                        if type(value) != int or not 0 <= value <= 1000000:
                            raise ValueError('数值超出范围')
                        next_values[row_id[1:]] = value
                    elif action_id == 'all':
                        next_values = {str(i): 100 for i in range(COUNT)}
                    else:
                        item = int(values['item'])
                        if not 0 <= item < COUNT:
                            raise ValueError('目录选项无效')
                        next_values[str(item)] = 100
                    UNDO.append(VALUES)
                    del UNDO[:-20]
                    REDO.clear()
                    VALUES = next_values
                elif path == '/xcsave/editor/history':
                    operation = payload.get('operation')
                    if operation not in ('undo', 'redo'):
                        raise ValueError('历史操作无效')
                    source, target = (UNDO, REDO) if operation == 'undo' else (REDO, UNDO)
                    if not source:
                        raise ValueError('没有可用的历史记录')
                    target.append(VALUES)
                    VALUES = source.pop()
                elif path == '/xcsave/editor/save':
                    ROOT.mkdir(parents=True, exist_ok=True)
                    temporary = DEST.with_suffix('.tmp')
                    temporary.write_text(json.dumps(VALUES), 'utf-8')
                    temporary.replace(DEST)
                    BASELINE = copy.deepcopy(VALUES)
                else:
                    self.send(dict(error='接口不存在'), 404)
                    return
                REVISION += 1
                self.send(state('修改已保存' if path.endswith('/save') else '操作已暂存，保存后写入文件'))
            except (ValueError, KeyError, TypeError, OSError) as error:
                self.send(dict(error=str(error)), 400)

if __name__ == '__main__':
    ThreadingHTTPServer(('127.0.0.1', int(os.environ['XCSAVE_PORT'])), Handler).serve_forever()

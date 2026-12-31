"""TEST ONLY: three isolated loopback API fixtures, never a production fallback.

No real credentials, emails, game data or encryption operations are used. The
download is a ZIP containing an ordinary text fixture, not a playable save.
"""
from __future__ import annotations

import argparse
from contextlib import AbstractContextManager
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import io
import json
from pathlib import Path
import re
import secrets
import threading
import time
from urllib.parse import parse_qs, urlsplit
import zipfile


HUB_TOKEN = 'H' * 43
NEXUS_TOKEN = 'N' * 48
TEST_CODE = '123456'
TEST_PASSWORD = 'only-for-contract-tests'
SAVE_ID = 'a' * 48
JOB_ID = 'b' * 32
CHUNK_SIZE = 128 * 1024
TEST_LIMIT = 8 * 1024 * 1024


def fixture_zip():
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, 'w', compression=zipfile.ZIP_DEFLATED) as bundle:
        info = zipfile.ZipInfo('CONTRACT-TEST-ONLY.txt', date_time=(2026, 1, 1, 0, 0, 0))
        bundle.writestr(info, b'Not a game save. Native mobile API test fixture only.\n')
    return stream.getvalue()


class FixtureState:
    def __init__(self, fail_edge_once=False):
        self.lock = threading.RLock()
        self.user = {'id': '10001', 'name': '契约测试用户', 'email': 'native@example.invalid'}
        self.hub_active = False
        self.nexus_active = False
        self.nexus_tokens = {NEXUS_TOKEN}
        self.device_code = ''
        self.device_polls = 0
        self.challenges = {}
        self.uploads = {}
        self.job_polls = 0
        self.job_created = False
        self.tickets = {}
        self.fail_edge_once = fail_edge_once
        self.edge_failed = False
        self.requests = {}
        self.credential_violations = 0
        self.result = fixture_zip()
        self.digest = hashlib.sha256(self.result).hexdigest()

    def share(self):
        return {'id': SAVE_ID, 'title': '接口测试夹具（不是游戏存档）', 'titleId': 'PPSA00000',
                'description': 'Only a text fixture inside a ZIP; not a playable game save.',
                'created': 1798156800, 'status': 'approved', 'size': len(self.result),
                'digest': self.digest, 'files': ['CONTRACT-TEST-ONLY.txt'], 'slots': 1,
                'platform': 'ps5', 'author': 'Contract fixture', 'authorId': '10001'}


class LoopbackServer(ThreadingHTTPServer):
    daemon_threads = True

    def server_bind(self):
        # Avoid platform-dependent FQDN lookup for a loopback-only test service.
        from socketserver import TCPServer
        TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]


class FixtureHandler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def log_message(self, *args):
        pass

    @property
    def state(self):
        return self.server.fixture

    def send(self, status, value=None, *, body=None, headers=None):
        if body is None:
            body = json.dumps(value, ensure_ascii=False, separators=(',', ':')).encode('utf-8')
            content_type = 'application/json; charset=utf-8'
        else:
            content_type = 'application/octet-stream'
        response_headers = {'Content-Type': content_type, 'Cache-Control': 'private, no-store', **(headers or {})}
        self.send_response(status)
        self.send_header('Content-Length', str(len(body)))
        for key, value in response_headers.items():
            self.send_header(key, str(value))
        self.end_headers()
        if self.command != 'HEAD':
            self.wfile.write(body)

    def error(self, status, message):
        return self.send(status, {'error': message})

    def read(self):
        length = int(self.headers.get('Content-Length', '0'))
        if length < 0 or length > TEST_LIMIT:
            raise ValueError('Fixture request exceeds its 8 MiB test-only limit')
        return self.rfile.read(length)

    def json_body(self, allowed=(), required=()):
        if not self.headers.get('Content-Type', '').startswith('application/json'):
            raise ValueError('需要 application/json')
        value = json.loads(self.body or b'{}')
        if not isinstance(value, dict) or set(value) - set(allowed) or set(required) - set(value):
            raise ValueError('请求字段不符合契约')
        return value

    def hub_auth(self):
        return self.state.hub_active and self.headers.get('Authorization') == 'Bearer ' + HUB_TOKEN

    def nexus_auth(self, jobs=False):
        token = self.headers.get('X-Worker-Key', '') if jobs else self.headers.get('Authorization', '').removeprefix('Bearer ')
        return self.state.nexus_active and token in self.state.nexus_tokens

    def challenge(self, body, purpose):
        challenge = self.state.challenges.get(body.get('challengeId'))
        if not challenge or challenge['purpose'] != purpose or body.get('code') != TEST_CODE:
            raise ValueError('验证码不正确、用途不匹配或已失效')
        del self.state.challenges[body['challengeId']]
        return challenge

    def serve_hub(self, path, query):
        s = self.state
        if self.headers.get('X-Worker-Key') or self.headers.get('Authorization') in ('Bearer ' + NEXUS_TOKEN, 'Bearer ' + 'R' * 48):
            s.credential_violations += 1
            return self.error(403, 'SaveNexus credential reached the hub fixture')
        if path == '/v2/auth/capabilities' and self.command == 'GET':
            return self.send(200, {'passwordLogin': True, 'emailCodeLogin': True, 'emailRegistration': True,
                                   'passwordReset': True, 'websiteLogin': 'oauth', 'nativeLogin': ['password', 'email-code'],
                                   'emailDeliveryReady': True, 'minimumPasswordLength': 12, 'maximumPasswordLength': 128})
        if path == '/v2/auth/password/login' and self.command == 'POST':
            body = self.json_body(('email', 'password'), ('email', 'password'))
            if body['email'].lower().strip() != s.user['email'] or body['password'] != TEST_PASSWORD:
                return self.error(401, '邮箱或密码不正确')
            s.hub_active = True
            return self.send(200, {'token': HUB_TOKEN, 'user': s.user, 'permissions': []})
        if path == '/v2/auth/email/code' and self.command == 'POST':
            body = self.json_body(('email', 'purpose'), ('email', 'purpose'))
            if body['purpose'] not in ('login', 'register', 'delete', 'password-reset'):
                return self.error(400, '验证码用途无效')
            if body['purpose'] == 'delete' and (not self.hub_auth() or body['email'] != s.user['email']):
                return self.error(401, '请使用当前账号的注册邮箱')
            identity = secrets.token_urlsafe(32)
            s.challenges[identity] = body
            return self.send(200, {'challengeId': identity, 'expiresAt': int(time.time()) + 600, 'retryAfter': 60})
        if path == '/v2/auth/email/verify' and self.command == 'POST':
            body = self.json_body(('challengeId', 'code', 'purpose', 'name', 'acceptedTerms'), ('challengeId', 'code', 'purpose'))
            if body['purpose'] not in ('login', 'register') or body['purpose'] == 'register' and body.get('acceptedTerms') is not True:
                return self.error(400, '请确认注册条款')
            self.challenge(body, body['purpose'])
            s.hub_active = True
            return self.send(200, {'token': HUB_TOKEN, 'user': s.user, 'permissions': []})
        if path == '/v2/auth/password/register' and self.command == 'POST':
            body = self.json_body(('challengeId', 'code', 'name', 'password', 'acceptedTerms'), ('challengeId', 'code', 'password', 'acceptedTerms'))
            if body['acceptedTerms'] is not True or not 12 <= len(body['password']) <= 128:
                return self.error(400, '请确认条款并提供 12–128 位密码')
            self.challenge(body, 'register')
            s.hub_active = True
            return self.send(200, {'token': HUB_TOKEN, 'user': s.user, 'permissions': []})
        if path == '/v2/auth/password/reset' and self.command == 'POST':
            body = self.json_body(('challengeId', 'code', 'password'), ('challengeId', 'code', 'password'))
            self.challenge(body, 'password-reset')
            if not 12 <= len(body['password']) <= 128:
                return self.error(400, '密码长度无效')
            s.hub_active = False
            return self.send(200, {'updated': True})
        if path == '/v2/auth/me' and self.command == 'GET':
            return self.send(200, {'user': s.user, 'permissions': []}) if self.hub_auth() else self.error(401, 'account_session_invalid')
        if path == '/v2/auth/logout' and self.command == 'POST':
            s.hub_active = False
            return self.send(200, {'signedIn': False})
        if path == '/v2/auth/account' and self.command == 'DELETE':
            if not self.hub_auth():
                return self.error(401, '请先登录')
            body = self.json_body(('challengeId', 'code', 'confirm'), ('challengeId', 'code', 'confirm'))
            if body['confirm'] is not True:
                return self.error(400, '请确认永久删除')
            self.challenge(body, 'delete')
            s.hub_active = False
            return self.send(200, {'deleted': True})
        if path == '/v2/saves' and self.command == 'GET':
            if query.get('mine') == ['1'] and not self.hub_auth():
                return self.error(401, '请先登录')
            return self.send(200, [s.share()])
        if path == '/v2/saves/' + SAVE_ID + '/download' and self.command in ('GET', 'HEAD'):
            if not self.hub_auth():
                return self.error(401, '请先登录')
            return self.send(200, body=s.result, headers={'Content-Type': 'application/zip', 'Content-Disposition': 'attachment; filename="contract-fixture.zip"'})
        if path == '/v2/modules' and self.command == 'GET':
            if query.get('runtime') != ['native'] or query.get('os', [''])[0] not in ('android', 'ios') or query.get('arch') != ['arm64']:
                return self.error(400, '需要手机原生系统与架构')
            return self.send(200, {'schemaVersion': 1, 'modules': []})
        return self.error(404, 'Endpoint is absent from the existing hub API')

    def accept_chunk(self, path, query, data):
        match = re.fullmatch(r'/slot/api/v1/jobs/uploads/chunk/(\d{1,5})', path)
        upload = self.state.uploads.get(query.get('upload_id', [''])[0])
        if not match or upload is None:
            return self.error(404, 'Unknown fixture upload/index')
        index = int(match[1])
        expected = min(CHUNK_SIZE, upload['total_size'] - index * CHUNK_SIZE)
        if expected <= 0 or len(data) != expected:
            return self.error(400, 'Chunk index or byte length mismatch')
        previous = upload['chunks'].get(index)
        if previous is not None and previous != data:
            return self.error(409, 'Same chunk identity cannot change its bytes')
        upload['chunks'][index] = data
        return self.send(200, {'ok': True})

    def serve_nexus(self, path, query):
        s = self.state
        if self.headers.get('Authorization') == 'Bearer ' + HUB_TOKEN or self.headers.get('X-Worker-Key') == HUB_TOKEN:
            s.credential_violations += 1
            return self.error(403, 'Hub credential reached the SaveNexus fixture')
        if path == '/device/start' and self.command == 'POST':
            self.json_body(('app', 'device', 'remember'), ('app', 'device', 'remember'))
            s.device_code = secrets.token_urlsafe(32)
            s.device_polls = 0
            return self.send(200, {'user_code': 'ABCDE-12345', 'device_code': s.device_code, 'expires_in': 600, 'interval': 3})
        if path == '/device/token' and self.command == 'POST':
            body = self.json_body(('device_code',), ('device_code',))
            if not s.device_code or body['device_code'] != s.device_code:
                return self.error(400, 'invalid_device_code')
            s.device_polls += 1
            if s.device_polls == 1:
                return self.send(200, {'state': 'pending', 'interval': 3})
            s.nexus_active = True
            return self.send(200, {'state': 'approved', 'token': NEXUS_TOKEN, 'username': 'fixture-user', 'expires_in': 3600})
        if path in ('/me', '/renew', '/logout'):
            if not self.nexus_auth():
                return self.error(401, 'invalid_token')
            if path == '/me' and self.command == 'GET':
                return self.send(200, {'user': {'username': 'fixture-user'}})
            if path == '/renew' and self.command == 'POST':
                s.nexus_tokens = {'R' * 48}
                return self.send(200, {'token': 'R' * 48, 'expires_in': 3600})
            if path == '/logout' and self.command == 'POST':
                s.nexus_active = False
                return self.send(200, {'ok': True})
        if not path.startswith('/slot/'):
            return self.error(404, 'Endpoint is absent from the SaveNexus fixture')
        if not self.nexus_auth(jobs=True):
            return self.error(401, 'authorize_device')
        prefix = '/slot/api/v1/jobs'
        if path == prefix + '/uploads/init' and self.command == 'POST':
            body = self.json_body(('total_size', 'sha256', 'content_type'), ('total_size', 'sha256', 'content_type'))
            if not 0 < body['total_size'] <= TEST_LIMIT or not re.fullmatch('[0-9a-f]{64}', body['sha256']) or not body['content_type'].startswith('multipart/form-data;'):
                return self.error(400, 'Invalid multipart metadata')
            identity = secrets.token_hex(16)
            s.uploads[identity] = {**body, 'chunks': {}}
            return self.send(200, {'upload_id': identity, 'chunk_size': CHUNK_SIZE})
        if path.startswith(prefix + '/uploads/chunk/') and self.command == 'POST':
            return self.accept_chunk(path, query, self.body)
        if path == prefix + '/uploads/complete' and self.command == 'POST':
            upload = s.uploads.get(query.get('upload_id', [''])[0])
            if upload is None:
                return self.error(404, 'Unknown upload ID')
            content = b''.join(upload['chunks'][index] for index in sorted(upload['chunks']))
            if len(content) != upload['total_size'] or hashlib.sha256(content).hexdigest() != upload['sha256']:
                return self.error(409, 'Upload has missing or changed bytes')
            s.job_created, s.job_polls = True, 0
            return self.send(200, {'job_id': JOB_ID})
        if path == prefix + '/' + JOB_ID and self.command == 'GET':
            if not s.job_created:
                return self.error(404, 'Unknown job ID')
            s.job_polls += 1
            return self.send(200, {'job_id': JOB_ID, 'status': 'processing' if s.job_polls == 1 else 'done', 'retry_after_seconds': 0.01})
        if path == prefix + '/' + JOB_ID + '/result' and self.command in ('GET', 'HEAD'):
            if not s.job_created or s.job_polls < 2:
                return self.send(202, {'status': 'processing', 'retry_after_seconds': 0.01})
            return self.send(200, body=s.result, headers={'ETag': '"' + s.digest + '"', 'Content-Type': 'application/zip'})
        if path == prefix + '/edge-ticket' and self.command == 'POST':
            target, size = self.headers.get('X-SG-Path', ''), self.headers.get('X-SG-Size', '')
            if not (re.fullmatch(r'/api/v1/jobs/uploads/chunk/\d{1,5}\?upload_id=[a-f0-9]{32}', target) or target == '/api/v1/jobs/' + JOB_ID + '/result') or not size.isdigit():
                return self.error(400, 'Ticket path/size not allowed')
            ticket, proof = secrets.token_hex(32), secrets.token_hex(16)
            s.tickets[ticket] = {'proof': proof, 'path': '/slot' + target, 'size': int(size)}
            return self.send(200, {'ticket': ticket, 'proof': proof})
        return self.error(404, 'Endpoint is absent from the existing SaveNexus API')

    def serve_cdn(self, path):
        s = self.state
        prohibited = ('Authorization', 'Cookie', 'X-Worker-Key', 'X-Moon-Session', 'Origin', 'Range')
        if any(self.headers.get(header) for header in prohibited):
            s.credential_violations += 1
            return self.error(403, 'Origin credentials must not reach the CDN fixture')
        match = re.fullmatch(r'/_sgx/([ur])/([0-9a-f]{64})', path)
        ticket = s.tickets.get(match[2]) if match else None
        if ticket is None:
            return self.error(404, 'Unknown ticket')
        if s.fail_edge_once and not s.edge_failed:
            s.edge_failed = True
            return self.error(503, 'Injected test-only CDN outage')
        headers = {'X-SG-Proof': ticket['proof'], 'Cache-Control': 'private, no-store'}
        if match[1] == 'u' and self.command == 'POST':
            if len(self.body) != ticket['size']:
                return self.error(400, 'Ticket length mismatch')
            target = urlsplit(ticket['path'])
            # The ordinary chunk response must also carry the edge proof.
            original_send = self.send
            self.send = lambda status, value=None, **kw: original_send(status, value, **{**kw, 'headers': {**kw.get('headers', {}), **headers}})
            return self.accept_chunk(target.path, parse_qs(target.query), self.body)
        if match[1] == 'r' and self.command == 'GET':
            return self.send(200, body=s.result, headers={**headers, 'ETag': '"' + s.digest + '"', 'Content-Type': 'application/zip'})
        return self.error(405, 'Ticket method mismatch')

    def dispatch(self):
        try:
            self.body = self.read()
            parsed = urlsplit(self.path)
            with self.state.lock:
                key = self.server.service + ' ' + self.command + ' ' + parsed.path
                self.state.requests[key] = self.state.requests.get(key, 0) + 1
                if parsed.path == '/_test/stats':
                    return self.send(200, {'requests': self.state.requests, 'credentialViolations': self.state.credential_violations, 'testOnly': True})
                if self.server.service == 'hub':
                    return self.serve_hub(parsed.path, parse_qs(parsed.query))
                if self.server.service == 'nexus':
                    return self.serve_nexus(parsed.path, parse_qs(parsed.query))
                return self.serve_cdn(parsed.path)
        except (ValueError, TypeError, KeyError, json.JSONDecodeError) as error:
            return self.error(400, str(error))
        except (BrokenPipeError, ConnectionResetError):
            pass

    do_GET = do_POST = do_DELETE = do_HEAD = dispatch


class NativeMobileMock(AbstractContextManager):
    def __init__(self, *, fail_edge_once=False, hub_port=0, nexus_port=0, cdn_port=0):
        self.state = FixtureState(fail_edge_once)
        self.servers = []
        for service, port in (('hub', hub_port), ('nexus', nexus_port), ('cdn', cdn_port)):
            server = LoopbackServer(('127.0.0.1', port), FixtureHandler)
            server.service, server.fixture = service, self.state
            self.servers.append(server)
        self.addresses = {server.service: 'http://127.0.0.1:' + str(server.server_port) for server in self.servers}

    def __enter__(self):
        for server in self.servers:
            threading.Thread(target=server.serve_forever, kwargs={'poll_interval': 0.05}, daemon=True).start()
        return self

    def __exit__(self, *args):
        for server in self.servers:
            server.shutdown()
            server.server_close()

    def fixture_config(self):
        return {'testOnly': True, 'hub': self.addresses['hub'] + '/v2', 'saveNexus': self.addresses['nexus'],
                'saveNexusCDN': self.addresses['cdn'], 'testAccount': {'email': self.state.user['email'], 'password': TEST_PASSWORD},
                'testEmailCode': TEST_CODE, 'fixtureNotice': 'Only a text ZIP, not a game save; never ship these test origins/credentials'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state-file', type=Path)
    parser.add_argument('--hub-port', type=int, default=0)
    parser.add_argument('--nexus-port', type=int, default=0)
    parser.add_argument('--cdn-port', type=int, default=0)
    parser.add_argument('--fail-edge-once', action='store_true')
    args = parser.parse_args()
    with NativeMobileMock(fail_edge_once=args.fail_edge_once, hub_port=args.hub_port, nexus_port=args.nexus_port, cdn_port=args.cdn_port) as mock:
        config = mock.fixture_config()
        if args.state_file:
            args.state_file.parent.mkdir(parents=True, exist_ok=True)
            args.state_file.write_text(json.dumps(config, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
        print(json.dumps(config, ensure_ascii=False), flush=True)
        try:
            threading.Event().wait()
        except KeyboardInterrupt:
            pass


if __name__ == '__main__':
    main()

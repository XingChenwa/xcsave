"""Temporary loopback Maven transport for this Windows build environment."""
from http.server import ThreadingHTTPServer,BaseHTTPRequestHandler
from pathlib import Path
from urllib.request import urlopen
from urllib.error import HTTPError
import hashlib,threading

ROOT=Path(__file__).resolve().parents[1]
CACHE=ROOT/'.build-maven-cache'
CACHE.mkdir(exist_ok=True)
ORIGINS={'google':'https://dl.google.com/dl/android/maven2/','central':'https://repo.maven.apache.org/maven2/','plugins':'https://plugins.gradle.org/m2/'}
guard=threading.Lock()
locks={}
class Handler(BaseHTTPRequestHandler):
    def log_message(self,*args):pass
    def do_HEAD(self):self.serve(False)
    def do_GET(self):self.serve(True)
    def serve(self,body):
        kind,sep,path=self.path.lstrip('/').partition('/')
        if kind not in ORIGINS or not sep or '?' in path or '..' in path or '\\' in path:
            self.send_error(404);return
        if kind!='central' and path.startswith(('org/jetbrains/','org/jetbrains/')):
            self.send_error(404);return
        digest=hashlib.sha256(self.path.encode()).hexdigest()
        file=CACHE/digest
        with guard:lock=locks.setdefault(digest,threading.Lock())
        try:
            with lock:
                if not file.is_file():
                    with urlopen(ORIGINS[kind]+path,timeout=45) as reply:
                        data=reply.read(128*1024*1024+1)
                        if len(data)>128*1024*1024:raise ValueError('Artifact too large')
                    partial=file.with_suffix('.partial');partial.write_bytes(data);partial.replace(file)
            self.send_response(200);self.send_header('Content-Length',str(file.stat().st_size));self.end_headers()
            if body:
                with file.open('rb') as source:
                    while block:=source.read(1024*1024):self.wfile.write(block)
        except HTTPError as failure:self.send_error(404 if failure.code in (403,404) else 502)
        except (BrokenPipeError,ConnectionResetError):pass
        except Exception:
            self.send_error(502)
server=ThreadingHTTPServer(('127.0.0.1',64227),Handler)
(ROOT/'.build-maven-port.txt').write_text(str(server.server_port))
print('Loopback Maven proxy on',server.server_port,flush=True)
server.serve_forever()

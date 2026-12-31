#!/usr/bin/env python3
"""Minimal external module demo for xcsave.

The host launches this backend with:
  XCSAVE_PORT / XCSAVE_BRIDGE_URL / XCSAVE_BRIDGE_TOKEN
  XCSAVE_MODULE_ID / XCSAVE_MODULE_DIR / XCSAVE_DATA_DIR
  XCSAVE_WORKSPACE_ID / XCSAVE_WORKSPACE_PATH / XCSAVE_WORKSPACE_PACK (when a Raw workspace matches)
and embeds http://127.0.0.1:{port}/ in its own WebView.

This file is only a template/demo: a real module (e.g. Save Garage's editor)
keeps its own backend/UI and calls the same Host Bridge endpoints for
workspaces and PS5 return. Game-specific parsing/editing stays in the module.
"""

from __future__ import annotations

import html
import http.client
import json
import os
import sys
from urllib.parse import urlsplit, quote
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HOST = "127.0.0.1"
PORT = int(os.environ.get("XCSAVE_PORT", "48765"))
BRIDGE_URL = os.environ.get("XCSAVE_BRIDGE_URL", "")
BRIDGE_TOKEN = os.environ.get("XCSAVE_BRIDGE_TOKEN", "")
MODULE_ID = os.environ.get("XCSAVE_MODULE_ID", "external-editor-demo")
WORKSPACE_ID = os.environ.get("XCSAVE_WORKSPACE_ID", "")
WORKSPACE_PATH = os.environ.get("XCSAVE_WORKSPACE_PATH", "")

PAGE = """<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>外部模块示例 · xcsave</title>
<style>
  :root { color-scheme: light; --ink:#0f172a; --muted:#64748b; --line:#e2e8f0; --bg:#f8fafc; --brand:#2563eb; }
  * { box-sizing: border-box; }
  body { margin:0; background:var(--bg); color:var(--ink); font:14px/1.6 "Segoe UI", "Microsoft YaHei", sans-serif; }
  main { max-width: 980px; margin: 0 auto; padding: 32px 24px 64px; }
  header { display:flex; align-items:center; gap:14px; margin-bottom:24px; }
  .mark { width:44px; height:44px; border-radius:14px; background:linear-gradient(135deg,#2563eb,#7c3aed); color:#fff; display:grid; place-items:center; font-weight:700; }
  h1 { font-size:24px; margin:0; }
  .sub { color:var(--muted); margin:2px 0 0; }
  .grid { display:grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap:14px; }
  .card { background:#fff; border:1px solid var(--line); border-radius:16px; padding:16px 18px; box-shadow:0 6px 18px rgba(15,23,42,.04); }
  .card h2 { font-size:14px; margin:0 0 8px; }
  code { font-family: "Cascadia Code", Consolas, monospace; font-size: 12px; background:#f1f5f9; padding:1px 5px; border-radius:5px; word-break:break-all; }
  button { cursor:pointer; border:1px solid var(--line); background:#fff; border-radius:10px; padding:8px 12px; font:inherit; margin:4px 6px 4px 0; }
  button.primary { background:var(--brand); border-color:var(--brand); color:#fff; }
  button:disabled { opacity:.5; cursor:not-allowed; }
  pre { background:#0f172a; color:#e2e8f0; border-radius:12px; padding:12px 14px; overflow:auto; max-height:260px; font-size:12px; }
  .note { color:var(--muted); font-size:12px; }
  .row { display:flex; flex-wrap:wrap; align-items:center; gap:6px; }
</style>
</head>
<body>
<main>
  <header>
    <div class="mark">EXT</div>
    <div>
      <h1>外部模块示例</h1>
      <p class="sub">自带 Python 后端 + HTML UI；通过 Host Bridge 读取工作区并发起 PS5 传回。</p>
    </div>
  </header>

  <div class="grid">
    <section class="card">
      <h2>宿主注入的信息</h2>
      <p>模块 ID：<code>__MODULE_ID__</code></p>
      <p>Host Bridge：<code>__BRIDGE_URL__</code></p>
      <p>工作区 ID：<code>__WORKSPACE_ID__</code></p>
      <p>工作区路径：<code>__WORKSPACE_PATH__</code></p>
      <p class="note">页面通过本机模块后端访问工作区。Host Bridge 令牌只保存在后端。</p>
    </section>
    <section class="card">
      <h2>Host Bridge</h2>
      <div class="row">
        <button id="load-context" class="primary">读取 context</button>
        <button id="load-workspaces">列出工作区</button>
        <button id="open-folder" disabled>打开工作区文件夹</button>
      </div>
      <p class="note" id="bridge-status">尚未请求 Bridge。</p>
    </section>
  </div>

  <section class="card" style="margin-top:14px">
    <h2>工作区（Raw）</h2>
    <div class="row">
      <button id="return-preview" disabled>准备传回 PS5（不加密）</button>
      <button id="return-confirm" class="primary" disabled>确认传回（加密 + 连接 PS5）</button>
      <button id="upload-status">查询传回状态</button>
    </div>
    <p class="note">工作区内的 <code>image-NNN/&lt;leaf&gt;/...</code> 由模块/用户自行编辑；宿主只负责差异、加密和 PS5 传输。</p>
    <pre id="output">等待操作…</pre>
  </section>
</main>
<script>
const selectedWorkspace = "__WORKSPACE_ID__";
document.getElementById("open-folder").disabled = !selectedWorkspace;
document.getElementById("return-preview").disabled = !selectedWorkspace;
let returnToken = "";

function show(value) {
  document.getElementById("output").textContent =
    typeof value === "string" ? value : JSON.stringify(value, null, 2);
}

async function bridge(path, method = "GET", body) {
  const response = await fetch("/bridge/v1" + path, {
    method,
    headers: {
      "X-Module-Request": "1",
      ...(body ? {"Content-Type": "application/json"} : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await response.text();
  let payload;
  try { payload = text ? JSON.parse(text) : {}; } catch { payload = text; }
  if (!response.ok) throw new Error((payload && payload.error) || ("HTTP " + response.status));
  return payload;
}

document.getElementById("load-context").onclick = async () => {
  try {
    const context = await bridge("/context");
    show(context);
    document.getElementById("bridge-status").textContent = "Bridge 在线：" + context.hostVersion;
  } catch (error) { show(String(error)); }
};
document.getElementById("load-workspaces").onclick = async () => {
  try {
    const result = await bridge("/workspaces");
    show(result);
  } catch (error) { show(String(error)); }
};
document.getElementById("open-folder").onclick = async () => {
  try {
    if (!selectedWorkspace) throw new Error("请先列出工作区");
    show(await bridge("/workspaces/" + encodeURIComponent(selectedWorkspace) + "/open-folder", "POST", {}));
  } catch (error) { show(String(error)); }
};
document.getElementById("return-preview").onclick = async () => {
  try {
    if (!selectedWorkspace) throw new Error("请先列出工作区");
    const preview = await bridge("/workspaces/" + encodeURIComponent(selectedWorkspace) + "/return", "POST", {});
    returnToken = preview.confirmationToken || "";
    document.getElementById("return-confirm").disabled = !returnToken;
    show(preview);
  } catch (error) { show(String(error)); }
};
document.getElementById("return-confirm").onclick = async () => {
  try {
    if (!selectedWorkspace || !returnToken) throw new Error("请先准备传回");
    show(await bridge("/workspaces/" + encodeURIComponent(selectedWorkspace) + "/return/confirm", "POST", {token: returnToken}));
  } catch (error) { show(String(error)); }
};
document.getElementById("upload-status").onclick = async () => {
  try { show(await bridge("/upload/status")); } catch (error) { show(String(error)); }
};
</script>
</body>
</html>
"""


def render_page() -> bytes:
    page = PAGE
    for key, value in {
        "MODULE_ID": MODULE_ID,
        "BRIDGE_URL": BRIDGE_URL,
        "WORKSPACE_ID": WORKSPACE_ID,
        "WORKSPACE_PATH": WORKSPACE_PATH,
    }.items():
        page = page.replace("__" + key + "__", html.escape(value, quote=True))
    return page.encode("utf-8")


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt: str, *args) -> None:  # keep host log concise
        sys.stdout.write("%s - %s\n" % (self.address_string(), fmt % args))
        sys.stdout.flush()

    def do_GET(self) -> None:  # noqa: N802
        if self.headers.get("Host") != f"{HOST}:{PORT}":
            self.send_error(403)
            return
        path = self.path.split("?", 1)[0]
        if path in ("/bridge/v1/context", "/bridge/v1/workspaces", "/bridge/v1/upload/status"):
            self._bridge(path)
            return
        if path in ("/", "/index.html"):
            body = render_page()
            self._send(200, "text/html; charset=utf-8", body)
            return
        if path == "/health":
            self._send(200, "application/json; charset=utf-8", b'{"ok":true}')
            return
        if path == "/api/info":
            info = {
                "module": MODULE_ID,
                "bridgeUrl": BRIDGE_URL,
                "workspaceId": WORKSPACE_ID,
                "workspacePath": WORKSPACE_PATH,
                "port": PORT,
            }
            self._send(200, "application/json; charset=utf-8", json.dumps(info).encode("utf-8"))
            return
        self._send(404, "application/json; charset=utf-8", b'{"error":"not found"}')

    def do_POST(self):
        base = "/bridge/v1/workspaces/" + quote(WORKSPACE_ID, safe="") + "/"
        if not WORKSPACE_ID or self.path not in {base + op for op in ("open-folder", "return", "return/confirm")}:
            self.send_error(403)
            return
        self._bridge(self.path)

    def _bridge(self, path):
        if (self.headers.get("Host") != f"{HOST}:{PORT}" or
                self.headers.get("X-Module-Request") != "1" or
                self.headers.get("Sec-Fetch-Site") != "same-origin" or not BRIDGE_TOKEN):
            self.send_error(403)
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 <= length <= 65536:
                raise ValueError()
            bridge = urlsplit(BRIDGE_URL)
            if bridge.hostname != HOST or bridge.scheme != "http":
                raise ValueError()
            conn = http.client.HTTPConnection(HOST, bridge.port, timeout=30)
            try:
                conn.request(self.command, path, self.rfile.read(length), {
                    "Authorization": "Bearer " + BRIDGE_TOKEN,
                    "Content-Type": "application/json",
                })
                response = conn.getresponse()
                self._send(response.status, "application/json; charset=utf-8", response.read())
            finally:
                conn.close()
        except (ValueError, OSError, http.client.HTTPException):
            self._send(502, "application/json", b'{"error":"Host Bridge unavailable"}')

    def _send(self, status: int, content_type: str, body: bytes) -> None:
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)


def main() -> None:
    server = ThreadingHTTPServer((HOST, PORT), Handler)
    print(f"external-editor-demo listening on http://{HOST}:{PORT}/ (bridge={BRIDGE_URL}, workspace={WORKSPACE_PATH})", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()

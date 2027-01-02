#!/usr/bin/env python3
"""Fail closed on non-client files and common credentials before publication.

Run against the exported repository. Diagnostics contain file names only.
This is a conservative source check, not a guarantee that every secret is known.
"""
import io
import ipaddress
from pathlib import Path
import re
import subprocess
import zipfile

ROOT = Path(__file__).resolve().parents[1]
TOP = {'desktop-wails','modulehub','native-modules','mobile-native','ui-shared','examples','docs','scripts','.github',
       '.gitattributes','third_party','.gitignore','AGENTS.md','README.md','README.zh-CN.md','LICENSE','NOTICE','CLIENT-SOURCE-MANIFEST.json'}
DENY_PARTS = {'module-server','node_modules','__pycache__','.gradle','.build-maven-cache','xcuserdata',
              'DerivedData','test-output','iosmodules','Frameworks'}
DENY_SUFFIXES = {'.db','.sqlite','.sqlite3','.keystore','.jks','.p12','.p8','.pem','.key',
                 '.mobileprovision','.provisionprofile','.log','.bak','.tmp','.exe','.dll','.aar','.ipa','.apk','.dmg'}
PATTERNS = [rb'-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----',
            rb'github_pat_[A-Za-z0-9_]{20,}',rb'gh[pousr]_[A-Za-z0-9_]{25,}',
            rb'AKIA[A-Z0-9]{16}',rb'sk-[A-Za-z0-9]{30,}',
            rb'(?:mysql|postgres(?:ql)?|mongodb(?:\+srv)?)://[^\s/:]+:[^\s/@]+@',
            rb'/Users/(?:qwq|123)/', rb'[A-Za-z]:[/\\]Users[/\\]123[/\\]']
failures = set()


def scan(data, name, depth=0):
    # Binary images and compressed data are scanned for recognizable credentials too.
    if any(re.search(pattern, data) for pattern in PATTERNS): failures.add(name + ': credential/local identity pattern')
    # Public clients use DNS names. Production IP endpoints can expose an
    # origin; test fixtures keep their isolated loopback/documentation cases.
    if not any(part.endswith('_test.go') or part.endswith('.test.mjs') for part in name.split('!')):
        for literal in re.findall(rb'https?://((?:[0-9]{1,3}\.){3}[0-9]{1,3})(?=[:/\s"\']|$)', data):
            try:
                if ipaddress.ip_address(literal.decode()).is_global:
                    failures.add(name + ': public IP endpoint; use an approved domain')
            except ValueError: pass
    if depth > 4: failures.add(name + ': archive nesting limit'); return
    if data[:4] != b'PK\x03\x04': return
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            if sum(info.file_size for info in archive.infolist()) > 256*1024*1024:
                failures.add(name + ': archive too large to inspect'); return
            for item in archive.infolist():
                if item.is_dir(): continue
                relative = Path(item.filename)
                if relative.is_absolute() or '..' in relative.parts:
                    failures.add(name + ': unsafe archive path'); continue
                if any(part in DENY_PARTS or part=='.git' for part in relative.parts): failures.add(name + ': local data in archive')
                if relative.name.startswith('.env') or relative.suffix.lower() in {'.key','.pem','.p12','.keystore','.jks','.db','.sqlite'}:
                    failures.add(name + ': sensitive file in archive')
                scan(archive.read(item), name + '!' + item.filename, depth+1)
    except zipfile.BadZipFile: failures.add(name + ': invalid ZIP')


def main():
    result = subprocess.run(['git','-C',str(ROOT),'ls-files','-z'],capture_output=True,check=True)
    files = [Path(name) for name in result.stdout.decode().split('\0') if name]
    if not files: raise SystemExit('No tracked client source files')
    for relative in files:
        path = ROOT / relative
        if relative.parts[0] not in TOP or any(part in DENY_PARTS for part in relative.parts): failures.add(str(relative)+': non-client/local directory')
        if relative.suffix.lower() in DENY_SUFFIXES or relative.name.startswith('.env') or relative.name in {'local.properties','Signing.local.xcconfig'}:
            failures.add(str(relative)+': local data or secret file')
        if path.is_symlink(): failures.add(str(relative)+': symlink'); continue
        if path.stat().st_size > 50*1024*1024: failures.add(str(relative)+': oversized source file'); continue
        scan(path.read_bytes(),str(relative))
    if failures:
        print('\n'.join(sorted(failures)))
        raise SystemExit('Client publication audit failed')
    print(f'Client publication audit passed: {len(files)} tracked files; server, local data, signing files and common credential patterns excluded.')


if __name__=='__main__': main()

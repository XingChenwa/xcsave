#!/usr/bin/env python3
"""Export client sources into a new directory, without local data or history."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil

ROOT = Path(__file__).resolve().parents[1]
TREES = ('desktop-wails', 'modulehub', 'native-modules', 'mobile-native', 'ui-shared', 'examples')
SKIP_DIRS = {'.git', '.gradle', '.build', '.build-maven-cache', '.task', 'node_modules',
             'target', 'bin', 'dist', '__pycache__', 'xcuserdata', 'DerivedData',
             'Frameworks', 'iosmodules', 'installer', 'selftest-beta22', 'gen', 'test-output'}
SKIP_SUFFIXES = {'.log', '.tmp', '.bak', '.pyc', '.pyo', '.exe', '.dll', '.syso', '.aar',
                 '.so', '.dylib', '.a', '.ipa', '.apk', '.dmg', '.p12', '.p8', '.pem',
                 '.key', '.keystore', '.jks', '.mobileprovision', '.provisionprofile'}
SCRIPTS = ('client-version.mjs', 'client-version.test.mjs', 'generate-game-modules.mjs',
           'build-windows-installer.ps1', 'build-macos.py', 'build-native-mobile.py',
           'build-mobile.py', 'package-ios-mac.py', 'export-client.py')
DOCS = ('GUIDED-SAVE.zh-CN.md', 'SAVE-SERVICE-API.zh-CN.md', 'GITHUB-CLIENT-RELEASES.zh-CN.md', 'DESKTOP-BETA-CHANNEL.zh-CN.md', 'CLIENT-THEMES.zh-CN.md',
        'DESKTOP-PS5-SLOTS-SIMPLE.zh-CN.md', 'DESKTOP-ACCOUNT-CENTER.zh-CN.md',
        'MOBILE-UI-AND-ACCOUNTS.zh-CN.md', 'ANDROID-HIGH-PORTS.zh-CN.md',
        'ANDROID-DISCOVERY-REPAIR.zh-CN.md')


def allowed(relative):
    if any(part in SKIP_DIRS or part.startswith('selftest-') for part in relative.parts): return False
    if relative.name in {'.DS_Store', 'Thumbs.db', 'local.properties', 'Signing.local.xcconfig'}: return False
    if relative.name.startswith('.env'): return False
    if relative.name.startswith('.build-maven'): return False
    if relative.name in {'time_probe_test.go'}: return False
    if relative.suffix.lower() in SKIP_SUFFIXES: return False
    if relative.suffix.lower() == '.jar' and relative.name != 'gradle-wrapper.jar': return False
    # Keep platform build recipes; omit nested compiler output directories.
    if relative.parts.count('build') > 1: return False
    if 'build' in relative.parts and relative.parts[0] != 'desktop-wails': return False
    if relative.parts[:3] in {('mobile-native', 'android', 'build'), ('mobile-native', 'ios', 'build')}: return False
    return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('destination', type=Path)
    args = parser.parse_args()
    destination = args.destination.resolve()
    if destination.exists(): raise SystemExit('Destination must be new; refusing to merge local data or history')
    if destination == ROOT or ROOT in destination.parents: raise SystemExit('Export outside the working project')
    selected = []
    for tree in TREES:
        for file in (ROOT / tree).rglob('*'):
            relative = file.relative_to(ROOT)
            if file.is_symlink(): continue
            if file.is_file() and allowed(relative): selected.append(relative)
    for name in ('LICENSE', 'NOTICE', 'AGENTS.md', '.gitignore', 'README.md', 'README.zh-CN.md'):
        selected.append(Path(name))
    for name in SCRIPTS: selected.append(Path('scripts') / name)
    for name in DOCS:
        if (ROOT / 'docs' / name).is_file(): selected.append(Path('docs') / name)
    for file in (ROOT / 'scripts/macos-dmg').rglob('*'):
        if file.is_file() and allowed(file.relative_to(ROOT)): selected.append(file.relative_to(ROOT))
    guides = ('README.zh-CN.md', 'MODULE-INTEGRATION-GUIDE.zh-CN.md', 'FOUR-PLATFORMS.zh-CN.md',
              'AI-MIGRATION.zh-CN.md', 'NATIVE-FORM.zh-CN.md', 'STANDARD-EDITOR.zh-CN.md',
              'STANDARD-EDITOR-V2.zh-CN.md', 'EMBEDDED-WEB.zh-CN.md', 'HOST-BRIDGE.zh-CN.md',
              'MODULE-PLATFORM-V2.zh-CN.md', 'PORTABLE-WEB.zh-CN.md', 'TEMPLATE.md',
              'module.schema.json', 'builtin-module.schema.json')
    for name in guides:
        file = ROOT / 'docs/game-modules' / name
        if file.is_file(): selected.append(file.relative_to(ROOT))
    for file in (ROOT / '.github').rglob('*'):
        if file.is_file(): selected.append(file.relative_to(ROOT))
    for file in (ROOT / 'scripts').glob('github-*'):
        if file.is_file(): selected.append(file.relative_to(ROOT))
    destination.mkdir(parents=True)
    receipt = []
    for relative in sorted(set(selected)):
        source, target = ROOT / relative, destination / relative
        if not source.is_file(): continue
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, target)
        receipt.append({'path': relative.as_posix(), 'sha256': hashlib.sha256(target.read_bytes()).hexdigest()})
    (destination / 'CLIENT-SOURCE-MANIFEST.json').write_text(json.dumps(receipt, indent=2) + '\n')
    print(json.dumps({'destination': str(destination), 'files': len(receipt),
                      'bytes': sum((destination / item['path']).stat().st_size for item in receipt)}))


if __name__ == '__main__': main()

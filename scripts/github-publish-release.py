#!/usr/bin/env python3
"""Publish only complete, immutable client installers, never a working directory."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time


def gh(*args, check=True):
    return subprocess.run(['gh', *args], check=check, capture_output=True, text=True)


def main():
    config = json.loads(Path('desktop-wails/beta/channel.json').read_text())
    tag = os.environ['RELEASE_TAG']
    if tag != 'v' + config['version']: raise SystemExit('Tag differs from prepared client version')
    repo = os.environ['GH_REPO']
    if repo != 'XingChenwa/xcsave': raise SystemExit('Unexpected distribution repository')
    if gh('release', 'view', tag, check=False).returncode == 0:
        raise SystemExit('Release already exists; refusing to replace a published version')
    files = []
    for suffix in ('windows-amd64-setup.exe', 'macos-universal.zip', 'macos-universal.dmg'):
        name = f"xcsave-{tag}-{suffix}"
        file = Path('dist') / name
        checksum = Path(str(file) + '.sha256')
        expected = checksum.read_text().strip().split()
        if len(expected) != 2 or expected[1] != name or hashlib.sha256(file.read_bytes()).hexdigest() != expected[0]:
            raise SystemExit('Installer checksum mismatch: ' + name)
        files += [str(file), str(checksum)]
    notes = ('Windows/macOS client builds from GitHub Actions. SHA-256 checksums are attached.\n\n'
             'Android development and iOS simulator builds are available as Actions artifacts. '
             'Android production signing and iOS device distribution require the owner signing identity.\n\n'
             'macOS builds use ad-hoc signing and are not notarized.\n')
    notes_file = Path(os.environ.get('RUNNER_TEMP', '/tmp')) / 'xcsave-release-notes.md'
    notes_file.write_text(notes)
    gh('release', 'create', tag, '--verify-tag', '--draft', '--title', 'xcsave ' + config['version'], '--notes-file', str(notes_file))
    gh('release', 'upload', tag, *files)
    # Every installer must have GitHub's server-side SHA-256 before visibility changes.
    release = json.loads(gh('api', f'repos/{repo}/releases/tags/{tag}').stdout)
    by_name = {asset['name']: asset for asset in release['assets']}
    for name in files:
        file = Path(name)
        asset = by_name.get(file.name, {})
        if asset.get('size') != file.stat().st_size or asset.get('digest') != 'sha256:' + hashlib.sha256(file.read_bytes()).hexdigest():
            raise SystemExit('GitHub asset verification failed; release stays draft: ' + file.name)
    gh('release', 'edit', tag, '--draft=false', '--latest')
    for attempt in range(6):
        latest = json.loads(gh('api', f'repos/{repo}/releases/latest').stdout)
        if latest['tag_name'] == tag: break
        time.sleep(3)
    else: raise SystemExit('Latest release endpoint has not switched to the published version')
    # Run the actual updater against anonymous public GitHub responses.
    subprocess.run(['go', 'test', './...', '-run', '^TestLiveGitHubAppUpdate$', '-count=1', '-v'],
                   cwd='modulehub', env={**os.environ, 'XCSAVE_VERIFY_GITHUB_RELEASE': config['version']}, check=True)
    print('Published and verified: https://github.com/' + repo + '/releases/tag/' + tag)


if __name__ == '__main__': main()

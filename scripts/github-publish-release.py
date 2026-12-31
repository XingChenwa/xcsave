#!/usr/bin/env python3
"""Publish verified client installers; resume matching drafts without replacing files."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time


def gh(*args, check=True):
    return subprocess.run(['gh', *args], check=check, capture_output=True, text=True)


def release_metadata(tag):
    info = json.loads(gh('release', 'view', tag, '--json', 'apiUrl,isDraft').stdout)
    return json.loads(gh('api', info['apiUrl']).stdout)


def verify_assets(tag, expected, complete, require_draft=False):
    for attempt in range(10):
        release = release_metadata(tag)
        if require_draft and not release["draft"]:
            raise SystemExit("Release changed from draft; refusing to modify it")
        assets = {asset['name']: asset for asset in release['assets']}
        if set(assets) - set(expected):
            raise SystemExit('Draft contains unexpected files; refusing to modify it')
        pending = False
        for name, asset in assets.items():
            digest, size = expected[name]
            if asset['size'] != size:
                raise SystemExit('GitHub asset size mismatch: ' + name)
            if not asset.get('digest'):
                pending = True
            elif asset['digest'] != 'sha256:' + digest:
                raise SystemExit('GitHub asset digest mismatch: ' + name)
        if not pending and (not complete or set(assets) == set(expected)):
            return assets
        time.sleep(2)
    raise SystemExit('GitHub asset verification is not complete; release stays draft')


def main():
    config = json.loads(Path('desktop-wails/beta/channel.json').read_text())
    tag = os.environ['RELEASE_TAG']
    if tag != 'v' + config['version']:
        raise SystemExit('Tag differs from prepared client version')
    repo = os.environ['GH_REPO']
    if repo != 'XingChenwa/xcsave':
        raise SystemExit('Unexpected distribution repository')
    files, expected = [], {}
    for suffix in ('windows-amd64-setup.exe', 'macos-universal.zip', 'macos-universal.dmg'):
        name = f'xcsave-{tag}-{suffix}'
        file = Path('dist') / name
        checksum = Path(str(file) + '.sha256')
        fields = checksum.read_text().strip().split()
        digest = hashlib.sha256(file.read_bytes()).hexdigest()
        if len(fields) != 2 or fields[1] != name or digest != fields[0]:
            raise SystemExit('Installer checksum mismatch: ' + name)
        for item in (file, checksum):
            files.append(item)
            expected[item.name] = (hashlib.sha256(item.read_bytes()).hexdigest(), item.stat().st_size)
    if gh('release', 'view', tag, check=False).returncode:
        notes = ('PS5 and compatible PC save workflows, with game-specific editing modules.\n\n'
                 'Windows/macOS packages were built and tested in GitHub Actions. SHA-256 checksums are attached.\n\n'
                 'Android development and iOS simulator builds are available as Actions artifacts. '
                 'Production mobile distribution requires the owner signing identity.\n\n'
                 'Windows packages are unsigned; macOS packages use ad-hoc signing and are not notarized.\n\n'
                 'Desktop clients on the previous update service can upgrade through the migration release on that service. '
                 'Subsequent desktop update checks use this repository.\n')
        notes_file = Path(os.environ.get('RUNNER_TEMP', '/tmp')) / 'xcsave-release-notes.md'
        notes_file.write_text(notes)
        gh('release', 'create', tag, '--verify-tag', '--draft', '--title', 'xcsave ' + config['version'], '--notes-file', str(notes_file))
    if release_metadata(tag)['draft']:
        existing = verify_assets(tag, expected, complete=False, require_draft=True)
        missing = [str(file) for file in files if file.name not in existing]
        if missing:
            gh('release', 'upload', tag, *missing)
        verify_assets(tag, expected, complete=True, require_draft=True)
        gh('release', 'edit', tag, '--draft=false', '--latest')
    else:
        verify_assets(tag, expected, complete=True)
        print('Published files already match; verifying without changing the release.')
    for attempt in range(6):
        latest = json.loads(gh('api', f'repos/{repo}/releases/latest').stdout)
        if latest['tag_name'] == tag:
            break
        time.sleep(3)
    else:
        raise SystemExit('Latest release endpoint has not switched to the published version')
    temporary_test = Path('modulehub/zz_github_release_verification_test.go')
    inject_ci_transport = os.environ.get('GITHUB_ACTIONS') == 'true' and bool(os.environ.get('GH_TOKEN'))
    if inject_ci_transport:
        if temporary_test.exists():
            raise SystemExit('Refusing to overwrite an existing verification helper')
        temporary_test.write_text(Path(__file__).with_name('github-update-ci-test.txt').read_text())
        print('CI metadata verification uses the runner credential; production requests remain anonymous.')
    try:
        subprocess.run(['go', 'test', './...', '-run', '^TestLiveGitHubAppUpdate$', '-count=1', '-v'],
                       cwd='modulehub', env={**os.environ, 'XCSAVE_VERIFY_GITHUB_RELEASE': config['version']}, check=True)
    finally:
        if inject_ci_transport:
            temporary_test.unlink()
    print('Published and verified: https://github.com/' + repo + '/releases/tag/' + tag)


if __name__ == '__main__':
    main()

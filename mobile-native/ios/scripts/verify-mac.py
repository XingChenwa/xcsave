#!/usr/bin/env python3
"""Build and inspect the SwiftUI app on a Mac; never signs or uploads it."""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import plistlib
import shutil
import subprocess
import sys

IOS = Path(__file__).resolve().parents[1]
ROOT = IOS.parents[1]


def inspect_bundle(application: Path, release: dict, lan: bool) -> dict:
    with (application / 'Info.plist').open('rb') as stream:
        app = plistlib.load(stream)
    extension = application / 'PlugIns/XCSaveLiveActivity.appex'
    with (extension / 'Info.plist').open('rb') as stream:
        widget = plistlib.load(stream)
    for info in (app, widget):
        if (info.get('CFBundleShortVersionString'), str(info.get('CFBundleVersion'))) != (release['version'], release['build']):
            raise ValueError('Built app/extension version does not match the release manifest')
    if app.get('CFBundleIdentifier') != 'fun.xcsave' or widget.get('CFBundleIdentifier') != 'fun.xcsave.liveactivity':
        raise ValueError('App and extension bundle identifiers do not match the project')
    if not app.get('NSSupportsLiveActivities'):
        raise ValueError('Live Activities support is missing from the compiled Info.plist')
    if widget.get('NSExtension', {}).get('NSExtensionPointIdentifier') != 'com.apple.widgetkit-extension':
        raise ValueError('The embedded extension is not a WidgetKit extension')
    enabled = app.get('XCSaveLANEnabled') in (True, 'YES')
    if enabled != lan:
        raise ValueError('Compiled network mode differs from the selected scheme')
    if not (extension / widget['CFBundleExecutable']).is_file():
        raise ValueError('Embedded Live Activity executable is missing')
    return {'bundleVersionMatches': True, 'networkMode': 'lan' if lan else 'standard',
            'liveActivityEmbedded': True, 'signed': False}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--build-engine', action='store_true', help='Build the pinned Go XCFramework before Xcode')
    parser.add_argument('--release', action='store_true', help='Also build both Release configurations')
    parser.add_argument('--test-destination', help='A real xcodebuild simulator destination, for example platform=iOS Simulator,id=...')
    parser.add_argument('--output', type=Path, default=ROOT / 'dist/native-ios-mac-validation.json')
    args = parser.parse_args()
    if sys.platform != 'darwin' or not shutil.which('xcodebuild'):
        parser.error('This validation requires macOS and Xcode. No build or test has been executed.')
    release = json.loads((ROOT / 'desktop-wails/beta/channel.json').read_text(encoding='utf-8'))
    evidence = args.output.resolve().parent / ('.ios-mac-validation-' + release['build'])
    evidence.mkdir(parents=True, exist_ok=True)
    report = {'version': release['version'], 'build': release['build'], 'passed': False,
              'macOSCompilationExecuted': False, 'xctestExecuted': False,
              'physicalDeviceValidated': False, 'appleEntitlementApprovalValidated': False,
              'timestamp': datetime.now(timezone.utc).isoformat(), 'builds': []}

    def run(arguments, label):
        log = evidence / (label + '.log')
        with log.open('wb') as stream:
            result = subprocess.run([str(value) for value in arguments], cwd=ROOT, stdout=stream, stderr=subprocess.STDOUT)
        if result.returncode:
            raise RuntimeError(f'{label} failed (exit {result.returncode}); see the local log at {log}')

    try:
        if args.build_engine:
            run([sys.executable, ROOT / 'scripts/build-native-mobile.py', 'engine-ios'], 'xcframework')
        if not (IOS / 'Frameworks/XCSaveEngine.xcframework/Info.plist').is_file():
            raise ValueError('Build the native XCFramework first, or use --build-engine')
        run([sys.executable, IOS / 'scripts/generate_project.py'], 'generate-project')
        run(['plutil', '-lint', IOS / 'xcsave-native.xcodeproj/project.pbxproj'], 'xcode-project-plist')
        for configuration in (['Debug', 'Release'] if args.release else ['Debug']):
            for lan in (False, True):
                scheme = 'xcsave-native-lan' if lan else 'xcsave-native'
                name = configuration + ('-LAN' if lan else '')
                derived = evidence / name
                common = ['xcodebuild', '-project', IOS / 'xcsave-native.xcodeproj', '-scheme', scheme,
                          '-configuration', name, '-sdk', 'iphonesimulator', '-derivedDataPath', derived,
                          'CODE_SIGNING_ALLOWED=NO']
                report['macOSCompilationExecuted'] = True
                run(common + ['-destination', 'generic/platform=iOS Simulator', 'build'], name)
                app = derived / ('Build/Products/' + name + '-iphonesimulator/xcsave.app')
                report['builds'].append({'scheme': scheme, 'configuration': name, **inspect_bundle(app, release, lan)})
                if args.test_destination and configuration == 'Debug':
                    report['xctestExecuted'] = True
                    run(common + ['-destination', args.test_destination, 'test'], name + '-xctest')
        report['passed'] = True
    except (OSError, ValueError, RuntimeError) as error:
        report['error'] = str(error)
    finally:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
        print(json.dumps(report, ensure_ascii=False, indent=2))
    raise SystemExit(0 if report['passed'] else 1)


if __name__ == '__main__':
    main()

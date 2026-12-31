#!/usr/bin/env python3
"""Prepare the native library and shared signing settings before opening Xcode."""
import argparse
import json
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import sys

IOS = Path(__file__).resolve().parents[1]
ROOT = IOS.parents[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--team-id', help='Your ten-character Apple Team ID; kept only in Signing.local.xcconfig')
    parser.add_argument('--open', action='store_true', help='Open the prepared project in Xcode')
    args = parser.parse_args()
    if sys.platform != 'darwin' or not shutil.which('xcrun'):
        parser.error('Run this preparation on the Mac that has Xcode installed.')
    if args.team_id and not re.fullmatch(r'[A-Z0-9]{10}', args.team_id):
        parser.error('Use the ten-character Team ID, not the team display name.')
    signing = IOS / 'Config/Signing.local.xcconfig'
    if args.team_id:
        if signing.exists():
            current = signing.read_text(encoding='utf-8')
            match = re.search(r'^DEVELOPMENT_TEAM\s*=\s*([A-Z0-9]{10})\s*$', current, re.M)
            if not match or match[1] != args.team_id:
                parser.error('Existing Signing.local.xcconfig differs; review it locally before changing the Team.')
        else:
            signing.parent.mkdir(parents=True, exist_ok=True)
            signing.write_text('DEVELOPMENT_TEAM = ' + args.team_id + '\n', encoding='utf-8')
            signing.chmod(0o600)
    framework = IOS / 'Frameworks/XCSaveEngine.xcframework'
    if not (framework / 'Info.plist').is_file():
        subprocess.run([sys.executable, ROOT / 'scripts/build-native-mobile.py', 'engine-ios'], cwd=ROOT, check=True)
    with (framework / 'Info.plist').open('rb') as stream:
        info = plistlib.load(stream)
    slices = info.get('AvailableLibraries', [])
    device = any(item.get('SupportedPlatform') == 'ios' and not item.get('SupportedPlatformVariant')
                 and 'arm64' in item.get('SupportedArchitectures', []) for item in slices)
    simulator = any(item.get('SupportedPlatform') == 'ios' and item.get('SupportedPlatformVariant') == 'simulator'
                    and {'arm64', 'x86_64'}.issubset(item.get('SupportedArchitectures', [])) for item in slices)
    if not device or not simulator:
        parser.error('The existing XCFramework lacks a required device or simulator slice. Rebuild engine-ios on this Mac.')
    for item in slices:
        if not (framework / item['LibraryIdentifier'] / item['LibraryPath']).exists():
            parser.error('An XCFramework library is missing. Rebuild engine-ios on this Mac.')
    subprocess.run([sys.executable, IOS / 'scripts/generate_project.py'], cwd=ROOT, check=True)
    print(json.dumps({'engineReady': True, 'deviceArm64': device, 'simulatorArm64AndX86_64': simulator,
                      'localTeamConfigurationPresent': signing.is_file(), 'xcodeCompilationExecuted': False}))
    if not signing.is_file():
        print('For device signing, select the same Team in both xcsave and XCSaveLiveActivity targets, '
              'or rerun with --team-id YOURTEAMID. Simulator builds can remain unsigned.')
    if args.open:
        subprocess.run(['open', IOS / 'xcsave-native.xcodeproj'], check=True)


if __name__ == '__main__':
    main()

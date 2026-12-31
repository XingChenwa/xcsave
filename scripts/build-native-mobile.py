#!/usr/bin/env python3
"""Build Kotlin/SwiftUI clients and their independent, in-process game engines."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shlex
import shutil
import struct
import subprocess
import sys
import zipfile

ROOT = Path(__file__).resolve().parents[1]
MOBILE = ROOT / 'mobile-native'
ENGINE = MOBILE / 'engine'
DIST = ROOT / 'dist'
TOOLS = DIST / '.native-mobile-tools'
MOBILE_TOOLS_VERSION = 'v0.0.0-20261210021432-8278c22f72ca'


def run(arguments, cwd=ROOT, env=None, capture=False):
    args = [str(value) for value in arguments]
    if capture:
        return subprocess.check_output(args, cwd=cwd, env=env, text=True, stderr=subprocess.STDOUT)
    subprocess.run(args, cwd=cwd, env=env, check=True)


def sha(file):
    digest = hashlib.sha256()
    with Path(file).open('rb') as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            digest.update(block)
    return digest.hexdigest()


def release():
    value=json.loads((ROOT / 'desktop-wails/beta/channel.json').read_text(encoding='utf-8'))
    if not re.fullmatch(r'\d+\.\d+\.\d+',value['version']) or not re.fullmatch(r'\d{4,5}',value['build']):
        raise ValueError('Invalid shared client version manifest')
    return value


def environment():
    env = os.environ.copy()
    env.setdefault('GOCACHE', str(DIST / '.go-cache-client'))
    env.setdefault('GOMODCACHE', str(DIST / '.go-mod-native-mobile'))
    env.setdefault('GOTMPDIR', str(DIST / '.task-temp'))
    env.setdefault('GRADLE_USER_HOME', str(DIST / '.gradle-mobile'))
    # Match the previous Android development identity so an in-place upgrade
    # preserves its sandbox. Never generate a distribution signing identity.
    env.setdefault('ANDROID_USER_HOME', str(DIST / '.android-mobile'))
    TOOLS.mkdir(parents=True, exist_ok=True)
    Path(env['GOTMPDIR']).mkdir(parents=True, exist_ok=True)
    env['GOBIN'] = str(TOOLS)
    additions = [str(TOOLS)]
    if env.get('JAVA_HOME'):
        additions.append(str(Path(env['JAVA_HOME']) / 'bin'))
    env['PATH'] = os.pathsep.join(additions + [env.get('PATH', '')])
    return env


def tools(env):
    suffix = '.exe' if os.name == 'nt' else ''
    gomobile, gobind = (TOOLS / (name + suffix) for name in ('gomobile', 'gobind'))
    if not gomobile.is_file() or not gobind.is_file():
        run(['go', 'install', 'golang.org/x/mobile/cmd/gomobile@' + MOBILE_TOOLS_VERSION,
             'golang.org/x/mobile/cmd/gobind@' + MOBILE_TOOLS_VERSION], cwd=ENGINE, env=env)
    for tool in (gomobile, gobind):
        identity = run(['go', 'version', '-m', tool], env=env, capture=True)
        if MOBILE_TOOLS_VERSION not in identity:
            raise ValueError('Mobile binding tool does not match its pinned version: ' + tool.name)
    return gomobile


def verify_engine_dependencies(env):
    dependencies = run(['go', 'list', '-deps', './enginebridge'], cwd=ENGINE, env=env, capture=True).splitlines()
    forbidden = ('github.com/wailsapp/', 'github.com/tetratelabs/wazero', 'syscall/js', 'golang.org/x/mobile/app')
    if any(any(name.startswith(prefix) for prefix in forbidden) for name in dependencies):
        raise ValueError('Game engine library cannot depend on a mobile app or web host')
    return {'packages': len(dependencies), 'wails': False, 'webHost': False, 'interpreter': False}


def engine(platform, arch, env):
    gomobile = tools(env)
    graph = verify_engine_dependencies(env)
    run([gomobile, 'init'], cwd=ENGINE, env=env)
    if platform == 'android':
        destination = MOBILE / 'android/app/libs/xcsave-engine.aar'
        destination.parent.mkdir(parents=True, exist_ok=True)
        run([gomobile, 'bind', '-target=android/' + arch, '-androidapi=26',
             '-javapkg=fun.xcsave.engine', '-ldflags=-s -w', '-o', destination, './enginebridge'], cwd=ENGINE, env=env)
        with zipfile.ZipFile(destination) as archive:
            expected = 'jni/' + ('arm64-v8a' if arch == 'arm64' else 'x86_64') + '/libgojni.so'
            elf = archive.read(expected)
            if elf[:4] != b'\x7fELF' or struct.unpack_from('<H', elf, 18)[0] != (183 if arch == 'arm64' else 62):
                raise ValueError('Engine library does not match the requested Android architecture')
            if any('libwails' in name for name in archive.namelist()):
                raise ValueError('A Wails app cannot be included in the engine archive')
        result = {'platform': platform, 'arch': arch, 'file': str(destination), 'sha256': sha(destination),
                  'bytes': destination.stat().st_size, 'dependencies': graph}
    else:
        if sys.platform != 'darwin' or not shutil.which('xcrun'):
            raise ValueError('An Apple engine XCFramework requires macOS and Xcode')
        destination = MOBILE / 'ios/Frameworks/XCSaveEngine.xcframework'
        destination.parent.mkdir(parents=True, exist_ok=True)
        run([gomobile, 'bind', '-target=ios,iossimulator', '-iosversion=16.0', '-prefix=XCSave',
             '-bundleid=fun.xcsave.engine', '-ldflags=-s -w', '-o', destination, './enginebridge'], cwd=ENGINE, env=env)
        result = {'platform': platform, 'arch': 'device-and-simulator', 'file': str(destination), 'dependencies': graph}
    receipt = DIST / ('native-engine-' + platform + '-' + arch + '.json')
    receipt.write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    return result


def versioned_copy(source, name, metadata):
    destination = DIST / name
    if destination.exists():
        raise ValueError('Never overwrite a delivered application package: ' + name)
    with Path(source).open('rb') as stream, destination.open('xb') as output:
        shutil.copyfileobj(stream, output)
    digest = sha(destination)
    Path(str(destination) + '.sha256').write_text(digest + '  ' + name + '\n', encoding='ascii')
    result = {**metadata, 'file': str(destination), 'sha256': digest, 'bytes': destination.stat().st_size}
    Path(str(destination) + '.receipt.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(json.dumps(result, ensure_ascii=False))
    return result


def android(args, env):
    sdk = Path(args.sdk_root or env.get('ANDROID_HOME') or DIST / '.mobile-toolchain/android-sdk').resolve()
    if not (sdk / 'platforms/android-36/android.jar').is_file():
        raise ValueError('Android API 36 SDK is required')
    candidates = [path for path in (sdk / 'ndk').glob('*') if (path / 'source.properties').is_file() and 'incomplete' not in path.name]
    ndk = Path(args.ndk_root).resolve() if args.ndk_root else max(candidates, key=lambda path: path.name)
    env.update(ANDROID_HOME=str(sdk), ANDROID_SDK_ROOT=str(sdk), ANDROID_NDK_HOME=str(ndk))
    if args.check_only:
        print('Native Android toolchain available'); return
    if not args.debug and not all(env.get(key) for key in ('ANDROID_KEYSTORE_FILE', 'ANDROID_KEYSTORE_PASSWORD', 'ANDROID_KEY_ALIAS', 'ANDROID_KEY_PASSWORD')):
        raise ValueError('A release needs the owner\'s signing key. Use --debug for a development APK.')
    engine_receipt = engine('android', args.arch, env)
    project = MOBILE / 'android'
    variant = 'Debug' if args.debug else 'Release'
    executable = project / ('gradlew.bat' if os.name == 'nt' else 'gradlew')
    arguments = [executable, '--no-daemon', ':app:assemble' + variant, '--max-workers=2']
    if args.offline: arguments.append('--offline')
    if args.gradle_init_script: arguments += ['--init-script', Path(args.gradle_init_script).resolve()]
    run(arguments, cwd=project, env=env)
    source = project / 'app/build/outputs/apk' / variant.lower() / ('app-' + variant.lower() + '.apk')
    signer = sdk / 'build-tools/36.0.0' / ('apksigner.bat' if os.name == 'nt' else 'apksigner')
    signatures = run([signer, 'verify', '--verbose', '--print-certs', source], env=env, capture=True)
    with zipfile.ZipFile(source) as archive:
        if 'lib/arm64-v8a/libwails.so' in archive.namelist() or not any(name.endswith('/libgojni.so') for name in archive.namelist()):
            raise ValueError('Expected a native Kotlin application with an independent game engine')
        if any(name.lower().endswith(('.html', '.wasm')) for name in archive.namelist()):
            raise ValueError('Native mobile client cannot contain an HTML/WASM UI host')
    if args.compile_only:
        print('Native Android compile and signature checks passed: ' + str(source)); return
    current = release()
    suffix = 'android-' + args.arch + ('-debug.apk' if args.debug else '.apk')
    result = versioned_copy(source, 'xcsave-v' + current['version'] + '-' + suffix,
                           {'version': current['version'], 'build': current['build'], 'client': 'Kotlin / Android Views',
                            'ui': 'native', 'wails': False, 'webViewHost': False, 'engine': engine_receipt,
                            'signing': 'development' if args.debug else 'owner-release',
                            'deviceValidation': False, 'signatureVerification': signatures.strip().splitlines()})
    return result


def ios(args, env):
    if args.source:
        return package_ios(args.source_output)
    if sys.platform != 'darwin' or not shutil.which('xcodebuild'):
        raise ValueError('iOS compilation requires macOS/Xcode. Use ios --source on this host.')
    if args.check_only:
        print(run(['xcodebuild', '-version'], env=env, capture=True)); return
    engine_receipt = engine('ios', 'arm64', env)
    current = release()
    project = MOBILE / 'ios'
    run([sys.executable, project / 'scripts/generate_project.py'], env=env)
    xcode = project / 'xcsave-native.xcodeproj'
    if not xcode.is_dir(): raise ValueError('Native SwiftUI Xcode project is missing')
    derived = DIST / ('.native-ios-' + current['build'] + '-' + args.target + '-' + args.network_mode)
    sdk = 'iphonesimulator' if args.target == 'simulator' else 'iphoneos'
    lan = args.network_mode == 'lan'
    scheme = 'xcsave-native-lan' if lan else 'xcsave-native'
    configuration = ('Debug' if args.target == 'simulator' else 'Release') + ('-LAN' if lan else '')
    arguments = ['xcodebuild', '-project', xcode, '-scheme', scheme, '-configuration', configuration,
                 '-sdk', sdk, '-destination', 'generic/platform=iOS Simulator' if args.target == 'simulator' else 'generic/platform=iOS',
                 '-derivedDataPath', derived, 'MARKETING_VERSION=' + current['version'], 'CURRENT_PROJECT_VERSION=' + current['build'],
                 'CODE_SIGNING_ALLOWED=NO', 'build']
    run(arguments, cwd=project, env=env)
    applications = list((derived / 'Build/Products').glob('*-' + sdk + '/*.app'))
    if len(applications) != 1: raise ValueError('Expected exactly one native iOS application')
    application = applications[0]
    with (application / 'Info.plist').open('rb') as stream: info = plistlib.load(stream)
    if info['CFBundleShortVersionString'] != current['version'] or str(info['CFBundleVersion']) != current['build']:
        raise ValueError('iOS bundle version does not match the release manifest')
    if args.compile_only:
        print(json.dumps({'application': str(application), 'scheme': scheme, 'signing': 'unsigned', 'packaged': False}))
        return
    mode = '-lan' if lan else ''
    suffix = 'ios' + mode + ('-simulator-arm64.zip' if args.target == 'simulator' else '-arm64-unsigned.ipa')
    archive = derived / ('native-' + suffix)
    with zipfile.ZipFile(archive, 'w', zipfile.ZIP_DEFLATED) as bundle:
        for file in application.rglob('*'):
            if file.is_file():
                prefix = '' if args.target == 'simulator' else 'Payload/'
                bundle.write(file, prefix + application.name + '/' + file.relative_to(application).as_posix())
    return versioned_copy(archive, 'xcsave-v' + current['version'] + '-' + suffix,
                          {'version': current['version'], 'build': current['build'], 'client': 'Swift / SwiftUI', 'ui': 'native',
                           'engine': engine_receipt, 'networkMode': args.network_mode,
                           'signing': 'unsigned-owner-signature-required', 'deviceValidation': False})


def package_ios(output=None):
    current = release()
    target = Path(output).resolve() if output else DIST / ('xcsave-v' + current['version'] + '-ios-mac-build.zip')
    target.parent.mkdir(parents=True,exist_ok=True)
    if target.exists(): raise ValueError('Never overwrite a delivered iOS source package')
    files = {}
    def add_go_package(directory):
        # Retain this package's production files and explicit embeds. Do not
        # recursively include unrelated old application/runtime packages.
        extensions={'.go','.s','.S','.h','.c','.cc','.cpp','.m','.mm'}
        sources=[]
        for file in directory.iterdir():
            if file.is_file() and file.suffix in extensions and not file.name.endswith('_test.go'):
                files[file.relative_to(ROOT).as_posix()]=file.read_bytes()
                if file.suffix=='.go':sources.append(file)
        for source in sources:
            for patterns in re.findall(r'^//go:embed\s+(.+)$',source.read_text(encoding='utf-8'),re.M):
                for pattern in shlex.split(patterns):
                    pattern=pattern.removeprefix('all:')
                    if '..' in Path(pattern).parts or Path(pattern).is_absolute():raise ValueError('Unsafe embedded source path')
                    for asset in directory.glob(pattern):
                        for file in asset.rglob('*') if asset.is_dir() else [asset]:
                            if file.is_file():files[file.relative_to(ROOT).as_posix()]=file.read_bytes()
    for directory in (MOBILE / 'ios', MOBILE / 'engine', MOBILE / 'consolecore', ROOT / 'native-modules'):
        for file in directory.rglob('*'):
            relative = file.relative_to(ROOT)
            if any(part in {'.git', '.build', 'build', 'DerivedData', '__pycache__', 'Frameworks', 'xcuserdata'} for part in relative.parts): continue
            if file.name == 'Signing.local.xcconfig' or file.suffix.lower() in {'.p12', '.p8', '.pem', '.key', '.mobileprovision', '.provisionprofile'}: continue
            if file.is_file() and file.suffix not in ('.log', '.aar', '.jar', '.so', '.a', '.pyc', '.pyo'):
                files[relative.as_posix()] = file.read_bytes()
    # Only the pure protocol/format packages referenced by the independent
    # console library accompany the source bundle, not the old desktop host.
    env=environment()
    local_dirs=run(['go','list','-deps','-f','{{.Dir}}','./enginebridge'],cwd=ENGINE,env=env,capture=True).splitlines()
    for name in local_dirs:
        directory=Path(name)
        try: relative=directory.relative_to(ROOT/'desktop-wails')
        except ValueError: continue
        if relative==Path('.'):
            raise ValueError('Native engine must not import the Wails desktop application')
        add_go_package(directory)
    for name in ('desktop-wails/go.mod','desktop-wails/go.sum','modulehub/go.mod','modulehub/go.sum'):
        if (ROOT/name).is_file():files[name]=(ROOT/name).read_bytes()
    for name in local_dirs:
        directory=Path(name)
        try: directory.relative_to(ROOT/'modulehub')
        except ValueError: continue
        add_go_package(directory)
    for directory in (MOBILE / 'contracts', MOBILE / 'tests'):
        for file in directory.rglob('*'):
            if file.is_file() and '__pycache__' not in file.parts and file.suffix not in ('.log', '.pyc'):
                files[file.relative_to(ROOT).as_posix()] = file.read_bytes()
    for name in ('LICENSE', 'NOTICE', 'desktop-wails/beta/channel.json', 'scripts/build-native-mobile.py', 'scripts/check-native-ios.py',
                 'docs/IOS-SIGNING-AND-LAN.zh-CN.md'):
        files[name] = (ROOT / name).read_bytes()
    files['README.zh-CN.md'] = (MOBILE / 'ios/MAC-BUILD.zh-CN.md').read_bytes()
    files['01-build-simulator.command'] = b'#!/bin/zsh\nset -eu\ncd "$(dirname "$0")"\npython3 scripts/build-native-mobile.py ios --target simulator\n'
    files['02-build-device-unsigned.command'] = b'#!/bin/zsh\nset -eu\ncd "$(dirname "$0")"\npython3 scripts/build-native-mobile.py ios --target device\n'
    files['03-open-xcode.command'] = b'#!/bin/zsh\nset -eu\ncd "$(dirname "$0")"\npython3 mobile-native/ios/scripts/prepare-xcode.py --open\n'
    files['04-build-device-lan-unsigned.command'] = b'#!/bin/zsh\nset -eu\ncd "$(dirname "$0")"\npython3 scripts/build-native-mobile.py ios --target device --network-mode lan\n'
    files['05-open-ps5-xcode.command'] = b'#!/bin/zsh\nset -eu\ncd "$(dirname "$0")"\npython3 mobile-native/ios/scripts/prepare-xcode.py --open\nprintf "%s\\n" "For nearby PS5 discovery select scheme xcsave-native-lan. Device signing requires the approved multicast profile."\n'
    records = [{'path': name, 'bytes': len(raw), 'sha256': hashlib.sha256(raw).hexdigest()} for name, raw in sorted(files.items())]
    validation = json.loads(files['mobile-native/ios/VALIDATION.json'])
    validation_current = (validation.get('version'), str(validation.get('build'))) == (current['version'], str(current['build']))
    manifest = {'version': current['version'], 'build': current['build'], 'kind': 'native-swiftui-mac-build-source',
                'containsCompiledIPA': False,
                'macOSCompilationExecuted': validation_current and validation.get('macOSCompilationExecuted') is True,
                'validationReport': 'mobile-native/ios/VALIDATION.json', 'containsWailsHost': False,
                'networkModes': ['standard', 'lan'], 'liveActivityExtension': 'fun.xcsave.liveactivity',
                'gameEngines': ['gta6-standard-editor', 'nioh3-save-editor'], 'files': records}
    files['NATIVE_IOS_SOURCE_MANIFEST.json'] = (json.dumps(manifest, ensure_ascii=False, indent=2) + '\n').encode()
    prefix = 'xcsave-ios-native-' + current['version'] + '/'
    with zipfile.ZipFile(target, 'x', zipfile.ZIP_DEFLATED, compresslevel=6) as archive:
        for name, raw in sorted(files.items()):
            entry = zipfile.ZipInfo(prefix + name, date_time=(2026, 1, 1, 0, 0, 0))
            entry.create_system = 3; entry.external_attr = (0o100755 if name.endswith('.command') else 0o100644) << 16
            entry.compress_type = zipfile.ZIP_DEFLATED
            archive.writestr(entry, raw)
    digest = sha(target)
    Path(str(target) + '.sha256').write_text(digest + '  ' + target.name + '\n', encoding='ascii')
    result = {**{key: value for key, value in manifest.items() if key != 'files'}, 'file': str(target), 'sha256': digest,
              'bytes': target.stat().st_size, 'sourceFiles': len(records)}
    Path(str(target) + '.receipt.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(json.dumps(result, ensure_ascii=False))
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('platform', choices=('android', 'ios', 'engine-android', 'engine-ios'))
    parser.add_argument('--arch', choices=('arm64', 'amd64'), default='arm64')
    parser.add_argument('--debug', action='store_true')
    parser.add_argument('--sdk-root'); parser.add_argument('--ndk-root')
    parser.add_argument('--offline', action='store_true'); parser.add_argument('--gradle-init-script')
    parser.add_argument('--compile-only', action='store_true'); parser.add_argument('--check-only', action='store_true')
    parser.add_argument('--source', action='store_true', help='Create the native SwiftUI Mac build source bundle')
    parser.add_argument('--source-output',type=Path,help='Optional explicit path for an unpublished source handoff')
    parser.add_argument('--target', choices=('simulator', 'device'), default='simulator')
    parser.add_argument('--network-mode', choices=('standard', 'lan'), default='standard', help='iOS signing mode; LAN requires Apple multicast entitlement approval')
    args = parser.parse_args()
    env = environment()
    # The complete repository keeps the canonical Windows/version checks.
    # A self-contained native iOS handoff uses the same manifest without
    # requiring Node, the desktop UI, or platform build files for Windows.
    release()
    if (ROOT/'scripts/client-version.mjs').is_file() and (ROOT/'desktop-wails/version.go').is_file():
        run(['node', ROOT / 'scripts/client-version.mjs', '--check'], env=env)
    if args.platform == 'android': android(args, env)
    elif args.platform == 'ios': ios(args, env)
    elif args.platform == 'engine-android':
        sdk = Path(args.sdk_root or env.get('ANDROID_HOME') or DIST / '.mobile-toolchain/android-sdk')
        env['ANDROID_HOME'] = str(sdk);env['ANDROID_NDK_HOME'] = args.ndk_root or str(sdk / 'ndk/30.0.16248370')
        engine('android', args.arch, env)
    else: engine('ios', 'arm64', env)


if __name__ == '__main__':
    main()

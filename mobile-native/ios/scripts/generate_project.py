#!/usr/bin/env python3
"""Generate a dependency-free Xcode project for the SwiftUI application."""
from __future__ import annotations
import argparse
import hashlib
import json
from pathlib import Path
import plistlib
import shutil
import xml.etree.ElementTree as ET

IOS = Path(__file__).resolve().parents[1]
ROOT = IOS.parents[1]


def ident(value):
    return hashlib.sha1(value.encode()).hexdigest()[:24].upper()


def quoted(value):
    return json.dumps(str(value), ensure_ascii=False)


def generate(check=False):
    release = json.loads((ROOT / 'desktop-wails/beta/channel.json').read_text(encoding='utf-8'))
    version = ('MARKETING_VERSION = ' + release['version'] + '\nCURRENT_PROJECT_VERSION = ' + release['build'] + '\n'
               '#include? "Signing.local.xcconfig"\n')
    (IOS / 'Config').mkdir(parents=True, exist_ok=True)
    config = IOS / 'Config/Version.xcconfig'
    if check:
        assert config.read_text(encoding='utf-8') == version, 'Native iOS version drift'
    else:
        config.write_text(version, encoding='utf-8')

    assets = IOS / 'XCSave/Resources/Assets.xcassets'
    if not check:
        assets.mkdir(parents=True, exist_ok=True)
        (assets / 'Contents.json').write_text('{"info":{"author":"xcode","version":1}}\n')
        icons = ROOT / 'desktop-wails/build/ios/xcode/main/Assets.xcassets/AppIcon.appiconset'
        if icons.is_dir():
            shutil.copytree(icons, assets / 'AppIcon.appiconset', dirs_exist_ok=True)
        else:
            icons = assets / 'AppIcon.appiconset'
            assert icons.is_dir() and (icons / 'Contents.json').is_file(), 'Native AppIcon assets missing'
            for image in json.loads((icons / 'Contents.json').read_text(encoding='utf-8'))['images']:
                if image.get('filename'):
                    assert (icons / image['filename']).is_file(), 'Native AppIcon variant missing'
        brand = assets / 'BrandIcon.imageset'
        brand.mkdir(exist_ok=True)
        shutil.copy2(icons / 'icon-1024.png', brand / 'brand.png')
        (brand / 'Contents.json').write_text('{"images":[{"idiom":"universal","filename":"brand.png"}],"info":{"author":"xcode","version":1}}\n')
        for name in ('LICENSE', 'NOTICE'):
            destination = IOS / 'XCSave/Resources' / (name + '.txt')
            if (ROOT / name).is_file():
                shutil.copy2(ROOT / name, destination)
            else:
                assert destination.is_file(), 'Native licence resource missing: ' + name
        for module, label in [('gta6', 'GTA6'), ('nioh3', 'NIOH3')]:
            for name in ('LICENSE', 'NOTICE'):
                source = ROOT / 'native-modules' / module / name
                destination = IOS / 'XCSave/Resources' / (label + '-' + name + '.txt')
                if source.is_file():
                    shutil.copy2(source, destination)
                else:
                    assert destination.is_file(), 'Engine licence resource missing: ' + str(destination)
        fixtures = IOS / 'Tests/Fixtures'
        fixtures.mkdir(parents=True, exist_ok=True)
        for source in (ROOT / 'mobile-native/engine/testdata').glob('*-synthetic-workspace.zip'):
            shutil.copy2(source, fixtures / source.name)

    project = IOS / 'xcsave-native.xcodeproj'
    source_files = sorted((IOS / 'XCSave').rglob('*.swift'))
    shared_files = sorted((IOS / 'Shared').glob('*.swift'))
    activity_files = sorted((IOS / 'LiveActivityExtension').glob('*.swift'))
    objc_files = sorted((IOS / 'XCSave').rglob('*.m'))
    test_files = sorted((IOS / 'Tests').glob('*.swift'))
    resources = [IOS / 'XCSave/Resources/Assets.xcassets', IOS / 'XCSave/Resources/PrivacyInfo.xcprivacy',
                 IOS / 'XCSave/Resources/LICENSE.txt', IOS / 'XCSave/Resources/NOTICE.txt']
    resources += sorted((IOS / 'XCSave/Resources').glob('GTA6-*.txt')) + sorted((IOS / 'XCSave/Resources').glob('NIOH3-*.txt'))
    test_resources = sorted((IOS / 'Tests/Fixtures').glob('*.zip'))
    assert source_files and test_files
    for path in resources + test_resources:
        assert path.exists(), 'Missing resource: ' + str(path)
    for name in ('Info.plist', 'XCSave.entitlements', 'XCSaveStandard.entitlements'):
        with (IOS / 'XCSave' / name).open('rb') as stream:
            plistlib.load(stream)
    with (IOS / 'XCSave/Resources/PrivacyInfo.xcprivacy').open('rb') as stream:
        plistlib.load(stream)
    with (IOS / 'LiveActivityExtension/Info.plist').open('rb') as stream:
        activity_info = plistlib.load(stream)
    assert activity_info['NSExtension']['NSExtensionPointIdentifier'] == 'com.apple.widgetkit-extension'
    assert shared_files and activity_files, 'Live Activity sources missing'

    objects = {}
    def add(key, text):
        value = ident(key)
        assert value not in objects
        objects[value] = text
        return value
    def refs(values): return '(' + ','.join(values) + (',' if values else '') + ')'
    def fields(**values): return ' '.join(name + ' = ' + value + ';' for name, value in values.items())
    file_cache = {}
    def file(path, kind):
        relative = path.relative_to(IOS).as_posix()
        if relative not in file_cache:
            file_cache[relative] = add('file:' + relative, fields(isa='PBXFileReference', lastKnownFileType=kind, path=quoted(relative), sourceTree=quoted('<group>')))
        return file_cache[relative]
    def builds(paths, kind, target='app'):
        references, inputs = [], []
        for path in paths:
            reference = file(path, kind)
            references.append(reference)
            inputs.append(add('build:' + target + ':' + path.relative_to(IOS).as_posix(), fields(isa='PBXBuildFile', fileRef=reference)))
        return references, inputs
    source_refs, source_builds = builds(source_files, 'sourcecode.swift')
    objc_refs, objc_builds = builds(objc_files, 'sourcecode.c.objc')
    source_refs += objc_refs
    source_builds += objc_builds
    shared_refs, shared_app_builds = builds(shared_files, 'sourcecode.swift')
    _, shared_activity_builds = builds(shared_files, 'sourcecode.swift', 'activity')
    activity_refs, activity_builds = builds(activity_files, 'sourcecode.swift', 'activity')
    source_builds += shared_app_builds
    activity_builds += shared_activity_builds
    test_refs, test_builds = builds(test_files, 'sourcecode.swift')
    resource_refs, resource_builds = [], []
    for resource in resources:
        kind = 'folder.assetcatalog' if resource.suffix == '.xcassets' else 'text.xml' if resource.suffix == '.xcprivacy' else 'text'
        resource_refs.append(file(resource, kind))
        resource_builds.append(add('resource:' + resource.name, fields(isa='PBXBuildFile', fileRef=resource_refs[-1])))
    fixture_refs, fixture_builds = builds(test_resources, 'archive.zip')
    framework = add('framework', fields(isa='PBXFileReference', lastKnownFileType='wrapper.xcframework', path=quoted('Frameworks/XCSaveEngine.xcframework'), sourceTree=quoted('<group>')))
    framework_build = add('framework-build', fields(isa='PBXBuildFile', fileRef=framework))
    version_ref = file(config, 'text.xcconfig')
    info_ref = file(IOS / 'XCSave/Info.plist', 'text.plist.xml')
    entitlement_ref = file(IOS / 'XCSave/XCSave.entitlements', 'text.plist.entitlements')
    standard_entitlement_ref = file(IOS / 'XCSave/XCSaveStandard.entitlements', 'text.plist.entitlements')
    activity_info_ref = file(IOS / 'LiveActivityExtension/Info.plist', 'text.plist.xml')
    product = add('product', fields(isa='PBXFileReference', explicitFileType='wrapper.application', includeInIndex='0', path=quoted('xcsave.app'), sourceTree='BUILT_PRODUCTS_DIR'))
    activity_product = add('activity-product', fields(isa='PBXFileReference', explicitFileType='wrapper.app-extension', includeInIndex='0', path=quoted('XCSaveLiveActivity.appex'), sourceTree='BUILT_PRODUCTS_DIR'))
    test_product = add('test-product', fields(isa='PBXFileReference', explicitFileType='wrapper.cfbundle', includeInIndex='0', path=quoted('XCSaveTests.xctest'), sourceTree='BUILT_PRODUCTS_DIR'))
    sources_group = add('sources-group', fields(isa='PBXGroup', children=refs(source_refs), name=quoted('SwiftUI App'), sourceTree=quoted('<group>')))
    resources_group = add('resources-group', fields(isa='PBXGroup', children=refs(resource_refs + [info_ref, standard_entitlement_ref, entitlement_ref, version_ref]), name='Resources', sourceTree=quoted('<group>')))
    shared_group = add('shared-group', fields(isa='PBXGroup', children=refs(shared_refs), name=quoted('Shared Activity Model'), sourceTree=quoted('<group>')))
    activity_group = add('activity-group', fields(isa='PBXGroup', children=refs(activity_refs + [activity_info_ref]), name=quoted('Live Activity Extension'), sourceTree=quoted('<group>')))
    tests_group = add('tests-group', fields(isa='PBXGroup', children=refs(test_refs + fixture_refs), name='Tests', sourceTree=quoted('<group>')))
    products = add('products', fields(isa='PBXGroup', children=refs([product, activity_product, test_product]), name='Products', sourceTree=quoted('<group>')))
    activity_kit = add('activity-framework', fields(isa='PBXFileReference', lastKnownFileType='wrapper.framework', path=quoted('System/Library/Frameworks/ActivityKit.framework'), sourceTree='SDKROOT'))
    widget_kit = add('widget-framework', fields(isa='PBXFileReference', lastKnownFileType='wrapper.framework', path=quoted('System/Library/Frameworks/WidgetKit.framework'), sourceTree='SDKROOT'))
    app_activity_link = add('app-activity-link', fields(isa='PBXBuildFile', fileRef=activity_kit, settings='{ ATTRIBUTES = (Weak,); }'))
    activity_link = add('activity-link', fields(isa='PBXBuildFile', fileRef=activity_kit))
    widget_link = add('widget-link', fields(isa='PBXBuildFile', fileRef=widget_kit))
    main_group = add('main-group', fields(isa='PBXGroup', children=refs([sources_group, resources_group, shared_group, activity_group, tests_group, framework, activity_kit, widget_kit, products]), sourceTree=quoted('<group>')))
    def phase(name, isa, files):
        return add(name, fields(isa=isa, buildActionMask='2147483647', files=refs(files) if files else '()', runOnlyForDeploymentPostprocessing='0'))
    source_phase = phase('sources', 'PBXSourcesBuildPhase', source_builds)
    resource_phase = phase('resources', 'PBXResourcesBuildPhase', resource_builds)
    framework_phase = phase('frameworks', 'PBXFrameworksBuildPhase', [framework_build, app_activity_link])
    activity_source_phase = phase('activity-sources', 'PBXSourcesBuildPhase', activity_builds)
    activity_resource_phase = phase('activity-resources', 'PBXResourcesBuildPhase', [])
    activity_framework_phase = phase('activity-frameworks', 'PBXFrameworksBuildPhase', [activity_link, widget_link])
    activity_embed = add('activity-embed', fields(isa='PBXBuildFile', fileRef=activity_product, settings='{ ATTRIBUTES = (RemoveHeadersOnCopy,); }'))
    embed_phase = add('embed-extensions', fields(isa='PBXCopyFilesBuildPhase', buildActionMask='2147483647', dstPath=quoted(''), dstSubfolderSpec='13', files=refs([activity_embed]), name=quoted('Embed App Extensions'), runOnlyForDeploymentPostprocessing='0'))
    test_source_phase = phase('test-sources', 'PBXSourcesBuildPhase', test_builds)
    test_resource_phase = phase('test-resources', 'PBXResourcesBuildPhase', fixture_builds)
    test_framework_phase = phase('test-frameworks', 'PBXFrameworksBuildPhase', [])

    def config_list(prefix, settings, use_version=True):
        configs = []
        for name in ('Debug', 'Release', 'Debug-LAN', 'Release-LAN'):
            debug = name.startswith('Debug')
            lan = name.endswith('-LAN')
            values = dict(settings)
            values.update({'SWIFT_OPTIMIZATION_LEVEL': quoted('-Onone' if debug else '-O'),
                           'SWIFT_ACTIVE_COMPILATION_CONDITIONS': quoted(('DEBUG ' if debug else '') + ('XCSAVE_LAN ' if lan else '') + '$(inherited)'),
                           'DEBUG_INFORMATION_FORMAT': quoted('dwarf' if debug else 'dwarf-with-dsym')})
            if prefix == 'app-config':
                values['CODE_SIGN_ENTITLEMENTS'] = quoted('XCSave/XCSave.entitlements' if lan else 'XCSave/XCSaveStandard.entitlements')
                values['XCSAVE_LAN_ENABLED'] = 'YES' if lan else 'NO'
            body = fields(isa='XCBuildConfiguration', name=name, buildSettings='{ ' + fields(**values) + ' }')
            if use_version: body += ' baseConfigurationReference = ' + version_ref + ';'
            configs.append(add(prefix + ':' + name, body))
        return add(prefix + ':list', fields(isa='XCConfigurationList', buildConfigurations=refs(configs), defaultConfigurationIsVisible='0', defaultConfigurationName='Release'))
    common = {'CLANG_ENABLE_MODULES': 'YES', 'CLANG_ENABLE_OBJC_ARC': 'YES', 'SWIFT_VERSION': quoted('5.0'),
              'IPHONEOS_DEPLOYMENT_TARGET': quoted('16.0'), 'SDKROOT': 'iphoneos', 'SUPPORTED_PLATFORMS': quoted('iphoneos iphonesimulator'),
              'TARGETED_DEVICE_FAMILY': quoted('1,2'), 'ENABLE_USER_SCRIPT_SANDBOXING': 'YES', 'CODE_SIGN_STYLE': 'Automatic'}
    project_config = config_list('project-config', common)
    app_config = config_list('app-config', {'PRODUCT_NAME': 'xcsave', 'PRODUCT_MODULE_NAME': 'XCSave', 'PRODUCT_BUNDLE_IDENTIFIER': quoted('fun.xcsave'),
                                          'INFOPLIST_FILE': quoted('XCSave/Info.plist'),
                                          'SWIFT_OBJC_BRIDGING_HEADER': quoted('XCSave/Bridge/XCSave-Bridging-Header.h'),
                                          'ASSETCATALOG_COMPILER_APPICON_NAME': 'AppIcon', 'ASSETCATALOG_COMPILER_GLOBAL_ACCENT_COLOR_NAME': quoted(''),
                                          'FRAMEWORK_SEARCH_PATHS': refs([quoted('$(inherited)'), quoted('$(PROJECT_DIR)/Frameworks')]),
                                          'OTHER_LDFLAGS': refs([quoted('$(inherited)'), quoted('-ObjC'), quoted('-lc++'), quoted('-lresolv')]),
                                          'LD_RUNPATH_SEARCH_PATHS': quoted('$(inherited) @executable_path/Frameworks'), 'ENABLE_TESTABILITY': 'YES'})
    activity_config = config_list('activity-config', {'PRODUCT_NAME': 'XCSaveLiveActivity', 'PRODUCT_MODULE_NAME': 'XCSaveLiveActivity',
                                                      'PRODUCT_BUNDLE_IDENTIFIER': quoted('fun.xcsave.liveactivity'),
                                                      'INFOPLIST_FILE': quoted('LiveActivityExtension/Info.plist'),
                                                      'IPHONEOS_DEPLOYMENT_TARGET': quoted('16.2'), 'APPLICATION_EXTENSION_API_ONLY': 'YES',
                                                      'SKIP_INSTALL': 'YES', 'CODE_SIGN_ENTITLEMENTS': quoted(''),
                                                      'LD_RUNPATH_SEARCH_PATHS': quoted('$(inherited) @executable_path/Frameworks @executable_path/../../Frameworks')})
    test_config = config_list('test-config', {'PRODUCT_NAME': 'XCSaveTests', 'PRODUCT_BUNDLE_IDENTIFIER': quoted('fun.xcsave.native.tests'),
                                            'GENERATE_INFOPLIST_FILE': 'YES', 'TEST_HOST': quoted('$(BUILT_PRODUCTS_DIR)/xcsave.app/xcsave'),
                                            'BUNDLE_LOADER': quoted('$(TEST_HOST)'), 'FRAMEWORK_SEARCH_PATHS': refs([quoted('$(inherited)'), quoted('$(PROJECT_DIR)/Frameworks')])})
    app_target = ident('app-target')
    activity_target = ident('activity-target')
    project_id = ident('project')
    proxy = add('test-proxy', fields(isa='PBXContainerItemProxy', containerPortal=project_id, proxyType='1', remoteGlobalIDString=app_target, remoteInfo='xcsave'))
    dependency = add('test-dependency', fields(isa='PBXTargetDependency', target=app_target, targetProxy=proxy))
    activity_proxy = add('activity-proxy', fields(isa='PBXContainerItemProxy', containerPortal=project_id, proxyType='1', remoteGlobalIDString=activity_target, remoteInfo='XCSaveLiveActivity'))
    activity_dependency = add('activity-dependency', fields(isa='PBXTargetDependency', target=activity_target, targetProxy=activity_proxy))
    add('app-target', fields(isa='PBXNativeTarget', buildConfigurationList=app_config, buildPhases=refs([source_phase, framework_phase, resource_phase, embed_phase]),
                             buildRules='()', dependencies=refs([activity_dependency]), name='xcsave', productName='xcsave', productReference=product, productType=quoted('com.apple.product-type.application')))
    add('activity-target', fields(isa='PBXNativeTarget', buildConfigurationList=activity_config, buildPhases=refs([activity_source_phase, activity_framework_phase, activity_resource_phase]),
                                  buildRules='()', dependencies='()', name='XCSaveLiveActivity', productName='XCSaveLiveActivity', productReference=activity_product, productType=quoted('com.apple.product-type.app-extension')))
    test_target = add('test-target', fields(isa='PBXNativeTarget', buildConfigurationList=test_config, buildPhases=refs([test_source_phase, test_framework_phase, test_resource_phase]),
                                          buildRules='()', dependencies=refs([dependency]), name='XCSaveTests', productName='XCSaveTests', productReference=test_product, productType=quoted('com.apple.product-type.bundle.unit-test')))
    add('project', fields(isa='PBXProject', attributes='{ BuildIndependentTargetsInParallel = YES; LastUpgradeCheck = 1530; TargetAttributes = { ' + app_target + ' = { CreatedOnToolsVersion = 15.3; }; ' + activity_target + ' = { CreatedOnToolsVersion = 15.3; }; ' + test_target + ' = { CreatedOnToolsVersion = 15.3; TestTargetID = ' + app_target + '; }; }; }',
                          buildConfigurationList=project_config, compatibilityVersion=quoted('Xcode 14.0'), developmentRegion='zh-Hans', hasScannedForEncodings='0',
                          knownRegions=refs([quoted('zh-Hans'), 'en', 'Base']), mainGroup=main_group, productRefGroup=products,
                          projectDirPath=quoted(''), projectRoot=quoted(''), targets=refs([app_target, activity_target, test_target])))
    text = '// !$*UTF8*$!\n{\n archiveVersion = 1;\n classes = {};\n objectVersion = 56;\n objects = {\n'
    for key, value in sorted(objects.items()): text += '  ' + key + ' = { ' + value + ' };\n'
    text += ' };\n rootObject = ' + project_id + ';\n}\n'
    project.mkdir(exist_ok=True)
    if check:
        assert (project / 'project.pbxproj').read_text(encoding='utf-8') == text, 'Regenerate project after changing source files'
    else:
        (project / 'project.pbxproj').write_text(text, encoding='utf-8')
    for scheme_name, suffix in [('xcsave-native', ''), ('xcsave-native-lan', '-LAN')]:
        scheme = f'''<?xml version="1.0" encoding="UTF-8"?>
<Scheme LastUpgradeVersion="1530" version="1.7">
<BuildAction parallelizeBuildables="YES" buildImplicitDependencies="YES"><BuildActionEntries>
<BuildActionEntry buildForTesting="YES" buildForRunning="YES" buildForProfiling="YES" buildForArchiving="YES" buildForAnalyzing="YES"><BuildableReference BuildableIdentifier="primary" BlueprintIdentifier="{app_target}" BuildableName="xcsave.app" BlueprintName="xcsave" ReferencedContainer="container:xcsave-native.xcodeproj"/></BuildActionEntry>
</BuildActionEntries></BuildAction>
<TestAction buildConfiguration="Debug{suffix}" selectedDebuggerIdentifier="Xcode.DebuggerFoundation.Debugger.LLDB" selectedLauncherIdentifier="Xcode.IDEFoundation.Launcher.LLDB" shouldUseLaunchSchemeArgsEnv="YES" codeCoverageEnabled="YES"><Testables><TestableReference skipped="NO"><BuildableReference BuildableIdentifier="primary" BlueprintIdentifier="{test_target}" BuildableName="XCSaveTests.xctest" BlueprintName="XCSaveTests" ReferencedContainer="container:xcsave-native.xcodeproj"/></TestableReference></Testables></TestAction>
<LaunchAction buildConfiguration="Debug{suffix}" selectedDebuggerIdentifier="Xcode.DebuggerFoundation.Debugger.LLDB" selectedLauncherIdentifier="Xcode.IDEFoundation.Launcher.LLDB" launchStyle="0" useCustomWorkingDirectory="NO" ignoresPersistentStateOnLaunch="NO" debugDocumentVersioning="YES" debugServiceExtension="internal" allowLocationSimulation="YES"><BuildableProductRunnable runnableDebuggingMode="0"><BuildableReference BuildableIdentifier="primary" BlueprintIdentifier="{app_target}" BuildableName="xcsave.app" BlueprintName="xcsave" ReferencedContainer="container:xcsave-native.xcodeproj"/></BuildableProductRunnable></LaunchAction>
<ProfileAction buildConfiguration="Release{suffix}" shouldUseLaunchSchemeArgsEnv="YES" savedToolIdentifier="" useCustomWorkingDirectory="NO" debugDocumentVersioning="YES"><BuildableProductRunnable runnableDebuggingMode="0"><BuildableReference BuildableIdentifier="primary" BlueprintIdentifier="{app_target}" BuildableName="xcsave.app" BlueprintName="xcsave" ReferencedContainer="container:xcsave-native.xcodeproj"/></BuildableProductRunnable></ProfileAction>
<AnalyzeAction buildConfiguration="Debug{suffix}"/><ArchiveAction buildConfiguration="Release{suffix}" revealArchiveInOrganizer="YES"/></Scheme>'''
        path = project / f'xcshareddata/xcschemes/{scheme_name}.xcscheme'
        path.parent.mkdir(parents=True, exist_ok=True)
        if check:
            assert path.read_text(encoding='utf-8') == scheme, 'Shared scheme drift: ' + scheme_name
        else:
            path.write_text(scheme, encoding='utf-8')
        ET.parse(path)
    assert len(objects) == len(set(objects))
    print(json.dumps({'project': str(project), 'swiftSources': len(source_files) + len(shared_files) + len(activity_files), 'tests': len(test_files),
                      'schemes': ['xcsave-native', 'xcsave-native-lan'], 'embeddedExtensions': ['XCSaveLiveActivity.appex'],
                      'version': release['version'], 'build': release['build'], 'objects': len(objects), 'mode': 'check' if check else 'generated'}))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--check', action='store_true')
    generate(parser.parse_args().check)


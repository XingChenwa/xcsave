"""Read the generated OpenStep project and check target wiring independently."""
import json
from pathlib import Path
import plistlib
import re
import xml.etree.ElementTree as ET


def parse_openstep(raw):
    pattern = r'\s+|//[^\n]*|/\*.*?\*/|"(?:\\.|[^"\\])*"|[{}()=;,]|[^\s{}()=;,]+'
    tokens = [token for token in re.findall(pattern, raw, re.S)
              if not token.isspace() and not token.startswith(('//', '/*'))]
    cursor = 0

    def take(expected=None):
        nonlocal cursor
        if cursor >= len(tokens):
            raise ValueError('Unexpected end of OpenStep project')
        token = tokens[cursor]
        cursor += 1
        if expected is not None and token != expected:
            raise ValueError(f'Expected {expected!r}, found {token!r}')
        return token

    def value():
        token = take()
        if token == '{':
            result = {}
            while tokens[cursor] != '}':
                key = take()
                key = json.loads(key) if key.startswith('"') else key
                if key in result:
                    raise ValueError('Duplicate OpenStep key: ' + key)
                take('=')
                result[key] = value()
                take(';')
            take('}')
            return result
        if token == '(':
            result = []
            while tokens[cursor] != ')':
                result.append(value())
                if tokens[cursor] != ')':
                    take(',')
            take(')')
            return result
        return json.loads(token) if token.startswith('"') else token

    result = value()
    if cursor != len(tokens):
        raise ValueError('Trailing project data')
    return result


def audit_project(ios: Path):
    project = parse_openstep((ios / 'xcsave-native.xcodeproj/project.pbxproj').read_text(encoding='utf-8'))
    objects = project['objects']

    def get(reference, isa=None):
        result = objects[reference]
        assert isa is None or result['isa'] == isa, f'Wrong object type: {reference}'
        return result

    root = get(project['rootObject'], 'PBXProject')
    targets = {get(reference)['name']: get(reference, 'PBXNativeTarget') for reference in root['targets']}
    assert set(targets) == {'xcsave', 'XCSaveLiveActivity', 'XCSaveTests'}
    configs = {}
    for name, target in [('project', root), *targets.items()]:
        configuration = get(target['buildConfigurationList'], 'XCConfigurationList')
        configs[name] = {get(ref)['name']: get(ref, 'XCBuildConfiguration')['buildSettings']
                         for ref in configuration['buildConfigurations']}
        assert set(configs[name]) == {'Debug', 'Release', 'Debug-LAN', 'Release-LAN'}

    membership = {}
    for name, target in targets.items():
        paths = []
        for phase_ref in target['buildPhases']:
            phase = get(phase_ref)
            for build_ref in phase.get('files', []):
                build = get(build_ref, 'PBXBuildFile')
                file = get(build['fileRef'], 'PBXFileReference')
                if phase['isa'] == 'PBXSourcesBuildPhase':
                    paths.append(file['path'])
        assert len(paths) == len(set(paths)), 'Duplicate source in ' + name
        for path in paths:
            assert (ios / path).is_file(), 'Missing source: ' + path
        membership[name] = set(paths)
    assert any(path.startswith('Shared/') for path in membership['xcsave'] & membership['XCSaveLiveActivity'])
    assert all(path.startswith(('Shared/', 'LiveActivityExtension/')) for path in membership['XCSaveLiveActivity'])
    assert not any(path.startswith('LiveActivityExtension/') for path in membership['xcsave'])

    extension_ref = next(ref for ref in root['targets'] if get(ref)['name'] == 'XCSaveLiveActivity')
    assert any(get(ref, 'PBXTargetDependency')['target'] == extension_ref for ref in targets['xcsave']['dependencies'])
    embed = [get(ref) for ref in targets['xcsave']['buildPhases'] if get(ref)['isa'] == 'PBXCopyFilesBuildPhase']
    assert len(embed) == 1 and embed[0]['dstSubfolderSpec'] == '13'
    embedded_product = get(embed[0]['files'][0], 'PBXBuildFile')['fileRef']
    assert embedded_product == targets['XCSaveLiveActivity']['productReference']

    for name, settings in configs['xcsave'].items():
        lan = name.endswith('-LAN')
        assert settings['XCSAVE_LAN_ENABLED'] == ('YES' if lan else 'NO')
        assert ('XCSAVE_LAN' in settings['SWIFT_ACTIVE_COMPILATION_CONDITIONS'].split()) == lan
        with (ios / settings['CODE_SIGN_ENTITLEMENTS']).open('rb') as stream:
            entitlements = plistlib.load(stream)
        assert entitlements == ({'com.apple.developer.networking.multicast': True} if lan else {})
        extension = configs['XCSaveLiveActivity'][name]
        assert extension['IPHONEOS_DEPLOYMENT_TARGET'] == '16.2'
        assert extension['APPLICATION_EXTENSION_API_ONLY'] == 'YES' and extension['SKIP_INSTALL'] == 'YES'
        assert not extension['CODE_SIGN_ENTITLEMENTS']
        for target_name in ('xcsave', 'XCSaveLiveActivity', 'XCSaveTests'):
            assert 'DEVELOPMENT_TEAM' not in configs[target_name][name], 'A Team ID must not be hard-coded'
    schemes = {}
    for scheme, suffix in [('xcsave-native', ''), ('xcsave-native-lan', '-LAN')]:
        xml = ET.parse(ios / f'xcsave-native.xcodeproj/xcshareddata/xcschemes/{scheme}.xcscheme')
        for action, configuration in [('LaunchAction', 'Debug'), ('TestAction', 'Debug'),
                                      ('AnalyzeAction', 'Debug'), ('ProfileAction', 'Release'), ('ArchiveAction', 'Release')]:
            assert xml.find(action).get('buildConfiguration') == configuration + suffix
        schemes[scheme] = 'lan' if suffix else 'standard'
    return {'objects': len(objects), 'targets': list(targets), 'configurationsPerTarget': 4,
            'sourcesPerTarget': {name: len(paths) for name, paths in membership.items()},
            'schemes': schemes, 'standardRestrictedEntitlements': False,
            'lanMulticastEntitlement': True, 'extensionEmbedded': True}

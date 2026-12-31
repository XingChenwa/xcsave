import {existsSync, readFileSync, writeFileSync} from 'node:fs';
import {dirname, join, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const script = fileURLToPath(import.meta.url);
const root = resolve(dirname(script), '..');
const manifest = 'beta/channel.json';

function fields(version, build) {
    if (!/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version) ||
        typeof build !== 'string' || !/^\d{4,5}$/.test(build) ||
        [...version.split('.'), build].some(part => Number(part) > 65535)) {
        throw new Error('请检查三段版本号、数字构建号和 Windows 版本资源上限 65535');
    }
    return {version, build, windows: version + '.' + Number(build), msix: version + '.0'};
}

export function nextVersion({version, build}) {
    fields(version, build);
    const patch = version.replace(/\d+$/, value => String(Number(value) + 1));
    return fields(patch, String(Number(build) + 1).padStart(4, '0'));
}

// An owner-chosen release, such as a new major version, must still move forward.
export function chosenVersion(current, {version, build}) {
    const target = fields(version, build);
    const [from, to] = [current.version, target.version].map(value => value.split('.').map(Number));
    const changed = from.findIndex((part, index) => part !== to[index]);
    if (changed < 0 || to[changed] < from[changed] || Number(target.build) <= Number(current.build)) {
        throw new Error('指定的版本号和构建号都必须高于当前的 ' + current.version + ' / ' + current.build);
    }
    return target;
}

// Match the named fields, not arbitrary version strings in examples, dependencies or comments.
const metadata = [
    [manifest, /"version":\s*"([^"]+)"/, 'version'],
    [manifest, /"build":\s*"([^"]+)"/, 'build'],
    ['version.go', /\bbetaVersion\s*=\s*"([^"]+)"/, 'version'],
    ['version.go', /\bbetaBuild\s*=\s*"([^"]+)"/, 'build'],
    ['build/linux/nfpm/nfpm.yaml', /^version:\s*"([^"]+)"/m, 'version'],
    ['build/config.yml', /^  version:\s*"([^"]+)"/m, 'version'],
    ['build/windows/info.json', /"(?:file|product)_version":\s*"([^"]+)"/g, 'windows', 2],
    ['build/windows/info.json', /"(?:File|Product)Version":\s*"([^"]+)"/g, 'version', 2],
    ['build/windows/wails.exe.manifest', /<assemblyIdentity\b[^>]*\bversion="([^"]+)"/, 'windows'],
    ['build/windows/nsis/project.nsi', /^[ \t]*!define INFO_DISPLAY_VERSION\s+"([^"]+)"/m, 'version'],
    ['build/windows/nsis/project.nsi', /^[ \t]*!define INFO_PRODUCTVERSION\s+"([^"]+)"/m, 'windows'],
    ['build/windows/nsis/wails_tools.nsh', /^[ \t]*!define INFO_PRODUCTVERSION\s+"([^"]+)"/m, 'version'],
    ...['app_manifest', 'template'].map(file =>
        ['build/windows/msix/' + file + '.xml', /\bVersion="([^"]+)"/, 'msix']),
    ...['Info', 'Info.dev'].flatMap(file => [
        ['build/darwin/' + file + '.plist', /<key>CFBundleShortVersionString<\/key>\s*<string>([\d.]+)<\/string>/, 'version'],
        ['build/darwin/' + file + '.plist', /<key>CFBundleVersion<\/key>\s*<string>(\d+)<\/string>/, 'build'],
        ['build/ios/' + file + '.plist', /<key>CFBundleShortVersionString<\/key>\s*<string>([\d.]+)(?:-dev)?<\/string>/, 'version'],
        ['build/ios/' + file + '.plist', /<key>CFBundleVersion<\/key>\s*<string>(\d+)<\/string>/, 'build'],
    ]),
];

// change: false checks, true takes the next patch, {version, build} sets a chosen release.
export function clientVersion(project, change = false) {
    const path = name => join(project, 'desktop-wails', name);
    const config = JSON.parse(readFileSync(path(manifest), 'utf8'));
    const current = fields(config.version, config.build);
    const bump = Boolean(change);
    const target = change === true ? nextVersion(current) : change ? chosenVersion(current, change) : current;
    for (const suffix of ['-windows-amd64-setup.exe', '-macos-universal.zip', '-macos-universal.dmg', '-android-arm64.apk', '-android-arm64-debug.apk', '-ios-arm64.ipa']) {
        const installer = config.artifactPrefix + '-v' + target.version + suffix;
        if (bump && existsSync(join(project, 'dist', installer))) {
            throw new Error('安装包已存在，已停止升版 ' + installer);
        }
    }

    const originals = new Map();
    const changes = new Map();
    for (const [name, pattern, key, count = 1] of metadata) {
        if (!originals.has(name)) originals.set(name, readFileSync(path(name), 'utf8'));
        const source = changes.get(name) ?? originals.get(name);
        let matched = 0;
        const result = source.replace(pattern, (text, value) => {
            if (value !== current[key]) {
                throw new Error(name + ' 版本不一致，预期 ' + current[key] + '，实际 ' + value);
            }
            matched++;
            return text.replace(value, target[key]);
        });
        if (matched !== count) throw new Error(name + ' 缺少版本字段 ' + key);
        changes.set(name, result);
    }
    // Preflight every file before making changes. Roll back a failed write.
    if (bump) {
        const written = [];
        try {
            for (const [name, content] of changes) {
                written.push(name);
                writeFileSync(path(name), content);
            }
        } catch (error) {
            for (const name of written.reverse()) writeFileSync(path(name), originals.get(name));
            throw error;
        }
    }
    return target;
}

if (process.argv[1] && resolve(process.argv[1]) === script) {
    const [mode = '--check', version, build, ...extra] = process.argv.slice(2);
    const chosen = mode === '--set' && version && build && !extra.length;
    if (!chosen && (!['--check', '--next'].includes(mode) || version)) {
        throw new Error('使用 --check、--next 或 --set <版本> <构建号>');
    }
    const release = clientVersion(root, chosen ? {version, build} : mode === '--next');
    console.log('xcsave ' + release.version + '  build ' + release.build + '  Windows ' + release.windows);
}

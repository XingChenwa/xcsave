import assert from 'node:assert/strict';
import {copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {dirname, join} from 'node:path';
import {test} from 'node:test';
import {fileURLToPath} from 'node:url';
import {clientVersion, nextVersion} from './client-version.mjs';

const project = fileURLToPath(new URL('../', import.meta.url));

function fixture(t) {
    const dir = mkdtempSync(join(tmpdir(), 'xcsave-version-'));
    t.after(() => rmSync(dir, {recursive: true, force: true}));
    const files = [
        'beta/channel.json', 'version.go', 'build/config.yml', 'build/linux/nfpm/nfpm.yaml',
        'build/windows/info.json', 'build/windows/wails.exe.manifest',
        'build/windows/nsis/project.nsi', 'build/windows/nsis/wails_tools.nsh',
        'build/windows/msix/app_manifest.xml', 'build/windows/msix/template.xml',
        ...['ios', 'darwin'].flatMap(os => ['Info', 'Info.dev'].map(name => 'build/' + os + '/' + name + '.plist')),
    ];
    for (const file of files) {
        const dest = join(dir, 'desktop-wails', file);
        mkdirSync(dirname(dest), {recursive: true});
        copyFileSync(join(project, 'desktop-wails', file), dest);
    }
    return dir;
}

test('increment the patch and decimal build, including carries', () => {
    assert.deepEqual(nextVersion({version: '0.1.0', build: '0100'}),
        {version: '0.1.1', build: '0101', windows: '0.1.1.101', msix: '0.1.1.0'});
    assert.equal(nextVersion({version: '0.1.9', build: '0109'}).windows, '0.1.10.110');
    assert.equal(nextVersion({version: '1.1.99', build: '0999'}).build, '1000');
    assert.throws(() => nextVersion({version: '1.0.1', build: '65535'}));
    assert.throws(() => nextVersion({version: '0.0.65535', build: '0123'}));
});

test('two deliveries progress independently and checks leave the version unchanged', t => {
    const dir = fixture(t);
    const original = clientVersion(project);
    for (const expected of [nextVersion(original), nextVersion(nextVersion(original))]) {
        assert.deepEqual(clientVersion(dir, true), expected);
        assert.deepEqual(clientVersion(dir), expected);
        const resource = JSON.parse(readFileSync(join(dir, 'desktop-wails/build/windows/info.json'), 'utf8'));
        assert.equal(resource.fixed.product_version, expected.windows);
        for (const name of ['Info', 'Info.dev']) {
            const plist = readFileSync(join(dir, 'desktop-wails/build/darwin', name + '.plist'), 'utf8');
            assert.equal(plist.match(/CFBundleVersion<\/key>\s*<string>(\d+)/)[1], expected.build);
            assert.equal(plist.match(/CFBundleShortVersionString<\/key>\s*<string>([\d.]+)/)[1], expected.version);
        }
    }
    assert.deepEqual(clientVersion(project), original);
});

test('a chosen release rewrites every field and can only move forward', t => {
    const dir = fixture(t);
    const original = clientVersion(dir);
    const chosen = {version: '9.0.0', build: '60000'};
    for (const stale of [{version: original.version, build: '60000'}, {version: '0.0.1', build: '60000'},
        {version: '9.0.0', build: original.build}, {version: '9.0', build: '60000'}, {version: '9.0.0', build: '70000'}]) {
        assert.throws(() => clientVersion(dir, stale));
    }
    assert.deepEqual(clientVersion(dir), original);
    assert.deepEqual(clientVersion(dir, chosen), {...chosen, windows: '9.0.0.60000', msix: '9.0.0.0'});
    assert.deepEqual(clientVersion(dir), clientVersion(dir, false));
    assert.equal(nextVersion(clientVersion(dir)).windows, '9.0.1.60001');
    assert.throws(() => clientVersion(dir, chosen), /必须高于/);
});

test('drift and duplicate artifacts stop the release before rewriting any file', t => {
    const dir = fixture(t);
    const next = nextVersion(clientVersion(dir));
    const manifest = join(dir, 'desktop-wails/beta/channel.json');
    const original = readFileSync(manifest, 'utf8');
    mkdirSync(join(dir, 'dist'));
    const base = join(dir, 'dist', JSON.parse(original).artifactPrefix + '-v' + next.version);
    for (const suffix of ['-windows-amd64-setup.exe', '-macos-universal.zip', '-macos-universal.dmg']) {
        const file = base + suffix;
        writeFileSync(file, 'prior release');
        assert.throws(() => clientVersion(dir, true), /安装包已存在/);
        assert.equal(readFileSync(file, 'utf8'), 'prior release');
        assert.equal(readFileSync(manifest, 'utf8'), original);
        rmSync(file);
    }
    writeFileSync(join(dir, 'desktop-wails/build/ios/Info.dev.plist'), '<plist/>');
    assert.throws(() => clientVersion(dir, true), /缺少版本字段/);
    assert.equal(readFileSync(manifest, 'utf8'), original);
    assert.equal(existsSync(base + '-windows-amd64-setup.exe'), false);
});

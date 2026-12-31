import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {createServer} from 'vite';

test('the embedded Rust core applies, switches and restores only validated themes', async t => {
    const vite = await createServer({
        root: fileURLToPath(new URL('../..', import.meta.url)),
        configFile: false,
        server: {middlewareMode: true, hmr:false},
        optimizeDeps: {noDiscovery: true},
        appType: 'custom',
    });
    t.after(() => vite.close());
    const core = await readFile(new URL('./ui-core.wasm', import.meta.url));
    assert.deepEqual(WebAssembly.Module.imports(new WebAssembly.Module(core)), []);
    const properties = new Map();
    const root = {
        dataset: {theme: 'light'},
        style: {
            setProperty: (key, value) => properties.set(key, value),
            removeProperty: key => properties.delete(key),
        },
    };
    let saved;
    let switchMode;
    let restore;
    let full = false;
    const mocks = {
        localStorage: {
            getItem: () => saved,
            setItem: (_key, value) => {
                if (full) throw new Error('quota');
                saved = value;
            },
        },
        document: {documentElement: root},
        window: {addEventListener(name, fn) { if (name === 'storage') restore = () => fn({key: null}); }},
        MutationObserver: class {
            constructor(fn) { switchMode = fn; }
            observe() {}
        },
        fetch: async url => {
            assert.match(String(url), /ui-core\.wasm/);
            return new Response(core, {headers: {'Content-Type': 'application/wasm'}});
        },
    };
    for (const [key, value] of Object.entries(mocks)) {
        const descriptor = Object.getOwnPropertyDescriptor(globalThis, key);
        Object.defineProperty(globalThis, key, {configurable: true, value});
        t.after(() => {
            if (descriptor) Object.defineProperty(globalThis, key, descriptor);
            else delete globalThis[key];
        });
    }

    const engine = await vite.ssrLoadModule('/src/theme/engine.ts');
    await engine.initThemes();
    const source = await readFile(new URL('../../../../examples/themes/senren-banka/theme.json', import.meta.url), 'utf8');
    const {visuals,...manifest} = JSON.parse(source);
    assert.equal(engine.getThemes().active, '');
    assert.deepEqual(engine.getThemes().installed, []);
    const sample = JSON.stringify({...manifest, text:{
        'zh-CN':{'nav.workbench':'首页'}, en:{'nav.workbench':'Home'},
    }});
    const imagePaths = Object.values(visuals).flatMap(v=>[v.image,v.darkImage]).filter(Boolean);
    const assets = Object.fromEntries(imagePaths.map(path=>[path, 'placeholder']));
    const actual = engine.previewTheme(source, assets);
    assert.equal(actual.visuals.hero.image,'images/hoori.webp');
    assert.equal(actual.visuals.hero.layout,'wide');
    assert.equal(actual.text['zh-CN']['nav.brand'],'千恋＊万花');
    assert.equal(actual.text['zh-CN']['nav.support'],'支持这个项目喵');
    assert.equal(actual.text.en['nav.support'],undefined);
    assert.throws(()=>engine.previewTheme(JSON.stringify({...manifest,text:{'zh-CN':{'nav.support':'喵'.repeat(25)}}})),/text/);
    const legacy = engine.previewTheme(JSON.stringify({...manifest, text:{en:{'nav.themes':'Label','nav.pc':'Computer'}},
        visuals:{'nav.themes':{},card:{radius:4}}}));
    assert.deepEqual(legacy.text.en,{'nav.themes':'Label','nav.pc':'Computer'});
    assert.deepEqual(legacy.visuals,{'nav.themes':{},card:{radius:4}});
    assert.equal(actual.visuals.background.image,'images/spring.webp');
    assert.equal(actual.visuals.background.darkImage,'images/lanterns.webp');
    const {storeCatalog,compareVersion} = await vite.ssrLoadModule('/src/theme/store.ts');
    assert.deepEqual(storeCatalog('{"themes":[]}'), []);
    const item = {id:'author.tides', key:'release-12', author:'Studio', name:'Tides', version:'1.10.0',
        format:'zip', status:'published', size:1234, sha256:'c'.repeat(64), builtin:true, tags:['Blue']};
    const rows=storeCatalog(JSON.stringify({themes:[item,{...item,id:manifest.id,key:'other'},
        {...item,id:manifest.id,key:'duplicate'}, {...item,id:'duplicate.key'},
        {...item,id:'invalid',key:'../bad'}, {...item,id:'private',key:'private',status:'pending'}]}),'en');
    assert.deepEqual(rows.map(t=>t.id),[item.id,manifest.id]);
    assert.ok(rows.every(t=>!('builtin' in t)));
    assert.ok(compareVersion('1.10.0','1.9.0')>0);
    assert.equal(compareVersion('1.0.0','1.0.0'),0);
    const copy=engine.copyDraft({source:sample,assets:{}},'en');
    assert.match(JSON.parse(copy.source).id,/^local\./);
    engine.startThemeTrial(copy);
    assert.match(engine.getThemes().trial,/\(copy\)$/);
    assert.equal(saved,undefined);
    engine.stopThemeTrial();
    assert.equal(engine.getThemes().active,'');
    assert.equal(root.dataset.themePlugin,undefined);
    assert.deepEqual(engine.takeThemeDraft(),copy);
    assert.equal(engine.takeThemeDraft(),undefined);
    const neutral = engine.getThemes();
    assert.equal(neutral.error, undefined);
    const preset = engine.previewTheme(sample);
    assert.equal(preset.id, 'xcsave.senren-banka');
    assert.equal(engine.getThemes(), neutral);
    assert.equal(saved, undefined);
    assert.throws(() => engine.previewTheme('猫'.repeat(24000)), /size/);
    assert.throws(() => engine.previewTheme('{"schema":1}'), /format/);
    assert.throws(() => engine.activateTheme('missing'), /missing/);
    assert.equal(engine.getThemes(), neutral);

    let updates = 0;
    const unsubscribe = engine.watchThemes(() => updates++);
    engine.installTheme(sample);
    const active = engine.getThemes();
    assert.equal(active.active, preset.id);
    assert.equal(engine.themeText('nav.workbench', 'zh-CN', 'fallback'), '首页');
    assert.equal(engine.themeText('nav.workbench', 'en', 'fallback'), 'Home');
    assert.equal(engine.themeText('nav.pc', 'en', 'fallback'), 'fallback');
    assert.equal(properties.get('--accent'), preset.light.accent.toLowerCase());
    root.dataset.theme = 'dark';
    switchMode();
    assert.equal(properties.get('--accent'), preset.dark.accent.toLowerCase());
    engine.installTheme(sample);
    restore();
    assert.equal(engine.getThemes(), active);
    assert.equal(updates, 1);
    unsubscribe();

    full = true;
    assert.throws(() => engine.removeTheme(preset.id), /storage/);
    assert.equal(engine.getThemes(), active);
    full = false;
    engine.activateTheme('');
    assert.equal(properties.size, 0);
    assert.equal(root.dataset.themePlugin, undefined);
    assert.equal(engine.themeText('nav.workbench', 'en', 'fallback'), 'fallback');
    engine.activateTheme(preset.id);
    engine.installTheme(JSON.stringify({...preset, version: '1.0.1'}));
    assert.equal(engine.getThemes().installed.length, 1);
    assert.equal(engine.getThemes().installed[0].version, '1.0.1');
    const valid = saved;
    engine.removeTheme(preset.id);
    assert.equal(engine.getThemes().active, '');
    assert.equal(properties.size, 0);
    assert.equal(updates, 1);

    saved = JSON.stringify({...JSON.parse(valid), active:'@senren-banka'});
    restore();
    assert.equal(engine.getThemes().active, '');
    assert.equal(engine.getThemes().error, undefined);
    assert.deepEqual(engine.getThemes().installed.map(t=>t.id), [preset.id]);
    saved = valid;
    restore();
    assert.equal(engine.getThemes().active, preset.id);
    const edited = JSON.parse(valid);
    edited.installed[0].dark.accent = 'url(unsupported)';
    saved = JSON.stringify(edited);
    restore();
    assert.equal(engine.getThemes().active, '');
    assert.equal(engine.getThemes().error, 'invalid');
    assert.equal(properties.size, 0);
    assert.equal(engine.getThemes().installed.length, 0);
    assert.equal(engine.themeError(new Error('size'), 'zh-CN').includes('64 KiB'), true);

    for (let i = 0; i < engine.MAX_THEMES; i++) {
        engine.installTheme(JSON.stringify({...preset, id: 'preset-' + i}));
    }
    assert.throws(() => engine.installTheme(sample), /limit/);
    assert.equal(engine.getThemes().installed.length, engine.MAX_THEMES);
});

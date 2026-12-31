import test from 'node:test';
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {createServer} from 'vite';

const vite = await createServer({
    root: fileURLToPath(new URL('../..', import.meta.url)),
    configFile: false,
    server: {middlewareMode: true, hmr: false},
    optimizeDeps: {noDiscovery: true},
    appType: 'custom',
});
const {applyVisuals, isVisualPath, parseVisuals, visualLayers, visualSlots, visualSurfaceStyle} =
    await vite.ssrLoadModule('/src/theme/visuals.ts');
await vite.close();

const day = 'images/浅色 1.PNG';
const night = 'images/dark.webp';
const urls = {[day]: 'blob:null/light', [night]: 'blob:null/dark'};

test('visual declarations accept only local files, fixed regions and typed properties', () => {
    const valid = Object.fromEntries(visualSlots.map(key => [key, {image: day}]));
    assert.deepEqual(parseVisuals(valid, urls), valid);
    assert.equal(isVisualPath(day), true);
    for (const file of ['images/../a.png', 'images/.hidden.jpg', 'images/ star.webp', 'IMAGES/a.png',
        'images/a.svg', 'https://example.com/a.png', 'images/' + 'x'.repeat(120) + '.jpg']) {
        assert.equal(isVisualPath(file), false);
    }
    assert.throws(() => parseVisuals({hero: {image: night}}, {}), /reference/);
    assert.throws(() => parseVisuals({hero: {layers: [{image: 'images/x.png'}]}}, urls), /reference/);
    assert.throws(() => parseVisuals({unrecognized: {}}, urls), /visual/);
    for (const style of [null, [], {opacity: 101}, {scale: 9}, {radius: 49}, {x: 42.1}, {y: '50'},
        {fit: 'constructor'}, {shadow: 'toString'}, {darkBorder: 'url(invalid)'}, {script: 'no'},
        {blur:25}, {brightness:19}, {contrast:201}, {saturation:-1}, {fillOpacity:101},
        {layout:'fullscreen'}, {align:'center'}, {layers:[{image:day,blur:5}]},
        {layers: [{}]}, {layers: [{image: day, layers: []}]}, {layers: Array(4).fill({image: day})}]) {
        assert.throws(() => parseVisuals({hero: style}, urls), /visual/);
    }
});

test('custom layout only applies to the banner and colors use separate alpha', () => {
    assert.throws(()=>parseVisuals({sidebar:{layout:'wide'}},{}),/visual/);
    const {hero}=parseVisuals({hero:{layout:'wide',align:'right',fillOpacity:50,blur:2,color:'#44AAFF'}},{});
    assert.equal(visualSurfaceStyle(hero,false)['background-color'],'#44AAFF80');
    assert.equal(visualSurfaceStyle(hero,false).opacity,undefined);
});

test('light, dark and overlay settings are resolved independently without changing text opacity', () => {
    const {sidebar} = parseVisuals({sidebar: {
        image: day, darkImage: night, color: '#FFFEEE', darkColor: '#112233', opacity: 60,
        x: 12, fit: 'contain', layers: [{darkImage: day, scale: 28, fit: 'tile', opacity: 22}],
    }}, urls);
    assert.deepEqual(visualSurfaceStyle(sidebar, true), {'background-color': '#112233'});
    const light = visualLayers(sidebar, urls, false);
    assert.equal(light.length, 1);
    assert.equal(light[0]['background-size'], 'contain');
    assert.equal(light[0]['background-position'], '12% 50%');
    const dark = visualLayers(sidebar, urls, true);
    assert.equal(dark.length, 2);
    assert.equal(dark[0]['background-image'], 'url("blob:null/dark")');
    assert.equal(dark[1]['background-repeat'], 'repeat');
    assert.equal(dark[1]['background-size'], '28% auto');
    assert.equal(dark[1].opacity, '0.22');
    assert.deepEqual(visualLayers(sidebar, {[day]: 'https://example.com/a.png'}, false), []);
    assert.deepEqual(visualLayers({image: day, opacity: 0}, urls, false), []);
});

test('switching the theme replaces the scoped sheet and removes all visual overrides', t => {
    const sheets = new Set();
    const saved = Object.getOwnPropertyDescriptor(globalThis, 'document');
    t.after(() => {
        if (saved) Object.defineProperty(globalThis, 'document', saved);
        else delete globalThis.document;
    });
    Object.defineProperty(globalThis, 'document', {configurable: true, value: {
        createElement: () => ({dataset: {}, remove() { sheets.delete(this); }}),
        head: {appendChild(sheet) { sheets.add(sheet); }},
    }});
    const style = parseVisuals({hero: {image: day, darkImage: night}}, urls);
    applyVisuals(style, urls, false);
    assert.match([...sheets][0].textContent, /blob:null\/light/);
    applyVisuals(style, urls, true);
    assert.equal(sheets.size, 1);
    assert.match([...sheets][0].textContent, /blob:null\/dark/);
    assert.doesNotMatch([...sheets][0].textContent, /blob:null\/light/);
    const wallpaper = {background:{image:day, darkImage:night}, card:{fillOpacity:80}};
    const palette = {panel:'#fffcfb', bg:'#fcf2f2', accent:'#b4284f'};
    applyVisuals(parseVisuals(wallpaper, urls),urls,true,palette);
    assert.match([...sheets][0].textContent, /backdrop-filter:blur/);
    assert.match([...sheets][0].textContent, /blob:null\/dark/);
    wallpaper.background.opacity = 0;
    applyVisuals(parseVisuals(wallpaper, urls),urls,false,palette);
    assert.match([...sheets][0].textContent, /background-color:#fffcfbcc/);
    assert.doesNotMatch([...sheets][0].textContent, /backdrop-filter|blob:null|::before/);
    applyVisuals(undefined, {}, false);
    assert.equal(sheets.size, 0);
});

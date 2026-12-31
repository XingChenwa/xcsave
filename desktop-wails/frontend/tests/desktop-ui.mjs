// Run from desktop-wails/frontend with the console's Playwright dependencies installed.
// npm run test:ui -- --screenshots refreshes the two public product previews.
import {createServer} from 'vite';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';
import {mkdir, readFile, writeFile} from 'node:fs/promises';
import {strict as assert} from 'node:assert';

const consoleRoot = new URL('../../../module-server/console/', import.meta.url);
const {chromium} = createRequire(new URL('package.json',consoleRoot))('playwright');
const screenshots = process.argv.includes('--screenshots');
// Check the two platform branches on the same host. Browser emulation is
// separate from testing AppKit, Finder and keyboard dispatch on a real Mac.
const mac = process.argv.includes('--mac');
const output = new URL('src/site/assets/', consoleRoot);
const frontend = await createServer({server:{host:'127.0.0.1', port:0, strictPort:false, hmr:false}});
let browser;
try {
    await frontend.listen();
    const url = 'http://127.0.0.1:' + frontend.httpServer.address().port;
    browser = await chromium.launch({channel:'msedge',headless:true});
    for (const locale of ['zh-CN','en']) {
        const page = await browser.newPage({viewport:{width:1440,height:900},locale,colorScheme:'light'});
        if (mac) await page.addInitScript(() => {
            Object.defineProperty(navigator,'platform',{value:'MacIntel'});
            Object.defineProperty(navigator,'maxTouchPoints',{value:0});
            Object.defineProperty(window.crypto,'randomUUID',{value:undefined});
        });
        page.setDefaultTimeout(10000);
        const errors = [];
        page.on('pageerror', e => errors.push(e.message));
        // Mock the host boundary only. No application components or styles are substituted.
        await page.route('**/*', async route => {
            const target = new URL(route.request().url());
            if (target.origin !== url) return route.abort();
            if (target.pathname !== '/src/api.ts') return route.continue();
            const response = await route.fetch();
            const body = await response.text();
            await route.fulfill({response, body:body + '\n;(' + hostFixture.toString() + ')(backend);'});
        });
        await page.goto(url);
        try {
            await page.locator('.save-row').first().waitFor();
        } catch (e) {
            console.error(errors.slice(0,4), (await page.locator('body').innerText()).slice(0,240));
            throw e;
        }
        await page.evaluate(async () => {
            await document.fonts.ready;
            await Promise.all([...document.images].map(i => i.decode().catch(()=>{})));
        });
        assert.equal(await page.locator('.save-row').count(),4);
        if (mac) {
            assert.equal(await page.locator('html').getAttribute('data-platform'),'darwin');
            assert.equal(await page.locator('[data-window-drag],.window-controls,.window-chrome').count(),0);
            assert.equal((await page.locator('.studio-topbar').evaluate(el => getComputedStyle(el).getPropertyValue('--wails-draggable'))).trim(),'no-drag');
            assert.equal(await page.locator('.studio-search').getAttribute('aria-keyshortcuts'),'Meta+K');
            assert.equal(await page.locator('.studio-search kbd').innerText(),'⌘ K');
            await page.keyboard.press('Control+k');
            assert.equal(await page.locator('.search-dialog').count(),0);
            await page.keyboard.press('Meta+k');
            await page.locator('.search-dialog input:focus').waitFor();
            await page.keyboard.press('Escape');
            await page.locator('.search-dialog').waitFor({state:'hidden'});
            await page.keyboard.press('Meta+l');
            await page.locator('dialog.xc-wide[open]').waitFor();
            await page.keyboard.press('Escape');
            await page.locator('dialog.xc-wide[open]').waitFor({state:'hidden'});
            const result=await page.evaluate(async () => {
                const {localTaskId}=await import('/src/features/desktop/tasks.ts');
                const {canRunInstaller,desktopPlatform}=await import('/src/lib/platform.ts');
                return [localTaskId()!==localTaskId(), canRunInstaller('installer'),desktopPlatform('windows','MacIntel')];
            });
            assert.deepEqual(result,[true,false,'windows']);
        } else if (await page.locator('html').getAttribute('data-platform')==='windows') {
            assert.equal(await page.locator('.studio-search').getAttribute('aria-keyshortcuts'),'Control+K');
            assert.equal(await page.locator('.studio-search kbd').innerText(),'Ctrl K');
            assert.equal(await page.locator('.studio-topbar[data-window-drag]').count(),1);
            assert.equal(await page.evaluate(async()=> (await import('/src/lib/platform.ts')).canRunInstaller('installer')),true);
        }
        assert.equal(await page.locator('.toast-text').count(),0);
        if (screenshots) for (const colorScheme of ['light','dark']) {
            await page.emulateMedia({colorScheme});
            await page.locator('html[data-theme="'+colorScheme+'"]').waitFor();
            await page.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>r()))));
            const bytes = await page.screenshot({type:'png',animations:'disabled'});
            const webp = await page.evaluate(async src => {
                const image = new Image();
                image.src = 'data:image/png;base64,' + src;
                await image.decode();
                const canvas = document.createElement('canvas');
                canvas.width = image.width;
                canvas.height = image.height;
                canvas.getContext('2d').drawImage(image,0,0);
                return canvas.toDataURL('image/webp',0.96).split(',')[1];
            }, bytes.toString('base64'));
            await mkdir(output,{recursive:true});
            await writeFile(new URL('client-preview' + (locale==='en' ? '-en' : '') +
                (colorScheme==='dark' ? '-dark' : '') + '.webp',output), Buffer.from(webp,'base64'));
        }
        await page.emulateMedia({colorScheme:'light'});
        await page.locator('.history-head button').nth(1).click();
        await page.locator('.desk-empty').waitFor();
        await page.locator('.history-head button').first().click();
        await page.locator('.save-row').first().waitFor();
        for (const w of [1100,850,720]) {
            await page.setViewportSize({width:w,height:760});
            assert.ok(await page.locator('.app-content').evaluate(el=>el.scrollWidth<=el.clientWidth+1),'overflow at ' + w);
        }
        await page.setViewportSize({width:1440,height:900});
        await page.locator('.quick button').first().click();
        await page.waitForURL(/#.*pc/);
        await page.locator('.side-brand').click();
        await page.locator('.desk').waitFor();
        await page.locator('.side-bottom .side-item').last().click();
        const look = page.locator('.settings-page .look');
        await look.locator('.theme-store-open').waitFor();
        assert.equal(await page.locator('[data-theme-icon="themes"]').count(),1);
        assert.equal(await look.locator('.plugin-list, .restore').count(),0);
        assert.equal(await page.locator('html[data-theme-plugin]').count(),0);
        await look.locator('.theme-create').click();
        await look.locator('.samples').waitFor();
        const edit = look.locator('textarea');
        const raw = await edit.inputValue();
        if (mac) {
            assert.ok(await edit.evaluate(el=>['z','k','j','l','c','x','a','v'].every(key=>
                el.dispatchEvent(new KeyboardEvent('keydown',{key,metaKey:true,cancelable:true,bubbles:true})))));
            assert.equal(await page.locator('.search-dialog,dialog.xc-panel[open]').count(),0);
            assert.match(await page.locator('.xc-personal').innerText(),/⌘ \+ L/);
        }
        await edit.fill('{"schema":1,"script":"not a theme"}');
        await look.locator('[role=alert]').waitFor();
        assert.equal(await look.locator('.apply').count(),0);
        await edit.fill(raw);
        await look.locator('.apply .primary').click();
        await page.locator('html[data-theme-plugin^="local."]').waitFor();
        await look.locator('.look-options').last().locator('button').last().click();
        await page.locator('html[data-theme=dark]').waitFor();
        await page.reload();
        await look.locator('.selected .plugin').waitFor();
        await look.locator('.look-options').first().locator('button').nth(locale==='en'?1:2).click();
        await look.locator('.selected .tool').last().click();
        await look.locator('button.danger').click();
        await page.locator('html:not([data-theme-plugin])').waitFor();
        await look.locator('.theme-file').setInputFiles({name:'test.json',mimeType:'application/json',buffer:Buffer.from(raw)});
        await look.locator('.apply .primary').click();
        await page.locator('html[data-theme-plugin]').waitFor();
        await look.locator('.restore').click();
        await page.locator('html:not([data-theme-plugin])').waitFor();
        await testImageTheme(page, look, locale);
        await page.setViewportSize({width:780,height:740});
        assert.ok(await look.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'appearance overflow');
        if (mac) {
            await page.evaluate(async () => {
                const {backend}=await import('/src/api.ts');
                backend.checkAppUpdate=async()=>({currentVersion:'1.0.22',available:true,required:true,
                    release:{version:'1.0.23',size:100,artifactType:'installer'}});
                backend.startAppUpdateDownload=async()=>({kind:'app',version:'1.0.23',state:'complete',artifactType:'installer'});
                backend.installDownloadedUpdate=async()=>{throw Error('Windows installer invoked on macOS')};
                backend.openDownloadedUpdateFolder=async()=>{window.finderOpened=true};
            });
            await page.locator('.module-update-actions button').last().click();
            const gate=page.locator('dialog.required-update[open]');
            await gate.locator('footer button.primary').click();
            // The theme test above changed the interface to the other language.
            const label=locale==='en'?'在访达中显示':'Show in Finder';
            await gate.getByRole('button',{name:label}).click();
            await page.waitForFunction(()=>window.finderOpened===true);
            assert.equal(await page.locator('.module-update-actions button.primary').count(),0);
        }
        assert.deepEqual(errors.slice(0,3),[]);
        console.log('Desktop checks passed',locale);
        await page.close();
    }
} finally {
    await browser?.close();
    await frontend.close();
}

async function testImageTheme(page, look, locale) {
    const sourceDir = new URL('../../../examples/themes/senren-banka/', import.meta.url);
    const source = await readFile(new URL('theme.json',sourceDir), 'utf8');
    const files = Object.values(JSON.parse(source).visuals).flatMap(item=>[item.image,item.darkImage]).filter(Boolean);
    const assets = Object.fromEntries(await Promise.all(files.map(async name => [
        name, 'data:image/'+name.split('.').pop()+';base64,' + (await readFile(new URL(name,sourceDir))).toString('base64'),
    ])));
    // The Go test reads the actual archive and matches every byte against these
    // same files. Mock only the native bridge and the OS save dialog here.
    await page.evaluate(async ({source, assets}) => {
        const {backend} = await import('/src/api.ts');
        backend.readThemeArchive = async data => {
            if (!data.startsWith('UEs')) throw Error('archive');
            return JSON.stringify({source,assets});
        };
    },{source, assets});
    await look.locator('.theme-file').setInputFiles(fileURLToPath(new URL('../../../examples/themes/senren-banka.xcsave-theme.zip',import.meta.url)));
    await look.locator('.theme-slot').selectOption('logo');
    await look.locator('.theme-image-file').setInputFiles({name:'invalid.png',mimeType:'image/png',buffer:Buffer.from('bad')});
    await look.locator('[role=alert]').first().waitFor();
    await look.locator('.theme-image-file').setInputFiles(fileURLToPath(new URL('../public/brand-icon.png',import.meta.url)));
    await page.waitForFunction(()=>document.querySelector('.look textarea')?.value.includes('images/brand-icon.png'));
    await look.locator('.theme-export').click();
    await page.waitForFunction(count=>window.exportedTheme?.count===count,files.length);
    assert.equal(await page.evaluate(()=>window.exportedTheme.manifest.visuals.logo.image),'images/brand-icon.png');
    assert.equal(await page.locator('html[data-theme-plugin]').count(),0);
    if (locale === 'en' && process.argv.includes('--theme-preview')) {
        await page.setViewportSize({width:1440,height:1350});
        await look.locator('.theme-slot').selectOption('hero');
        await look.locator('.theme-editor').screenshot({path:'../../dist/senren-v11-editor.png',animations:'disabled'});
        await page.setViewportSize({width:1440,height:900});
    }
    await look.locator('.apply .primary').click();
    await page.locator('html[data-theme-plugin="xcsave.senren-banka"]').waitFor();
    const bg=(selector)=>page.locator(selector).first().evaluate(el=>getComputedStyle(el,'::after').backgroundImage);
    assert.match(await bg('.app-body'),/blob:/);
    assert.match(await bg('.brand-visual'),/blob:/);
    assert.ok(await page.evaluate(()=>!localStorage.getItem('xcsave:themes:v1').includes('base64,')));
    await page.reload();
    await look.locator('.selected .plugin').waitFor();
    assert.match(await bg('.app-sidebar'),/blob:/);
    await page.locator('.side-brand').click();
    await page.locator('.desk .landscape').waitFor();
    assert.equal(await page.locator('.side-wordmark').textContent(),locale==='en'?'千恋＊万花':'Senren＊Banka');
    assert.match(await bg('.desk .landscape'),/blob:/);
    const dark = await bg('.desk-card.device');
    assert.match(dark,/blob:/);
    await page.locator('.side-bottom .side-item').last().click();
    await look.locator('.look-options').last().locator('button').nth(1).click();
    await page.locator('html[data-theme="light"]').waitFor();
    await page.locator('.side-brand').click();
    assert.match(await bg('.desk-card.device'),/blob:/);
    await page.locator('.side-bottom .side-item').last().click();
    await look.locator('.selected .tool').last().click();
    await look.locator('.plugin-list button.danger').click();
    await page.locator('html:not([data-theme-plugin])').waitFor();
    assert.equal(await page.locator('style[data-theme-visuals]').count(),0);
    assert.equal(await page.locator('.side-wordmark').textContent(),'xcsave');
    await testThemeStore(page, look, locale, {source, assets});
}

async function testThemeStore(page, look, locale, archive) {
    const capture = !mac && locale==='en' && process.argv.includes('--theme-preview');
    const snap = async name => {
        if (!capture) return;
        await page.evaluate(async () => {
            await Promise.all([...document.images].map(i=>i.decode().catch(()=>{})));
            await document.fonts.ready;
            await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
        });
        await page.screenshot({path:'../../dist/senren-v11-'+name+'.png',animations:'disabled'});
    };
    // testImageTheme runs after switching to the other language.
    const rail = page.locator('#xc-sidebar');
    const labels = rail.locator('.side-section-label, .side-item-label');
    const standard = await labels.allTextContents();
    assert.equal(standard.length, 15);
    const expected = locale==='en' ? standard.map(s=>s+'喵') : standard;
    await look.locator('.theme-store-open').click();
    await page.waitForURL(/#\/themes/);
    const store=page.locator('.theme-store');
    await store.locator('.store-offline').waitFor();
    assert.equal(await store.locator('.store-card').count(),0);
    await store.locator('.store-submit').waitFor();
    await store.locator('.store-manage').click();
    await look.locator('.theme-import').waitFor();
    await page.evaluate(async () => {
        const {backend} = await import('/src/api.ts');
        backend.themeStoreCatalog=async()=>JSON.stringify({themes:[]});
    });
    await page.locator('[data-theme-icon="themes"]').click();
    await store.locator('.store-empty').waitFor();
    assert.equal(await store.locator('.store-card').count(),0);
    await snap('empty-store');
    await page.evaluate(async pkg => {
        const {backend} = await import('/src/api.ts');
        const {id,name,author,version}=JSON.parse(pkg.source);
        backend.themeStoreCatalog=async()=>JSON.stringify({themes:[{id,name,author,version,
            key:'author-upload',format:'zip',status:'published',size:1952146,sha256:'d'.repeat(64)}]});
        backend.themeStorePackage=async key=>{
            if(key!=='author-upload') throw Error('unexpected key');
            return JSON.stringify(pkg);
        };
    }, archive);
    await store.locator('.store-refresh').click();
    const uploaded=store.locator('[data-theme-id="xcsave.senren-banka"] .store-open');
    await uploaded.waitFor();
    assert.equal(await store.locator('.store-card').count(),1);
    await store.locator('.store-search input').fill('senren banka');
    await snap('store');
    await uploaded.click();
    const detail=page.locator('dialog.store-detail[open]');
    await detail.locator('.view-options select').selectOption('background');
    assert.equal(await detail.locator('.show-background').count(),2);
    await snap('wallpaper');
    await detail.locator('.store-install').click();
    await page.locator('html[data-theme-plugin="xcsave.senren-banka"]').waitFor();
    await detail.locator('.store-close').click();
    await store.locator('[data-filter="installed"]').click();
    await uploaded.waitFor();
    await snap('active-store');
    for (const width of [1060,780,720]) {
        await page.setViewportSize({width,height:760});
        assert.ok(await store.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'theme store overflow at '+width);
    }
    await page.setViewportSize({width:1440,height:900});
    await store.locator('.store-manage').click();
    await look.locator('.selected .plugin').waitFor();
    await page.waitForFunction(list=>Array.from(document.querySelectorAll('#xc-sidebar .side-section-label, #xc-sidebar .side-item-label'), el=>el.textContent).join('|')===list.join('|'),expected);
    assert.deepEqual(await labels.allTextContents(),expected);
    assert.equal(await rail.locator('.support-author-link').getAttribute('title'),expected.at(-3));
    assert.ok(await labels.evaluateAll(nodes=>nodes.every(el=>el.scrollWidth<=el.clientWidth+1)));
    if (!mac && locale==='en' && process.argv.includes('--rail-preview')) {
        await rail.screenshot({path:'../../dist/senren-v111-sidebar.png',animations:'disabled'});
    }
    await snap('settings');
    for (const width of [1060,780,720]) {
        await page.setViewportSize({width,height:760});
        assert.ok(await look.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'theme settings overflow at '+width);
    }
    await page.setViewportSize({width:1440,height:900});
    let dayWallpaper;
    for (const mode of ['light','dark']) {
        await look.locator('.look-options').last().locator('button').nth(mode==='dark'?2:1).click();
        await page.locator('html[data-theme="'+mode+'"]').waitFor();
        await page.locator('.side-brand').click();
        await page.locator('.desk .landscape').waitFor();
        const wallpaper=await page.locator('.app-body').evaluate(el=>getComputedStyle(el,'::after').backgroundImage);
        assert.match(wallpaper,/blob:/);
        if(mode==='light') dayWallpaper=wallpaper;
        else assert.notEqual(wallpaper,dayWallpaper);
        assert.equal(await page.locator('.desk-head h1').textContent(),locale==='en'?'穗织町 · 存档手记':'Hoori · Save journal');
        assert.equal(await page.evaluate(()=>document.documentElement.style.getPropertyValue('--accent').toLowerCase()),mode==='dark'?'#ff98ad':'#b4284f');
        await snap(mode);
        await page.setViewportSize({width:780,height:760});
        assert.ok(await page.locator('.app-content').evaluate(el=>el.scrollWidth<=el.clientWidth+1),'dashboard overflow');
        if (mode==='light') await snap('narrow');
        await page.setViewportSize({width:1440,height:900});
        await page.locator('.side-bottom .side-item').last().click();
    }
    await look.locator('.theme-store-open').click();
    await uploaded.waitFor();
    await uploaded.click();
    await detail.locator('.store-default').click();
    await page.locator('html:not([data-theme-plugin])').waitFor();
    assert.deepEqual(await labels.allTextContents(), standard);
    assert.equal(await page.locator('style[data-theme-visuals]').count(),0);
    await detail.locator('.store-customize').click();
    await look.locator('.design-title').fill('My Hoori');
    await look.locator('.design-layout').selectOption('wide');
    await look.locator('.design-align').selectOption('right');
    const draft = JSON.parse(await look.locator('textarea').inputValue());
    assert.match(draft.id,/^local\./);
    assert.equal(draft.visuals.hero.image,'images/hoori.webp');
    await look.locator('.theme-effects summary').click();
    await look.locator('.theme-saturation').fill('64');
    await look.locator('.theme-brightness').fill('85');
    await look.locator('.theme-editor').evaluate(el=>el.scrollIntoView({block:'start'}));
    await snap('edit');
    await look.locator('.theme-try').click();
    await page.locator('.theme-trial').waitFor();
    await page.waitForFunction(() => document.querySelector('.desk-head h1')?.getBoundingClientRect().top >= 0);
    assert.equal(await page.locator('.desk-head h1').textContent(),'My Hoori');
    assert.equal(await page.locator('html').getAttribute('data-theme-layout'),'wide');
    const css = await page.locator('.desk .landscape').evaluate(el=>getComputedStyle(el,'::after').filter);
    assert.match(css,/saturate\(0\.64\)/);
    assert.ok(await page.evaluate(()=>!JSON.parse(localStorage.getItem('xcsave:themes:v1')).active));
    await snap('trial');
    await page.locator('.theme-trial button').click();
    await look.locator('.design-title').waitFor();
    assert.equal(await look.locator('.design-title').inputValue(),'My Hoori');
    assert.equal(await page.locator('html').getAttribute('data-theme-layout'),null);
    await look.locator('.apply .primary').click();
    await page.locator('html[data-theme-plugin="'+draft.id+'"]').waitFor();
    await page.reload();
    await look.locator('.selected .plugin').waitFor();
    assert.equal(await page.locator('html').getAttribute('data-theme-plugin'),draft.id);
    await look.locator('.selected .tool').last().click();
    await look.locator('.plugin-list button.danger').click();
    await page.locator('html:not([data-theme-plugin])').waitFor();
    // A locally installed copy remains usable after restart, even offline.
    await page.locator('[data-theme-icon="themes"]').click();
    await store.locator('.store-offline').waitFor();
    assert.equal(await store.locator('.store-card').count(),0);
    await page.evaluate(async () => {
        const {backend} = await import('/src/api.ts');
        const theme = {schema:1,id:'test.sakura',name:'Sakura',author:'Example',version:'1.0.1',
            light:{accent:'#B4284F'},dark:{accent:'#FF98AD'}};
        backend.themeStoreCatalog=async()=>JSON.stringify({themes:[{...theme,status:'published',
            key:'remote-1',format:'json',sha256:'a'.repeat(64),size:260,tags:['Sakura']}]});
        backend.themeStorePackage=async()=>JSON.stringify({source:JSON.stringify(theme),assets:{}});
    });
    await store.locator('.store-refresh').click();
    const remote=store.locator('[data-theme-id="test.sakura"] .store-open');
    await remote.waitFor();
    assert.equal(await store.locator('.store-card').count(),1);
    await store.locator('.store-search input').fill('Sakura');
    await remote.click();
    await detail.locator('.store-install').click();
    await page.locator('html[data-theme-plugin="test.sakura"]').waitFor();
    await detail.locator('.store-close').click();
    await store.locator('.store-manage').click();
    await look.locator('.selected .tool').last().click();
    await look.locator('.plugin-list button.danger').click();
    await page.locator('html:not([data-theme-plugin])').waitFor();
}

function hostFixture(backend) {
    const en = document.documentElement.lang==='en';
    const titles = en ? ['Beyond the Pines','Solar Circuit','Coastal Trails','Nightfall'] : ['群山之外','环日竞速','海岸旅途','夜幕之下'];
    const backups = titles.map((name,i)=>({
        id:'sample-'+i,platform:'ps5',titleId:'DEMO0000'+i,titleName:name,gameId:'demo-'+i,
        timestamp:'12-18  21:3'+(8-i),createdAt:new Date(2026,11,18-i,21-i,38-i).getTime(),
        slots:[],slotCount: [3,1,5,2][i],size:[244,138,52,276][i]*1024*1024,images:1,
        hasImported:true,hasWorkspace:true,downloadDir:'demo/'+i,workspacePath:'demo/'+i,
    }));
    const palette = [['#132d68','#f2a3a0'],['#a34129','#ffd275'],['#0f6276','#99fff0'],['#482155','#ca83ef']];
    const profiles = backups.map((b,i) => {
        const [a,z] = palette[i];
        const art = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 60"><defs><linearGradient id="s" x2="0" y2="1"><stop stop-color="'+a+'"/><stop offset="1" stop-color="'+z+'"/></linearGradient></defs><path fill="url(#s)" d="M0 0H60V60H0Z"/><circle cx="'+(41-i*7)+'" cy="24" r="'+(9+i*2)+'" fill="#fff2cf"/><path fill="'+a+'" d="M0 42L16 22 27 34 35 31 60 44V60H0Z"/><path fill="#122046" d="M0 48L23 43 38 45 60 27V60H0Z"/></svg>';
        return {...b, name:b.titleName, icon:'data:image/svg+xml,'+encodeURIComponent(art)};
    });
    Object.assign(backend, {
        themeStoreCatalog:async()=>{throw new Error('offline')},
        garlicStatus:async()=>({provider:'garlic',authorized:false}),
        clientLogs:async()=>({revision:1,entries:[],saveLogs:false}),
        exportThemeArchive: async (id,source,images) => {
            window.exportedTheme = {id, manifest: JSON.parse(source), count: Object.keys(images).length};
            return true;
        },
        agreementAccepted:async()=>true, appInfo:async()=>({version:'1.0.22'}), pendingAppLink:async()=>null,
        accountStatus:async()=>({signedIn:false,permissions:[]}), ps5Backups:async()=>backups,
        ps5StorageSettings:async()=>({diskTotal:512*2**30,diskFree:184*2**30,backupRoot:'demo'}),
        moduleCatalog:async()=>[], gameDirectory:async()=>profiles,
        ps5TransferStatus:async()=>({state:'idle',hostId:'sample',name:'PlayStation 5'}),
        checkAppUpdate:async()=>({available:false}), reportClientEvent:async()=>{},
    });
}

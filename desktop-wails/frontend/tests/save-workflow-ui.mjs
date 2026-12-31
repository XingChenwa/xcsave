import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {readFile,mkdir} from 'node:fs/promises';
import {createServer} from 'vite';
const {chromium,expect}=createRequire(new URL('../../../module-server/console/package.json',import.meta.url))('@playwright/test');
const original=await readFile(new URL('./desktop-ui.mjs',import.meta.url),'utf8');
const fixture=original.slice(original.indexOf('function hostFixture(backend)'));
const output=new URL('../../../dist/save-workflow-previews/',import.meta.url);
await mkdir(output,{recursive:true});
const server=await createServer({server:{host:'127.0.0.1',port:0,strictPort:false,hmr:false}});
let browser;
try {
    await server.listen();
    const origin='http://127.0.0.1:'+server.httpServer.address().port;
    browser=await chromium.launch({channel:'msedge',headless:true});
    for(const os of ['windows','darwin'])for(const locale of ['zh-CN','en']){
        const page=await browser.newPage({viewport:{width:1440,height:1000},locale,colorScheme:'light'});
        page.setDefaultTimeout(15000);
        const errors=[];page.on('pageerror',error=>errors.push(error.message));
        await page.addInitScript(os=>{
            Object.defineProperty(navigator,'platform',{value:os==='darwin'?'MacIntel':'Win32'});
            if(os==='darwin')Object.defineProperty(navigator,'maxTouchPoints',{value:0});
        },os);
        await page.route('**/*',async route=>{
            const target=new URL(route.request().url());
            if(target.origin!==origin)return route.abort();
            if(target.pathname!=='/src/api.ts')return route.continue();
            const response=await route.fetch();
            return route.fulfill({response,body:(await response.text())+'\n;('+fixture+')(backend);\n;('+workflowFixture.toString()+')(backend);'});
        });
        const en=locale==='en';
        const choose=async(label,option)=>{
            await page.getByRole('combobox',{name:label,exact:true}).click();
            await page.getByRole('option',{name:option,exact:true}).click();
        };
        try {
            await page.goto(origin+'/#/saves');
            await expect(page.locator('.workflow-backup-item')).toHaveCount(6);
            await page.getByRole('textbox',{name:en?'Search saves':'搜索存档',exact:true}).fill('ＭＯＯＮ Alice');
            await expect(page.locator('.workflow-backup-item')).toHaveCount(1);
            await choose(en?'Filter by preparation state':'筛选准备状态',en?'Editable copy':'可编辑副本');
            await expect(page.locator('[data-backup-id="a-ready"]')).toBeVisible();
            await page.reload();
            await expect(page.getByRole('textbox',{name:en?'Search saves':'搜索存档',exact:true})).toHaveValue('ＭＯＯＮ Alice');
            await expect(page.locator('.workflow-backup-item')).toHaveCount(1);
            await page.getByRole('button',{name:en?'Clear filters':'清除筛选',exact:true}).click();
            await expect(page.locator('.workflow-backup-item')).toHaveCount(6);
            await choose(en?'Filter by preparation state':'筛选准备状态',en?'Needs preparation':'待准备编辑');
            await expect(page.locator('[data-backup-id="a-raw"]')).toBeVisible();
            await expect(page.locator('.workflow-backup-item')).toHaveCount(1);
            assert(!(await page.locator('.workflow-backup-item .backup-facts').innerText()).includes(en?'save slots':'个存档槽'));
            await page.getByRole('button',{name:en?'Clear filters':'清除筛选',exact:true}).click();
            const details=page.locator('[data-backup-id="a-ready"] .workflow-backup-details');
            await details.locator('summary').click();
            await expect(details.getByRole('button',{name:en?'Version history':'版本历史',exact:true})).toBeVisible();
            await details.locator('summary').click();
            for(const width of [720,1024,1440]){
                await page.setViewportSize({width,height:1000});
                assert(await page.locator('.app-content').evaluate(node=>node.scrollWidth<=node.clientWidth+1),'library overflow at '+width);
            }
            await page.setViewportSize({width:1440,height:1000});
            await page.screenshot({path:new URL(os+'-'+locale+'-saves.png',output).pathname.replace(/^\/(\w:)/,'$1')});
            await page.getByRole('button',{name:en?'Back up from PS5':'从 PS5 备份',exact:true}).click();
            await expect(page.locator('.devices-console')).toHaveCount(2);
            await page.getByRole('option',{name:/Office PS5/}).click();
            await expect(page.locator('.workflow-selected-console h2')).toHaveText('Office PS5');
            await expect.poll(()=>page.evaluate(()=>localStorage.getItem('xcsave:preferred-ps5'))).toBe('aabbccddeeff');
            await expect(page.locator('.workflow-next-button')).toHaveText(en?'Connect to save service':'连接存档服务');
            assert.equal(await page.evaluate(()=>window.workflowCalls.authStarts),0);
            await page.locator('.workflow-next-button').click();
            const service=page.locator('.workflow-service-dialog[open]');
            await service.waitFor();
            await page.evaluate(()=>window.workflowFixture.failPairCheck=true);
            await service.locator('.settings-service-actions .btn.primary').click();
            await expect(service).toHaveCount(0);
            await expect(page.locator('.workflow-selected-console h2')).toHaveText('Office PS5');
            await expect(page.locator('.workflow-next-button')).toHaveText(en?'Check pairing again':'重新检查配对');
            assert.equal(await page.evaluate(()=>window.workflowCalls.pairings.length),0);
            await page.locator('.workflow-next-button').click();
            await expect(page.locator('.workflow-next-button')).toHaveText(en?'Pair this PS5':'与这台 PS5 配对');
            assert.equal(await page.evaluate(()=>window.workflowCalls.authStarts),1);
            await page.locator('.workflow-next-button').click();
            const pairing=page.locator('.pairing-dialog').first();
            await pairing.waitFor();
            assert.deepEqual(await page.evaluate(()=>window.workflowCalls.pairings),['aabbccddeeff']);
            assert.equal(await page.locator('.devices-console:disabled').count(),2);
            await page.evaluate(()=>{
                const state=window.workflowFixture;
                state.paired.aabbccddeeff=true;
                state.pair={...state.pair,state:'paired',prefixSaved:true};
            });
            await pairing.locator('.pairing-close').click();
            await expect(page.locator('.workflow-next-button')).toHaveText(en?'Read save list':'读取存档列表');
            assert.equal(await page.locator('.devices-console:disabled').count(),0);
            await expect(page.locator('.workflow-device-steps [aria-current="step"]')).toContainText(en?'Browse and back up':'浏览与备份');
            for(const width of [720,1024,1440]){
                await page.setViewportSize({width,height:1000});
                assert(await page.locator('.app-content').evaluate(node=>node.scrollWidth<=node.clientWidth+1),'device overflow at '+width);
            }
            await page.setViewportSize({width:1440,height:1000});
            await page.screenshot({path:new URL(os+'-'+locale+'-devices.png',output).pathname.replace(/^\/(\w:)/,'$1')});
            if(os==='darwin'&&!en){
                await page.emulateMedia({colorScheme:'dark'});
                await expect(page.locator('html')).toHaveAttribute('data-theme','dark');
                await page.screenshot({path:new URL('darwin-zh-CN-devices-dark.png',output).pathname.replace(/^\/(\w:)/,'$1')});
                await page.emulateMedia({colorScheme:'light'});
            }
            await page.locator('.workflow-local-backups').click();
            await expect(page).toHaveURL(/#\/saves\?host=aabbccddeeff&legacyHost=192\.168\.31\.20$/);
            await expect(page.locator('.workflow-backup-item')).toHaveCount(3);
            assert.deepEqual(await page.locator('.workflow-backup-item').evaluateAll(nodes=>nodes.map(n=>n.dataset.backupId).sort()),['b-legacy','b-missing','b-ready']);
            await page.reload();
            await expect(page.locator('.workflow-backup-item')).toHaveCount(3);
            await page.goto(origin+'/#/devices');
            await expect(page.locator('.workflow-selected-console h2')).toHaveText('Office PS5');
            assert.deepEqual(errors,[]);
            console.log(os+' '+locale+': filters, persistence, row actions, inline service setup, selected host, pairing lock and scoped navigation passed');
        } catch(error) {
            console.error(os,locale,page.url(),errors,(await page.locator('body').innerText()).slice(0,2200));
            await page.screenshot({path:new URL('failed-'+os+'-'+locale+'.png',output).pathname.replace(/^\/(\w:)/,'$1')});
            throw error;
        } finally {await page.close();}
    }
} finally {await browser?.close();await server.close();}

function workflowFixture(backend){
    const consoles=[
        {host:'192.168.31.10',name:'Living Room PS5',type:'PS5',hostId:'001122334455',firmware:'14220000',version:'14.22'},
        {host:'192.168.31.20',name:'Office PS5',type:'PS5',hostId:'aabbccddeeff',firmware:'14420000',version:'14.42'},
    ];
    const state=window.workflowFixture={authorized:false,paired:{'001122334455':true,'aabbccddeeff':false},pair:{state:'idle'},transfer:{state:'idle'}};
    window.workflowCalls={authStarts:0,pairings:[]};
    const make=(id,title,hostIndex,extra={})=>({
        id,titleName:title,titleId:'PPSA00001',gameId:'demo',platform:'ps5',owner:'alice',ownerName:'Alice',timestamp:'20261221-'+id,
        host:consoles[hostIndex].host,hostId:consoles[hostIndex].hostId,hostName:consoles[hostIndex].name,
        createdAt:1797850000000,size:1200000,images:1,slotCount:0,slots:[],hasRawBackup:true,hasImported:true,hasWorkspace:true,raw:true,
        downloadDir:'demo/'+id,backupRoot:'demo',workspacePath:'demo/'+id+'/workspace',...extra,
    });
    const rows=[
        make('a-ready','Moon 2',0),
        make('a-raw','Nightfall',0,{titleId:'PPSA00002',hasImported:false,hasWorkspace:false,decryptImages:[{id:'image-a',name:'sdimg',titleId:'PPSA00002',size:100}]}),
        make('b-ready','Solar 10',1,{titleId:'PPSA00003',owner:'bob',ownerName:'Bob'}),
        make('b-missing','Lost save',1,{titleId:'PPSA00004',hasRawBackup:false,hasImported:false,hasWorkspace:false}),
        make('b-legacy','Legacy backup',1,{titleId:'PPSA00006',hostId:'',owner:'legacy-user',ownerName:'Legacy user'}),
        make('local','Local import',0,{titleId:'PPSA00005',localOnly:true,owner:'local',ownerName:'Local'}),
    ];
    const account=()=>({provider:'garlic',signedIn:state.authorized,username:state.authorized?'Demo account':'',waiting:false});
    Object.assign(backend,{
        appInfo:async()=>({version:'1.0.33'}),
        ps5Backups:async()=>rows,
        discoverPS5:async()=>consoles,
        ps5PairingStatus:async()=>state.pair,
        ps5PairingAvailable:async id=>{if(state.failPairCheck){state.failPairCheck=false;throw new Error('Pairing check temporarily unavailable');}return Boolean(state.paired[id]);},
        startPS5Pairing:async console=>{
            window.workflowCalls.pairings.push(console.hostId);
            state.pair={...console,state:'waiting',sourceName:'xcsave',prefixSaved:false};
            return state.pair;
        },
        cancelPS5Pairing:async()=>{state.pair={...state.pair,state:'cancelled'};return state.pair;},
        ps5TransferStatus:async()=>state.transfer,
        garlicStatus:async()=>account(),
        garlicAuthStart:async()=>{++window.workflowCalls.authStarts;return {verificationUrl:'https://example.invalid/authorize',userCode:'',interval:1,expiresAt:Date.now()+60000};},
        garlicAuthPoll:async()=>{state.authorized=true;return {status:'authorized',account:account()};},
        garlicAuthCancel:async()=>account(),
        lanAccessStatus:async()=>({platform:navigator.platform.startsWith('Mac')?'darwin':'windows',supported:true,state:'idle',temporary:true,interfaces:[]}),
        selectSaveProvider:async()=>account(),
    });
}


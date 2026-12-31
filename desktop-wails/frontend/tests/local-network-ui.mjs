import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {readFile, mkdir} from 'node:fs/promises';
import {createServer} from 'vite';
const {chromium, expect} = createRequire(new URL('../../../module-server/console/package.json',import.meta.url))('@playwright/test');
const fixtureSource = await readFile(new URL('./desktop-ui.mjs',import.meta.url),'utf8');
const fixture = fixtureSource.slice(fixtureSource.indexOf('function hostFixture(backend)'));
const output = new URL('../../../dist/local-network-previews-1034/',import.meta.url);
await mkdir(output,{recursive:true});
const server = await createServer({server:{host:'127.0.0.1',port:0,strictPort:false,hmr:false}});
let browser;
try {
    await server.listen();
    const origin='http://127.0.0.1:'+server.httpServer.address().port;
    browser=await chromium.launch({channel:'msedge',headless:true});
    for (const os of ['windows','darwin']) for (const locale of ['zh-CN','en']) {
        const page=await browser.newPage({viewport:{width:1280,height:900},locale});
        const errors=[];page.on('pageerror',e=>errors.push(e.message));
        await page.addInitScript(os=>{
            Object.defineProperty(navigator,'platform',{value:os==='darwin'?'MacIntel':'Win32'});
            if(os==='darwin')Object.defineProperty(navigator,'maxTouchPoints',{value:0});
        },os);
        await page.route('**/*',async route=>{
            const target=new URL(route.request().url());
            if(target.origin!==origin)return route.abort();
            if(target.pathname!=='/src/api.ts')return route.continue();
            const res=await route.fetch();
            return route.fulfill({response:res,body:(await res.text())+'\n;('+fixture+')(backend);\n;('+networkFixture.toString()+')(backend,'+JSON.stringify(os)+');'});
        });
        await page.goto(origin+'/#/devices');
        await page.locator('.workflow-network-help > summary').click();
        const card=page.locator('.devices-page .local-network-access');
        try {await card.waitFor();}
        catch(error) {
            console.error(os,locale,page.url(),errors,(await page.locator('body').innerText()).slice(0,1600));
            await page.screenshot({path:new URL('failed-'+os+'-'+locale+'.png',output).pathname.replace(/^\/(\w:)/,'$1'),fullPage:false});
            throw error;
        }
        const en=locale==='en';
        const allow=card.getByRole('button',{name:en?'Allow local network access':'允许局域网访问',exact:true});
        await expect(allow).toBeEnabled();
        assert.equal(await page.evaluate(()=>window.networkCalls.requests),0,'page load must not request elevation');
        if(os==='windows') {
            await allow.click();
            await expect(card.locator('.local-network-error')).toContainText(en?'cancelled':'取消');
            await expect(card.locator('.local-network-badge')).toHaveCount(0);
            await allow.click();
            await expect(card.locator('.local-network-error')).toContainText('add-udp');
            await expect(card.locator('.local-network-badge')).toHaveCount(0);
            await allow.click();
            await expect(card.locator('.local-network-badge')).toContainText(en?'Enabled for this session':'本次已启用');
            await expect(card.locator('.local-network-scope')).toContainText('1004/1005');
            await card.getByRole('button',{name:en?'Remove temporary access':'关闭本次临时放行',exact:true}).click();
            await expect(allow).toBeEnabled();
            assert.equal(await page.evaluate(()=>window.networkCalls.releases),1);
        } else {
            const scans=await page.evaluate(()=>window.networkCalls.scans);
            await allow.click();
            await expect(card.locator('.local-network-error')).toContainText(en?'cancelled':'取消');
            await expect(card.locator('.local-network-badge')).toHaveCount(0);
            await allow.click();
            await expect(card.locator('.local-network-message').first()).toContainText(en?'incoming firewall':'防火墙传入规则');
            await expect(card.locator('.local-network-message').first()).toContainText(en?'separately':'仍需');
            await expect(card.locator('.local-network-badge')).toHaveCount(0,'requesting a Mac dialog is not proof of authorization');
            assert.equal(await page.evaluate(()=>window.networkCalls.scans),scans,'do not rescan before the user allows access');
            await card.getByRole('button',{name:en?'Search after allowing':'授权后重新搜索',exact:true}).click();
            assert.equal(await page.evaluate(()=>window.networkCalls.scans),scans+1);
            await card.getByRole('button',{name:en?'Incoming connection settings':'传入连接设置',exact:true}).click();
            await expect.poll(()=>page.evaluate(()=>window.networkCalls.firewallSettings)).toBe(1);
        }
        await card.getByRole('button',{name:en?(os==='windows'?'Firewall settings':'Open System Settings'):(os==='windows'?'防火墙设置':'打开系统设置'),exact:true}).click();
        await expect.poll(()=>page.evaluate(()=>window.networkCalls.settings)).toBe(1);
        for (const width of [720,1024,1280]) {
            await page.setViewportSize({width,height:900});
            assert(await page.locator('.app-content').evaluate(el=>el.scrollWidth<=el.clientWidth+1),'network card overflow at '+width);
        }
        await page.setViewportSize({width:1280,height:900});
        await page.screenshot({path:new URL(os+'-'+locale+'.png',output).pathname.replace(/^\/(\w:)/,'$1'),fullPage:false});
        await page.locator('.side-bottom .side-item').last().click();
        await expect(page.locator('.settings-page .local-network-access')).toBeVisible();
        assert.deepEqual(errors,[]);
        console.log(os+' '+locale+': explicit permission, cancellation, session cleanup, settings and responsive layout passed');
        await page.close();
    }
} finally {await browser?.close();await server.close();}

function networkFixture(backend,os) {
    let state='idle';
    window.networkCalls={requests:0,releases:0,settings:0,firewallSettings:0,scans:0};
    const status=()=>({platform:os,supported:true,state,temporary:os==='windows',interfaces:[{name:'LAN',address:'192.168.31.10'}]});
    Object.assign(backend,{
        lanAccessStatus:async()=>status(),
        requestLANAccess:async()=>{
            ++window.networkCalls.requests;
            if(os==='windows'&&window.networkCalls.requests===1)throw new Error('Windows 管理员授权已取消，未添加防火墙规则');
            if(os==='windows'&&window.networkCalls.requests===2)throw new Error('Windows firewall terminal [add-udp, 0x80070005]: Access denied');
            if(os==='darwin'&&window.networkCalls.requests===1)throw new Error('macOS 管理员授权已取消，未更改应用防火墙规则');
            state=os==='windows'?'active':'configured';return status();
        },
        releaseLANAccess:async()=>{++window.networkCalls.releases;state='idle';return status();},
        openLANSettings:async()=>{++window.networkCalls.settings;},
        openLANFirewallSettings:async()=>{++window.networkCalls.firewallSettings;},
        discoverPS5:async()=>{++window.networkCalls.scans;return [];},
        ps5PairingStatus:async()=>({state:'idle'}),
    });
}

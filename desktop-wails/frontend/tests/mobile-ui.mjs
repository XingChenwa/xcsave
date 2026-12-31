// Real mobile components, with only the native host boundary replaced.
import {createServer} from 'vite';
import {createRequire} from 'node:module';
import {mkdir,writeFile} from 'node:fs/promises';
import {strict as assert} from 'node:assert';

const {chromium} = createRequire(new URL('../../../module-server/console/package.json', import.meta.url))('playwright');
const output = new URL('../../../dist/mobile-preview/', import.meta.url);
await mkdir(output, {recursive:true});
const server = await createServer({server:{host:'127.0.0.1',port:0,hmr:false}});
let browser;
try {
    await server.listen();
    const origin = 'http://127.0.0.1:' + server.httpServer.address().port;
    browser = await chromium.launch({channel:'msedge',headless:true});
    for (const [name, width, height, agent] of [
        ['ios',390,844,'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1'],
        ['android',393,851,'Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/132.0.0.0 Mobile Safari/537.36'],
        ['ipad',820,1180,'Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1'],
        ['small',320,640,'Mozilla/5.0 (iPhone; CPU iPhone OS 15_4 like Mac OS X) Mobile/15E148'],
        ['landscape',844,390,'Mozilla/5.0 (Linux; Android 15) Mobile'],
    ]) {
        const page = await browser.newPage({viewport:{width,height},userAgent:agent,isMobile:true,hasTouch:true,locale:'zh-CN'});
        try {
        const errors = [];
        page.on('pageerror', e => errors.push(e.message));
        await page.route('**/*', async route => {
            const target = new URL(route.request().url());
            if (target.hostname === 'localhost' && target.port === '32119') return route.fulfill({contentType:'text/html; charset=utf-8',body:'<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><h1>网页模块内容</h1><button>保存工作副本</button>'});
            if (target.origin !== origin) return route.abort();
            if (target.pathname !== '/src/api.ts') return route.continue();
            const response = await route.fetch();
            await route.fulfill({response,body:(await response.text()) + '\n;(' + fixture.toString() + ')(backend,allowModuleStop);'});
        });
        await page.goto(origin);
        await page.locator('.m-bottom-nav').waitFor();
        assert.equal(await page.locator('.m-bottom-nav button').count(),5);
        assert.equal(await page.locator('.app-sidebar,.pc-save-page,.window-controls').count(),0);
        await page.locator('.m-save-row').first().waitFor();
        assert.equal(await page.evaluate(() => window.mobileCalls.filter(c => c[0] === 'module-transfer').length),0,
            'the home screen must not start an idle module download poll');
        assert.equal(await page.evaluate(() => window.mobileCalls.filter(c => c[0] === 'catalog').length),0,
            'the module catalog is loaded when its page is opened');
        await page.screenshot({path:new URL(`${name}-home.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await noOverflow(page);
        await page.locator('.m-bottom-nav button').nth(1).click();
        await page.getByRole('textbox',{name:'搜索存档'}).fill('黄昏');
        assert.equal(await page.locator('.m-save-row').count(),1);
        await page.locator('.m-save-row').click();
        await page.getByRole('button',{name:'导出 / 分享存档'}).click();
        assert.equal(await page.evaluate(() => window.mobileCalls.some(c => c[0] === 'export')),true);
        await page.getByRole('button',{name:'删除本机副本',exact:true}).click();
        await page.getByRole('button',{name:'确认永久删除本机副本'}).click();
        await page.locator('.m-sheet').waitFor({state:'hidden'});
        await page.getByRole('button',{name:'清空搜索'}).click();
        await page.getByRole('button',{name:'导入存档文件',exact:true}).click();
        await page.getByRole('button',{name:'查看 新旅程.sav'}).waitFor();
        await page.screenshot({path:new URL(`${name}-saves.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await noOverflow(page);
        await page.locator('.m-bottom-nav').getByRole('button',{name:'我的',exact:true}).click();
        await page.getByRole('button',{name:'注册账号',exact:true}).click();
        const sheet = page.locator('dialog.m-auth');
        await sheet.getByLabel('昵称',{exact:true}).fill('移动玩家');
        await sheet.getByLabel('邮箱地址',{exact:true}).fill('player@example.com');
        await sheet.getByLabel('设置密码',{exact:true}).fill('mobile test password');
        await sheet.getByLabel('确认密码',{exact:true}).fill('mobile test password');
        await sheet.getByRole('button',{name:'获取验证码'}).click();
        await sheet.getByRole('status').waitFor();
        await sheet.getByRole('textbox',{name:'邮箱验证码',exact:true}).fill('000000');
        await sheet.getByRole('checkbox').check();
        await sheet.getByRole('button',{name:'注册并登录'}).click();
        await sheet.getByRole('alert').waitFor();
        assert.match(await sheet.getByRole('alert').innerText(),/不正确/);
        await sheet.getByRole('textbox',{name:'邮箱验证码',exact:true}).fill('123456');
        await noOverflow(page);
        await page.screenshot({path:new URL(`${name}-register.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await sheet.getByRole('button',{name:'注册并登录'}).click();
        await page.locator('.m-account-card h2').filter({hasText:'移动玩家'}).waitFor();
        await page.locator('.m-bottom-nav').getByRole('button',{name:'模块',exact:true}).click();
        const modules = page.locator('.m-modules');
        await modules.getByText('旅程标准编辑器',{exact:true}).waitFor();
        assert.equal(await modules.getByText('PC 专用测试模块',{exact:true}).count(),0);
        assert.equal(await modules.getByRole('button',{name:'下载模块'}).count(),0);
        assert.match(await modules.locator('.m-module-note').innerText(),/原生模块已随应用内置/);
        assert.equal(await page.evaluate(() => window.mobileCalls.some(c => ['install-module','module-transfer','store'].includes(c[0]))),false);
        await page.screenshot({path:new URL(`${name}-modules.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await noOverflow(page);
        await modules.locator('.m-module-card').filter({hasText:'旅程标准编辑器'}).getByRole('button',{name:'选择存档'}).click();
        // Neither catalog scans nor session-list reconciliation should hold up
        // a ready editor. Keep both host calls blocked until its fields render.
        await page.evaluate(() => {window.blockMobileMetadata = true;});
        await page.locator('.m-module-backup').click();
        const editor = page.locator('.m-module-editor:not([hidden])');
        await editor.getByRole('spinbutton',{name:/金币/}).waitFor({timeout:3000});
        await page.locator('.m-sheet').waitFor({state:'hidden',timeout:1000});
        assert.equal(await page.evaluate(() => window.mobileMetadataWaiters.length > 0),true);
        await page.evaluate(() => window.releaseMobileMetadata());
        await editor.getByRole('spinbutton',{name:/金币/}).fill('123');
        await page.locator('.m-bottom-nav').getByRole('button',{name:'存档',exact:true}).click();
        await page.locator('.m-bottom-nav').getByRole('button',{name:'模块',exact:true}).click();
        assert.equal(await editor.getByRole('spinbutton',{name:/金币/}).inputValue(),'123');
        await editor.getByRole('button',{name:'选择分类',exact:true}).click();
        await editor.getByRole('button',{name:/装备分类/}).click();
        await editor.getByRole('textbox',{name:/装备名称/}).waitFor();
        await editor.getByRole('button',{name:'修改记录',exact:true}).click();
        await noOverflow(page);
        await page.screenshot({path:new URL(`${name}-editor.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await editor.getByRole('button',{name:'停止编辑器',exact:true}).click();
        await page.getByRole('alertdialog').getByRole('button',{name:'取消',exact:true}).click();
        await editor.getByRole('button',{name:/保存全部/}).click();
        await editor.getByRole('button',{name:'导出字段',exact:true}).click();
        assert.equal(await page.evaluate(() => window.mobileCalls.some(c => c[0] === 'export-values')),true);
        await editor.getByRole('button',{name:'停止编辑器',exact:true}).click();
        await editor.waitFor({state:'hidden'});
        for (const [moduleName, mode] of [['旅程表单模块','form'],['旅程网页模块','web']]) {
            const card = modules.locator('.m-module-card').filter({hasText:moduleName});
            await card.getByRole('button',{name:'选择存档'}).click();
            await page.locator('.m-module-backup').click();
            const dialog = page.locator('.module-browser-overlay:not([hidden])');
            await dialog.waitFor();
            if (mode === 'form') {await dialog.getByRole('spinbutton',{name:/金币/}).fill('321');await dialog.getByRole('button',{name:'保存修改',exact:true}).click();}
            else {assert.equal(await dialog.locator('iframe').getAttribute('sandbox'),'allow-scripts allow-same-origin allow-forms allow-downloads');await dialog.frameLocator('iframe').getByRole('heading',{name:'网页模块内容'}).waitFor();}
            await noOverflow(page);
            await dialog.getByRole('button',{name:'收起',exact:true}).click();
            await modules.getByRole('button',{name:new RegExp('继续编辑 · '+moduleName)}).click();
            await dialog.getByRole('button',{name:'停止模块',exact:true}).click();
            await dialog.waitFor({state:'hidden'});
        }
        await modules.locator('.m-module-card').filter({hasText:'旅程分页编辑器'}).getByRole('button',{name:'选择存档'}).click();
        await page.locator('.m-module-backup').click();
        await editor.locator('.paged-editor-row').waitFor();
        await editor.getByRole('button',{name:'选择分类',exact:true}).click();
        await editor.getByRole('button',{name:'属性分类',exact:true}).click();
        await editor.getByRole('button',{name:'修改记录',exact:true}).click();
        await noOverflow(page);
        await page.screenshot({path:new URL(`${name}-paged-editor.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await editor.getByRole('button',{name:'停止编辑器',exact:true}).click();
        await editor.waitFor({state:'hidden'});
        await page.locator('.m-bottom-nav').getByRole('button',{name:'我的',exact:true}).click();
        await page.getByRole('button',{name:'退出登录',exact:true}).click();
        await page.getByRole('button',{name:'确认退出',exact:true}).click();
        await page.getByRole('button',{name:'邮箱登录',exact:true}).click();
        await sheet.getByLabel('邮箱地址',{exact:true}).fill('player@example.com');
        await sheet.getByLabel('密码',{exact:true}).fill('incorrect password');
        await sheet.getByRole('button',{name:'登录',exact:true}).click();
        await sheet.getByRole('alert').waitFor();
        await sheet.getByRole('button',{name:'忘记密码',exact:true}).click();
        await sheet.getByLabel('设置密码',{exact:true}).fill('mobile new password');
        await sheet.getByLabel('确认密码',{exact:true}).fill('mobile new password');
        await sheet.getByRole('button',{name:'获取验证码'}).click();
        await sheet.getByRole('textbox',{name:'邮箱验证码',exact:true}).fill('123456');
        await sheet.getByRole('button',{name:'确认设置密码',exact:true}).click();
        await sheet.getByText('密码设置成功，请使用新密码登录。',{exact:true}).waitFor();
        assert.equal(await sheet.getByLabel('密码',{exact:true}).inputValue(),'');
        await sheet.getByLabel('密码',{exact:true}).fill('mobile new password');
        await sheet.getByRole('button',{name:'登录',exact:true}).click();
        await page.locator('.m-account-card h2').filter({hasText:'移动玩家'}).waitFor();
        await page.getByRole('button',{name:'退出登录',exact:true}).click();
        await page.getByRole('button',{name:'确认退出',exact:true}).click();
        await page.getByRole('button',{name:'邮箱登录',exact:true}).click();
        await sheet.getByRole('button',{name:'验证码登录',exact:true}).click();
        assert.equal(await sheet.locator('input[type=password]').count(),0);
        await sheet.getByLabel('邮箱地址',{exact:true}).fill('player@example.com');
        await sheet.getByRole('button',{name:'获取验证码',exact:true}).click();
        await sheet.getByRole('textbox',{name:'邮箱验证码',exact:true}).fill('123456');
        await sheet.getByRole('button',{name:'登录',exact:true}).click();
        await page.locator('.m-account-card h2').filter({hasText:'移动玩家'}).waitFor();
        assert.equal(await page.evaluate(()=>window.mobileCalls.some(c=>c[0]==='code'&&c[2]==='login')),true);
        await page.getByRole('button',{name:'深色',exact:true}).click();
        await page.emulateMedia({colorScheme:'dark'});
        await page.emulateMedia({colorScheme:'light'});
        assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');
        await page.screenshot({path:new URL(`${name}-account-dark.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});
        await page.getByRole('button',{name:'注销账号',exact:true}).click();
        await sheet.getByRole('button',{name:'获取验证码'}).click();
        await sheet.getByRole('status').waitFor();
        await sheet.getByRole('textbox',{name:'邮箱验证码',exact:true}).fill('123456');
        await sheet.getByRole('checkbox').check();
        await sheet.getByRole('button',{name:'永久删除账号',exact:true}).click();
        await page.getByRole('button',{name:'邮箱登录',exact:true}).waitFor();
        assert.equal(await page.evaluate(() => window.mobileCalls.some(c => c[0] === 'delete-account')),true);
        await page.locator('.m-bottom-nav').getByRole('button',{name:'设备',exact:true}).click();
        await page.getByRole('button',{name:'开始搜索主机'}).click();
        await page.getByText('PlayStation 5 测试主机',{exact:true}).first().waitFor();
        await noOverflow(page);
        assert.doesNotMatch(await page.locator('body').innerText(),/杂鱼|PC 存档|模块商店/);
        assert.deepEqual(errors,[]);
        console.log(`${name}: navigation, file import/export/delete, email registration, validation, account deletion, theme and layout passed`);
        await page.close();
        } catch(e) {await page.screenshot({path:new URL(`${name}-failure.png`,output).pathname.replace(/^\/(.:\/)/,'$1')});await writeFile(new URL(`${name}-failure.html`,output),await page.content());throw e;}
    }
    const page = await browser.newPage({viewport:{width:390,height:844},userAgent:'iPhone',hasTouch:true});
    await page.route('**/src/api.ts', async route => {const response = await route.fetch();await route.fulfill({response,body:(await response.text())+'\n;('+fixture.toString()+')(backend,allowModuleStop);'});});
    await page.goto(origin+'/?welcome');
    await page.getByRole('button',{name:'同意并开始使用'}).click();
    await page.locator('.m-bottom-nav').waitFor();
    console.log('mobile onboarding passed');
    await page.close();
} finally {await browser?.close(); await server.close();}

async function noOverflow(page) {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),true,'page horizontal overflow');
    assert.equal(await page.locator('.m-main').evaluate(el => el.scrollWidth <= el.clientWidth + 1),true,'main horizontal overflow');
    const sheet = page.locator('.m-sheet[open]');
    if (await sheet.count()) assert.equal(await sheet.evaluate(el => el.scrollWidth <= el.clientWidth + 1),true,'sheet horizontal overflow');
}

function androidName(name) {return name === 'android' || name === 'landscape';}

function fixture(backend, allowStop) {
    let accepted = !location.search.includes('welcome');
    let status = {signedIn:false,user:null,permissions:[],waiting:false};
    let accountPassword = '';
    let docs = [{id:'a'.repeat(32),name:'黄昏之旅.zip',size:524288,createdAt:1798140000},{id:'b'.repeat(32),name:'冒险记录.sav',size:32768,createdAt:1798130000}];
    window.mobileCalls = [];
    window.blockMobileMetadata = false;
    window.mobileMetadataWaiters = [];
    window.releaseMobileMetadata = () => {
        window.blockMobileMetadata = false;
        window.mobileMetadataWaiters.splice(0).forEach(resolve => resolve());
    };
    const waitMetadata = () => window.blockMobileMetadata
        ? new Promise(resolve => window.mobileMetadataWaiters.push(resolve)) : Promise.resolve();
    const android = /Android/i.test(navigator.userAgent);
    const module = (id,name,ui='editor') => ({id,name,ui,kind:'external',version:'1.0.0',compatible:true,platforms:['ps5'],titleIds:['PPSA00001'],workspaceMode:'required',authors:[],status:'stopped',running:false});
    const all = [module('standard','旅程标准编辑器'),module('paged','旅程分页编辑器'),module('form','旅程表单模块','form'),module('web','旅程网页模块','web'),{...module('pc','PC 专用测试模块'),platforms:['pc']}];
    let installed = [...all];
    let presentations = [];
    let transfer = {id:'',kind:'',state:'idle',bytesDone:0,bytesTotal:0};
    let values = {coins:10,gear:'旅行剑'};
    const state = {revision:'1',dirty:false,changeCount:0,undoCount:0,redoCount:0};
    const doc = id => ({schemaVersion:id==='paged'?2:1,title:'旅程存档',values:{...values},fields:id==='form'?[{id:'coins',label:'金币',type:'integer'}]:[],state:{...state},categories:[{id:'stats',name:'属性分类',fields:[{id:'coins',label:'金币',type:'integer',min:0,max:99999}]},{id:'gear',name:'装备分类',fields:[{id:'gear',label:'装备名称',type:'text'}]}]});
    Object.assign(backend,{
        agreementAccepted:async()=>accepted, acceptAgreement:async()=>{accepted=true;},
        appInfo:async()=>({product:'xcsave',version:'1.0.58',build:'11509'}),
        accountStatus:async()=>status, accountRefresh:async()=>status,
        mobileDocuments:async()=>[...docs],
        importMobileDocument:async()=>{const doc={id:'c'.repeat(32),name:'新旅程.sav',size:64000,createdAt:1798150000};docs.push(doc);return doc;},
        exportMobileDocument:async id=>{window.mobileCalls.push(['export',id]);return true;},
        removeMobileDocument:async id=>{docs=docs.filter(d=>d.id!==id);window.mobileCalls.push(['remove',id]);},
        ps5Backups:async()=>[{id:'console-backup',platform:'ps5',titleName:'远山之间',titleId:'PPSA00001',createdAt:1798120000,size:1048576,slots:[],workspacePath:'fixture',hasWorkspace:true}, {id:'pc-only',platform:'pc',titleName:'PC 存档',slots:[]}],
        ps5RawWorkspace:async()=>({id:'work',titles:[{titleId:'PPSA00001'}]}),
        moduleCatalog:async()=>{window.mobileCalls.push(['catalog']);await waitMetadata();return installed.map(m=>({...m,running:presentations.some(s=>s.id===m.id)}));},
        availableModules:async()=>all.map(m=>({...m,release:{version:'1.0.0',size:1000},installedVersion:installed.find(x=>x.id===m.id)?.version})),
        moduleTransferStatus:async()=>{window.mobileCalls.push(['module-transfer']);return transfer;},
        startModuleInstall:async(id,version)=>{window.mobileCalls.push(['install-module',id,version]);installed.push(all.find(m=>m.id===id));transfer={id:'transfer-'+id,kind:'module',moduleId:id,state:'complete',bytesDone:1000,bytesTotal:1000};return transfer;},
        moduleUIPresentations:async()=>{const snapshot=[...presentations];await waitMetadata();return snapshot;},
        launchExternalModule:async(id,workspaceId)=>{const m=installed.find(m=>m.id===id);const s={id,sessionId:'session-'+id,name:m.name,mode:m.ui,workspaceId,url:'http://localhost:32119/module/'};presentations=[...presentations.filter(p=>p.id!==id),s];setTimeout(()=>window._wails.dispatchWailsEvent({name:'module-ui:open',data:s}),0);return {...m,running:true};},
        stopExternalModule:async id=>{if(!await allowStop(id))return false;presentations=presentations.filter(p=>p.id!==id);window._wails.dispatchWailsEvent({name:'module-ui:closed',data:{id,sessionId:'session-'+id}});return true;},
        moduleForm:async id=>doc(id),
        saveModuleForm:async(id,session,next)=>{values={...next};window.mobileCalls.push(['save-values',id]);return doc(id);},
        exportModuleValues:async id=>{window.mobileCalls.push(['export-values',id]);return true;},
        moduleEditorPage:async(id,session,q)=>({categoryId:q.categoryId,offset:q.offset,limit:q.limit,total:1,rows:[{id:'row',title:'当前角色属性',actions:[]}],actions:[],state:{...state}}),
        ps5StorageSettings:async()=>({backupRoot:'fixture',diskTotal:0,diskFree:0}),
        ps5TransferStatus:async()=>({state:'idle'}),
        accountEmailCode:async(email,purpose)=>{window.mobileCalls.push(['code',email,purpose]);return {challengeId:'d'.repeat(43),expiresAt:Date.now()/1000+600,retryAfter:1};},
        accountEmailVerify:async(challenge,code,purpose,name,acceptedTerms)=>{
            if(code!=='123456')throw new Error('验证码不正确，请重试');
            if(purpose==='register'&&!acceptedTerms)throw new Error('请同意条款');
            status={signedIn:true,user:{id:'10000001',name:name||'移动玩家',email:'player@example.com'},permissions:[],waiting:false};return status;
        },
        accountPasswordRegister:async(challenge,code,name,password,accepted)=>{const next=await backend.accountEmailVerify(challenge,code,'register',name,accepted);accountPassword=password;window.mobileCalls.push(['password-register']);return next;},
        accountPasswordLogin:async(email,password)=>{if(password!==accountPassword)throw Error('邮箱或密码不正确');window.mobileCalls.push(['password-login']);status={signedIn:true,user:{id:'10000001',name:'移动玩家',email},permissions:[],waiting:false};return status;},
        accountPasswordReset:async(challenge,code,password)=>{if(code!=='123456')throw Error('验证码不正确');accountPassword=password;window.mobileCalls.push(['password-reset']);},
        accountDelete:async(challenge,code)=>{window.mobileCalls.push(['delete-account',challenge,code]);status={signedIn:false,user:null,permissions:[],waiting:false};return status;},
        accountLogout:async()=>{status={signedIn:false,permissions:[],waiting:false};return status;},
        discoverPS5:async()=>[{host:'192.168.1.50',name:'PlayStation 5 测试主机',hostId:'test-console',firmware:'10.00',type:'PS5'}],
        ps5PairingStatus:async()=>({state:'idle'}), garlicStatus:async()=>({signedIn:false,provider:'garlic'}),
        reportClientEvent:async()=>{},
    });
}

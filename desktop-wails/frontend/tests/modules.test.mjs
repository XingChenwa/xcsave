import {after, before, test} from 'node:test';
import assert from 'node:assert/strict';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {createServer} from 'vite';
import vue from '@vitejs/plugin-vue';
import {createSSRApp} from 'vue';
import {renderToString} from 'vue/server-renderer';

// These fixtures exercise Windows desktop workflows; pc-platform.test.mjs covers macOS availability.
const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
let server;
let installed;
let GameLibraryPage;
let WorkbenchPage;
let contexts;
let ContentArtwork;
let ArtworkCatalogContext;
let ModuleTransferProvider;
let AppUpdateCard;
let ModuleWebFrame;
let ModuleFormFields;
let ModuleUIHost;
let ModuleWorkspaceTabs;
let state;
let dialogs;
let StandardEditor;
let ModuleGuideDialog;
const noop = () => {};
const moduleInfo = (id, platforms, extra = {}) => ({
    id, name: id, shortName: id, kind: 'external', compatible: true,
    version: '1.0.0', platforms, categoryCount: 0, saveExtensions: [],
    status: 'stopped', running: false, ...extra,
});
const libraryProps = {
    loading: false, catalogError: '', onRefresh: noop, onOpenDocs: noop, onOpenDevices: noop,
    opened: null, activeGameId: '', bridged: true, busyOpen: false, recent: [],
    onPlatformChange: noop, onOpen: noop, onOpenEditor: noop, onOpenWorkspace: noop,
    onNotice: noop, onLaunchExternalModule: noop, onStopExternalModule: noop,
};

before(async () => {
    Object.defineProperty(globalThis, 'navigator', {configurable:true, value:{platform:'Win32',userAgent:'Windows NT',maxTouchPoints:0}});
    server = await createServer({configFile: false, plugins:[vue()], server: {middlewareMode: true,hmr:false},
        optimizeDeps:{noDiscovery:true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    installed = await server.ssrLoadModule('/src/game-modules/installed.ts');
    const {GameLibraryPage:Library} = await server.ssrLoadModule('/src/features/game-library/GameLibraryPage.tsx');
    const {useGameLibrary}=await server.ssrLoadModule('/src/features/game-library/useGameLibrary.ts');
    GameLibraryPage=props=>h(Library,{...props,library:useGameLibrary(props,'test',false)});
    ({default:WorkbenchPage} = await server.ssrLoadModule('/src/features/workbench/Workbench.vue'));
    contexts = await server.ssrLoadModule('/src/hooks/hostState.ts');
    ({ContentArtwork, ArtworkCatalogContext} = await server.ssrLoadModule('/src/components/ContentArtwork.tsx'));
    ({ModuleTransferProvider} = await server.ssrLoadModule('/src/features/module-store/ModuleTransferProvider.tsx'));
    ({AppUpdateCard} = await server.ssrLoadModule('/src/features/module-store/AppUpdateCard.tsx'));
    ({ModuleWebFrame, ModuleFormFields, ModuleUIHost, ModuleWorkspaceTabs} = await server.ssrLoadModule('/src/features/module-ui/ModuleUIHost.tsx'));
    state = await server.ssrLoadModule('/src/features/module-ui/sessionState.ts');
    dialogs = await server.ssrLoadModule('/src/lib/desktopDialogs.ts');
    ({default:StandardEditor} = await server.ssrLoadModule('/src/features/module-ui/StandardEditor.tsx'));
    ({ModuleGuideDialog} = await server.ssrLoadModule('/src/components/ModuleGuideDialog.tsx'));
});
after(async () => { await server?.close(); if(originalNavigator)Object.defineProperty(globalThis,'navigator',originalNavigator);else delete globalThis.navigator; });

test('offline developer guide includes all UI modes, examples and publication steps', () => {
    const html = renderToStaticMarkup(h(ModuleGuideDialog, {open:true, bridged:true,onNotice:noop,onClose:noop}));
    for (const text of ['标准编辑器','内置表单','内嵌网页','制作第一个包','数据接口','提交和验收','用 AI 迁移</button>','portable-note',
        'minHostVersion','SHA-256','Android','<table>']) assert.ok(html.includes(text),text);
});

test('standard editor shows slot navigation, scoped presets and changes across slots', () => {
    const categories = ['A','B'].map(id => ({
        id, slot:'存档 '+id, name:'资料 '+id, group:'角色',
        fields:[{id,label:'名字 '+id,type:'text'}], actions:[{label:'恢复预设',set:{[id]:'Test'}}],
    }));
    const props = {presentation:{mode:'editor'}, document:{categories,title:'双槽示例'},
        values:{A:'初始',B:'新值'},baseline:{A:'初始',B:'旧值'},saving:false};
    const html = renderToStaticMarkup(h(StandardEditor,props));
    for (const text of ['双槽示例','筛选分类','存档 A','存档 B','保存全部 (1)','旧值 → 新值','恢复预设','导出字段','撤销','重做']) assert.ok(html.includes(text),text);
    assert.doesNotMatch(html,/传回 PS5|<iframe/);
    const workspace=renderToStaticMarkup(h(StandardEditor,{...props,presentation:{mode:'editor',workspaceId:'ws'}}));
    assert.match(workspace,/保存并传回 PS5/);
});

test('web editor stays in a sandboxed frame without popups or top-level navigation', () => {
    const frame = url => renderToStaticMarkup(h(ModuleWebFrame, {presentation: {name: 'Demo', url}}));
    const html = frame('http://127.0.0.1:4242/editor');
    assert.match(html, /<iframe .*sandbox="[^"]*allow-scripts/);
    assert.match(html, /referrerPolicy="no-referrer"/i);
    assert.doesNotMatch(html, /allow-popups|allow-top-navigation|<a /);
    for (const url of ['file:///test', 'javascript:alert(1)', 'https://']) assert.doesNotMatch(frame(url), /iframe/);
});

test('module workspace uses session routes and remains in the application content', async () => {
    const {routeToHash, parseRouteHash, railForRoute, gameIdForRoute} = await server.ssrLoadModule('/src/lib/routes.ts');
    const route = {name:'module-editor', moduleId:'author/editor name', sessionId:'session:?/one'};
    assert.deepEqual(parseRouteHash(routeToHash(route)), route);
    assert.equal(railForRoute(route), 'library');
    assert.equal(gameIdForRoute(route), null);
    for (const hash of ['#/modules/one/editor', '#/modules/one/two/editor/extra', '#/modules/%broken/session/editor'])
        assert.deepEqual(parseRouteHash(hash), {name:'workbench'});
    const session = {id:route.moduleId,sessionId:route.sessionId,name:'示例编辑器',mode:'editor'};
    const web = {id:'web',sessionId:'web-session',name:'网页模块',mode:'web',url:'http://127.0.0.1:4242/'};
    const props = {sessions:[session], route, loading:false, loadError:'', onBack:noop, onChanged:async()=>{}};
    const html = renderToStaticMarkup(h(ModuleUIHost, props));
    assert.match(html, /class="module-workspace"/);
    assert.match(html, /停止编辑器/);
    assert.doesNotMatch(html, /<iframe/);
    const away = renderToStaticMarkup(h(ModuleUIHost,{...props,route:{name:'settings'}}));
    assert.match(away, /<section hidden="" class="module-workspace"/);
    const browser=renderToStaticMarkup(h(ModuleUIHost,{...props,sessions:[session,web],browserSession:JSON.stringify([web.id,web.sessionId]),onBrowserClose:noop}));
    assert.match(browser, /module-web-frame/);
    assert.match(browser, /内置浏览器/);
    assert.match(browser, /aria-modal="true"/);
    const collapsed=renderToStaticMarkup(h(ModuleUIHost,{...props,sessions:[session,web],browserSession:'',onBrowserClose:noop}));
    assert.match(collapsed, /module-browser-overlay" hidden/);
    assert.match(collapsed, /module-web-frame/); // Collapsing preserves its document.
    const ended = renderToStaticMarkup(h(ModuleUIHost,{...props,sessions:[]}));
    assert.match(ended, /当前编辑会话已结束/);
    assert.doesNotMatch(ended, /<iframe/);
    const tabs = renderToStaticMarkup(h(ModuleWorkspaceTabs,{sessions:[session,web],route,onOpen:noop}));
    assert.match(tabs, /aria-pressed="true"/);
    assert.match(tabs, /正在编辑/);
    assert.doesNotMatch(tabs,/网页模块/);
});

test('replacement preview blocks a JSAV payload into an ASAV target and explains cross-file imports', async () => {
    const {replacementEncodingProblem, differentReplacementName} = await server.ssrLoadModule('/src/lib/saveReplacement.ts');
    const source = {encodings:{SARC0012:'JSAV'}};
    const target = {file:'memory.dat',encoding:'ASAV'};
    assert.match(replacementEncodingProblem(source, 'SARC0012', target), /SARC0012 是 JSAV.*memory.dat 需要 ASAV/);
    assert.match(replacementEncodingProblem(source, 'SARC0012', target), /支持该游戏的模块/);
    assert.equal(replacementEncodingProblem(source, 'SARC0012', {...target,encoding:'JSAV'}), '');
    assert.equal(replacementEncodingProblem(source, 'SARC0012', {file:'other.dat'}), '');
    assert.match(replacementEncodingProblem({encodings:null}, 'SARC0012', target), /未识别格式/);
    assert.equal(differentReplacementName('folder/SARC0012','save/memory.dat'),true);
    assert.equal(differentReplacementName('folder/SARC0012','save/sarc0012'),false);
});

test('format conversion is available only for a matching supported target template and requires selection', async () => {
    const {canConvertReplacement,replacementEncodingProblem}=await server.ssrLoadModule('/src/lib/saveReplacement.ts');
    const source={titleId:'PPSA01547',encodings:{SARC0012:'JSAV'}};
    const target={titleId:'PPSA01547',file:'memory.dat',encoding:'ASAV',conversionFormat:'ASAV'};
    assert.equal(canConvertReplacement(source,'SARC0012',target),true);
    assert.notEqual(replacementEncodingProblem(source,'SARC0012',target),'');
    assert.equal(replacementEncodingProblem(source,'SARC0012',target,true),'');
    assert.equal(canConvertReplacement(source,'SARC0012',{...target,conversionFormat:undefined}),false);
    assert.equal(canConvertReplacement(source,'SARC0012',{...target,titleId:'OTHER'}),false);
    assert.equal(canConvertReplacement({...source,titleId:'PPSA38500'},'SARC0012',target),false);
    assert.equal(canConvertReplacement({...source,titleId:'PPSA38500'},'SARC0012',target,true),true);
    assert.equal(canConvertReplacement({...source,encodings:{Player:'ASAV'}},'Player',target),false);
    const oldCopy={...target,encoding:'JSAV'};
    assert.notEqual(replacementEncodingProblem(source,'SARC0012',oldCopy),'');
    assert.equal(replacementEncodingProblem(source,'SARC0012',oldCopy,true),'');
});

test('form controls use typed values, unique labels, read-only and range constraints', () => {
    const fields = [
        {id:'name',label:'名字',type:'text',readOnly:true},
        {id:'level',label:'等级',type:'integer',required:true,min:1,max:10},
        {id:'gain',label:'倍数',type:'number'},
        {id:'on',label:'启用',type:'boolean'},
        {id:'mode',label:'模式',type:'select',options:[{label:'普通',value:'normal'}]},
    ];
    const props = {fields, values:{name:'<script>',level:4,gain:1.5,on:true,mode:'normal'}, onChange:noop};
    const html = renderToStaticMarkup(h('div',null,h(ModuleFormFields,props),h(ModuleFormFields,props)));
    assert.equal(new Set([...html.matchAll(/ id="([^"]+)"/g)].map(match=>match[1])).size,10);
    assert.match(html, /readOnly=""[^>]*&lt;script&gt;/i);
    assert.match(html, /required="" min="1" max="10" step="1"/);
    assert.match(html, /step="any" value="1.5"/);
    assert.match(html, /type="checkbox" checked=""/);
    assert.match(html, /value="normal" role="combobox"[^>]*aria-label="模式"/);
    assert.match(html, />普通<\/span>/);
    assert.doesNotMatch(html, /<select\b/);
    assert.doesNotMatch(html, /<iframe|<script>/);
});

test('a saving form blocks stop from any entry point only for its own module', async () => {
    state.formSessions.set('demo:session', {dirty:true, saving:true});
    try {
        assert.equal(await state.allowModuleStop('other'), true);
        await assert.rejects(state.allowModuleStop('demo'), /正在保存表单/);
    } finally { state.formSessions.clear(); }
});

test('desktop confirmation queues, cancellation and abort keep every decision separate', async () => {
    try {
        const first=dialogs.confirmAction({title:'first',message:'first message'});
        assert.equal(dialogs.confirmAction({title:'first',message:'first message'}),first);
        const second=dialogs.confirmAction({title:'second',message:'second message'});
        const id=dialogs.getDesktopDialog().id;
        dialogs.finishDesktopDialog(id,false);
        assert.equal(await first,false);
        assert.equal(dialogs.getDesktopDialog().title,'second');
        dialogs.finishDesktopDialog(id,true);
        assert.equal(dialogs.getDesktopDialog().title,'second');
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,true);
        assert.equal(await second,true);
        const controller=new AbortController();
        const aborted=dialogs.confirmAction({title:'aborted',message:'cancel on owner change',signal:controller.signal});
        controller.abort();assert.equal(await aborted,false);assert.equal(dialogs.getDesktopDialog(),null);
        const pending=dialogs.confirmAction({title:'shutdown',message:'no implicit approval'});
        dialogs.cancelDesktopDialogs();assert.equal(await pending,false);
    } finally {dialogs.cancelDesktopDialogs();}
});

test('dirty module actions wait for consent and recheck all sessions for concurrent saves', async () => {
    state.formSessions.set('demo:dirty',{dirty:true,saving:false});
    state.formSessions.set('demo:saving',{dirty:false,saving:true});
    try {
        await assert.rejects(state.allowModuleStop('demo'),/正在保存表单/);
        assert.equal(dialogs.getDesktopDialog(),null);
        state.formSessions.delete('demo:saving');
        const refused=state.allowModuleStop('demo');
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,false);
        assert.equal(await refused,false);
        const accepted=state.allowModuleStop('demo');
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,true);
        assert.equal(await accepted,true);
        const savingDuringPrompt=state.allowModuleStop('demo');
        state.formSessions.set('demo:saving',{dirty:false,saving:true});
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,true);
        await assert.rejects(savingDuringPrompt,/正在保存表单/);
        assert.equal(await state.allowModuleExit(),false);
        assert.equal(dialogs.getDesktopDialog().title,'模块正在保存');
    } finally {state.formSessions.clear();dialogs.cancelDesktopDialogs();}
});

test('platform counts include external editors and exclude incompatible packages', () => {
    const catalog = [
        moduleInfo('PS5 editor', ['ps5']), moduleInfo('Multi editor', ['ps5', 'pc']),
        moduleInfo('Xbox editor', ['xbox']), moduleInfo('Future editor', ['pc'], {compatible: false}),
    ];
    assert.equal(installed.installedCount(catalog), 3);
    assert.equal(installed.installedCount(catalog, 'ps5'), 2);
    assert.equal(installed.installedCount(catalog, 'pc'), 1);
    assert.equal(installed.supportsLocalEditor(catalog), false);
    assert.equal(installed.supportsLocalEditor([...catalog, moduleInfo('Built in', ['pc'], {kind: 'builtin'})]), true);
});

test('an external-only PS5 library renders its editor without an empty state or Xbox editors', () => {
    const catalog = [moduleInfo('PS5 Workshop', ['ps5']), moduleInfo('Xbox Garage', ['xbox'])];
    const html = renderToStaticMarkup(h(GameLibraryPage, {...libraryProps, catalog, platform: 'ps5'}));
    assert.match(html, /PS5 Workshop/);
    assert.doesNotMatch(html, /Xbox Garage/);
    assert.doesNotMatch(html, /还没有安装/);
    assert.match(html, /1 个可用/);
});

test('incompatible editors remain visible with diagnostics and a disabled launch action', () => {
    const catalog = [moduleInfo('Future editor', ['pc'], {compatible: false, status: 'incompatible', error: '需要宿主 999.0.0'})];
    const html = renderToStaticMarkup(h(GameLibraryPage, {...libraryProps, catalog, platform: 'pc'}));
    assert.match(html, /Future editor/);
    assert.match(html, /需要宿主 999.0.0/);
    assert.match(html, /disabled=""[^>]*>.*?启动编辑器/s);
    assert.match(html, /0 个可用/);
});

test('the workbench uses installed external editors and starts with the PS5 backup workflow', async () => {
    const props = {
        catalog: [moduleInfo('PS5 Workshop', ['ps5'])], bridged: true, busyOpen: false,
        opened: null, activeGameId: '', recent: [], onLaunchModule: noop, onOpenDocs: noop,
        onOpen: noop, onOpenGame: noop, onOpenRecent: noop, onOpenBackup: noop, onContinue: noop,
        onOpenWorkspace: noop, onOpenLibrary: noop, onOpenSaves: noop, onOpenDevices: noop,
    };
    const model = {...props, backups:[], settings:null, loading:false, error:'', refresh:noop,
        icons:{}, language:'zh-CN', status:null, onOpenPC:noop, onOpenStore:noop, onOpenSettings:noop};
    const render = extra => renderToString(createSSRApp(WorkbenchPage, {model:{...model,...extra}}));
    const html = await render({});
    assert.match(html, /PS5 Workshop/);
    assert.match(html, /从这里开始管理存档/);
    assert.match(html, /PC 存档/);
    assert.match(html, /官方 QQ 群/);
    assert.match(await render({error:'读取错误'}), /读取错误/);
    assert.match(await render({loading:true}), /正在读取备份/);
    assert.doesNotMatch(html, /开始编辑 未安装模块/);
    assert.match(html, /连接 PS5/);
    assert.doesNotMatch(html, /<img/);
});

test('unknown saves render semantic artwork and known Title IDs use the module artwork', () => {
    const fallback = renderToStaticMarkup(h(ContentArtwork, {kind: 'save'}));
    assert.match(fallback, /data-kind="save"/);
    assert.match(fallback, /<svg/);
    assert.doesNotMatch(fallback, /<img/);
    const known = renderToStaticMarkup(h(ArtworkCatalogContext.Provider, {
        value: [moduleInfo('editor', ['ps5'], {titleIds: ['PPSA12345'], coverDataUrl: '/custom-game-cover.png'})],
    }, h(ContentArtwork, {titleId: 'ppsa12345'})));
    assert.match(known, /src="\/custom-game-cover.png"/);
});

test('a title-bound external editor picks only matching imports, and can reopen a legacy path', async () => {
    const {backupByPath, backupsForModule, needsBackupPicker} = await server.ssrLoadModule('/src/game-modules/workspaces.ts');
    const {ModuleBackupPicker} = await server.ssrLoadModule('/src/components/ModuleBackupPicker.tsx');
    const module = moduleInfo('community', ['ps5'], {titleIds: ['PPSA00001'], ui: 'web'});
    const row = {id: 'old', gameId: 'retired', titleId: 'ppsa00001', titleName: '海岸赛车', hasImported: true,
        importedPath: 'C:/save/old/local/imported.zip', createdAt: 1700000000, ownerName: '甲', size: 1024};
    const rows = [row, {...row, id: 'wrong', titleId: 'PPSA00002', ownerName: '乙'},
        {...row, id: 'encrypted', hasImported: false, ownerName: '丙'}, {...row, id: 'new', hasWorkspace: true}];
    assert.equal(backupByPath(rows, String.raw`c:\save\old\local\imported.zip`), row);
    assert.ok(needsBackupPicker(module));
    assert.ok(!needsBackupPicker({...module, running: true}));
    assert.ok(!needsBackupPicker({...module, ui: 'none'}));
    assert.deepEqual(backupsForModule(module, rows).map(b => b.id), ['old', 'new']);
    const html = renderToStaticMarkup(h(ModuleBackupPicker, {module, backups: rows}));
    assert.match(html, /打开副本/);
    assert.match(html, /继续编辑/);
    assert.doesNotMatch(html, /乙|丙/);
});

test('saves without artwork use title initials for Chinese and English titles', () => {
    for (const [title, initials] of [['星海漫游', '星海'], ['Grand City Tour', 'GCT']]) {
        const tile = renderToStaticMarkup(h(ContentArtwork, {kind: 'save', title}));
        assert.match(tile, /class="save-initials"/);
        assert.ok(tile.includes(initials));
        assert.doesNotMatch(tile, /<img/);
    }
});

test('installed cards display multiple authors and the implementation language', () => {
    const catalog = [moduleInfo('Workshop', ['pc'], {authors: [{name: 'Alice'}, {name: '李明'}], language: 'Rust'})];
    const html = renderToStaticMarkup(h(GameLibraryPage, {...libraryProps, catalog, platform: 'pc'}));
    assert.match(html, /作者：Alice、李明/);
    assert.match(html, /Rust/);
});

test('store and software update entry points explain the real installation flow', () => {
    const wrap = (child) => h(ModuleTransferProvider, {enabled: false, onModuleInstalled: async () => {}}, child);
    const store = renderToStaticMarkup(wrap(h(GameLibraryPage, {...libraryProps, view: 'store', catalog: [], platform: 'all'})));
    assert.match(store, /发现与下载/);
    assert.match(store, /模块服务地址/);
    assert.doesNotMatch(store, /保存并连接/);
    assert.match(store, /readOnly/i);
    assert.match(store, /发现编辑器/);
    assert.match(store, /搜索名称、作者或游戏 ID/);
    const updates = renderToStaticMarkup(wrap(h(AppUpdateCard, {bridged: true, currentVersion: '0.7.8-desktop-beta.22'})));
    assert.match(updates, /检查更新/);
    assert.match(updates, /0.7.8-desktop-beta.22/);
    assert.match(updates, /由你决定何时安装/);
});

test('the first-run disclaimer is complete and badges render as labelled pills', async () => {
    const {disclaimer, disclaimerTitle} = await server.ssrLoadModule('/src/features/desktop/disclaimer.ts');
    const {officialGroup, website, apiBase} = await server.ssrLoadModule('/src/lib/links.ts');
    const {ProfileBadges} = await server.ssrLoadModule('/src/components/ProfileBadges.tsx');
    assert.equal(disclaimerTitle, '免责声明——使用请自行承担风险');
    assert.equal(disclaimer.length, 7);
    assert.match(disclaimer[0], /^xcsave 是免费提供的第三方社区项目/);
    assert.match(disclaimer[6], /请不要使用本软件修改或转移存档。$/);
    assert.equal(officialGroup, 'https://qm.qq.com/q/nJ9rKw3tcW');
    assert.equal(website, 'https://xcsave.fun');
    assert.equal(apiBase, 'https://api.xcsave.fun/v2');
    const badges = renderToStaticMarkup(h(ProfileBadges, {badges: [{id: 'official', label: '官方认证', color: 'blue'}, {id: 'x', label: '新认证', color: 'unknown'}]}));
    assert.match(badges, /profile-badge blue"><svg[^]*官方认证/);
    assert.equal(badges.match(/profile-badge blue/g).length, 2);
    assert.doesNotMatch(badges, /✓/);
});

test('desktop login uses the system browser without a manual pairing code', async () => {
    const {LoginPage} = await server.ssrLoadModule('/src/pages/LoginPage.tsx');
    const props = {starting: false, onLogin: noop, onCancelLogin: noop};
    const page = (waiting) => renderToStaticMarkup(h(LoginPage, {...props, waiting}));
    assert.match(page(true), /自动返回客户端/);
    assert.doesNotMatch(page(true), /配对码/);
    assert.match(page(false), /使用杂鱼账号登录/);
    assert.match(page(false), /账号 ID 和邮箱/);
    assert.match(page(false), /暂不登录/);
});

test('account, community and updates have stable routes and visible desktop actions', async () => {
    const {routeToHash, parseRouteHash} = await server.ssrLoadModule('/src/lib/routes.ts');
    const {AccountCenter, UpdatesPage} = await server.ssrLoadModule('/src/pages/AccountCenter.tsx');
    const {SaveDialog} = await server.ssrLoadModule('/src/pages/SaveCommunity.tsx');
    for (const name of ['community', 'account', 'updates']) {
        assert.deepEqual(parseRouteHash(routeToHash({name})), {name});
    }
    const render = child => renderToStaticMarkup(h(ModuleTransferProvider, {enabled:false}, child));
    const guest = render(h(AccountCenter, {bridged:true,status:{signedIn:false}}));
    assert.match(guest, /登录 xcsave/);
    assert.doesNotMatch(guest, /我的分享|退出登录/);
    assert.match(guest, /软件更新/);
    const account = render(h(AccountCenter, {status:{user:{id:'123', name:'Player', email:'a@example.test'}}}));
    assert.match(account, /我的分享/);
    assert.match(account, /退出登录/);
    assert.match(account, /a@example.test/);
    assert.match(account, /ID<b>123<\/b>/);
    assert.doesNotMatch(account, /xcsave ID/);
    assert.match(render(h(UpdatesPage, {bridged:true,meta:{version:'test', build:'4217'}})), /检查更新/);
    const submit = render(h(SaveDialog, {flow:{mode:'publish'},backups:[]}));
    assert.match(submit, /选择 ZIP/);
    assert.match(submit, /选择文件夹/);
    assert.match(submit, /param.sfo/);
    assert.match(submit, /disabled=""[^>]*>提交分享/);
    assert.match(submit, /提交成功后即可公开下载/);
    assert.doesNotMatch(submit, /待审核|提交审核|审核通过后/);
});

test('PC save route keeps module selection and does not mix PC slots with PS5 workspaces',async()=>{
    const {routeToHash,parseRouteHash,railForRoute}=await server.ssrLoadModule('/src/lib/routes.ts');
    const {supportsPCSave,needsBackupPicker,matchesTitle}=await server.ssrLoadModule('/src/game-modules/workspaces.ts');
    const {buildLibrary}=await server.ssrLoadModule('/src/features/game-library/games.ts');
    const {PCSavePage}=await server.ssrLoadModule('/src/pages/PCSavePage.tsx');
    const pc=moduleInfo('pc-editor',['pc'],{titleIds:['GTA6'],workspaceMode:'required'});
    const route={name:'pc',module:pc.id};
    assert.deepEqual(parseRouteHash(routeToHash(route)),route);
    assert.equal(railForRoute(route),'pc');
    assert.equal(supportsPCSave(pc),true);
    assert.equal(needsBackupPicker(pc),true);
    assert.equal(matchesTitle(pc,'GTA6'),false);
    assert.equal(supportsPCSave({...pc,workspaceMode:'none'}),false);
    assert.equal(supportsPCSave({...pc,titleIds:['other']}),false);
    assert.equal(supportsPCSave({...pc,titleIds:[],workspaceMode:'optional'}),true);
    const mixed={...pc,platforms:['pc','ps5'],titleIds:['gtavi','PPSA11111']};
    assert.ok(supportsPCSave(mixed) && matchesTitle(mixed,'PPSA11111'));
    assert.deepEqual(buildLibrary({catalog:[mixed]}).map(g=>g.current.key).sort(),['pc:GTAVI','ps5:PPSA11111']);
    const view=renderToStaticMarkup(h(PCSavePage,{bridged:false,catalog:[pc]}));
    assert.match(view,/PC 存档/);
    assert.match(view,/GTA VI/);
    assert.match(view,/VODKA/);
    assert.match(view,/无需额外导入密钥文件/);
    assert.doesNotMatch(view,/导入本地密钥|重新导入本地密钥/);
    assert.doesNotMatch(view,/pc-editor/);
    assert.doesNotMatch(view,/传回.*PS5|从 PS5 下载|PSN 账号|导入到自己的 PS5/);
});

test('PC share entries include complete PC collections and require an explicit local target',async()=>{
    const {routeToHash,parseRouteHash}=await server.ssrLoadModule('/src/lib/routes.ts');
    const {pcShareFiles,supportsPCShare}=await server.ssrLoadModule('/src/lib/saveReplacement.ts');
    const {PCSavePage}=await server.ssrLoadModule('/src/pages/PCSavePage.tsx');
    const {SaveDialog}=await server.ssrLoadModule('/src/pages/SaveCommunity.tsx');
    const route={name:'community',pc:true};
    assert.deepEqual(parseRouteHash(routeToHash(route)),route);
    const source={id:'sample',titleId:'PPSA01547',files:['A/SARC0001','B/memory.dat','B/Player','C/SARC0020'],
        encodings:{'A/SARC0001':'JSAV','B/memory.dat':'JSAV','B/Player':'JSAV','C/SARC0020':'unrecognized'}};
    for (const titleId of ['PPSA01547','PPSA38500','PPSA29660']) {
        assert.equal(supportsPCShare({...source,titleId}),true);
        assert.deepEqual(pcShareFiles({...source,titleId}),['A/SARC0001','B/memory.dat']);
    }
    assert.equal(supportsPCShare({...source,titleId:'PPSA23456'}),false);
    assert.equal(supportsPCShare({...source,files:['Player','SARC0010.bak']}),false);
    assert.deepEqual(pcShareFiles({...source,encodings:null}),[]);
    assert.equal(supportsPCShare({...source,titleId:'GTA6'}),true);
    assert.deepEqual(pcShareFiles({...source,titleId:'GTA6'}),['A/SARC0001','B/memory.dat']);
    const view=renderToStaticMarkup(h(PCSavePage,{bridged:false,catalog:[]}));
    assert.match(view,/存档来源/);
    assert.match(view,/独立 ASAV/);
    assert.doesNotMatch(view,/class="pc-folder-picker"/);
    const empty=renderToStaticMarkup(h(PCSavePage,{bridged:false,catalog:[],share:source}));
    assert.match(empty,/此分享尚未写入 VODKA/);
    assert.match(empty,/下载记录继续保留/);
    assert.doesNotMatch(empty,/预览导入/);
    const download=renderToStaticMarkup(h(SaveDialog,{flow:{mode:'use',intent:'pc',item:source},backups:[]}));
    assert.match(download,/导入 PC 存档/);
    assert.doesNotMatch(download,/PSN|导入到自己的 PS5/);
});

test('VODKA uses the browser GTA VI editor without reclassifying other PS5 games',async()=>{
    const {supportsPCSave,matchesTitle}=await server.ssrLoadModule('/src/game-modules/workspaces.ts');
    const {installedCount}=await server.ssrLoadModule('/src/game-modules/installed.ts');
    const {buildLibrary}=await server.ssrLoadModule('/src/features/game-library/games.ts');
    const {PCSavePage}=await server.ssrLoadModule('/src/pages/PCSavePage.tsx');
    const {ModuleBackupPicker}=await server.ssrLoadModule('/src/components/ModuleBackupPicker.tsx');
    const title='PPSA01547';
    const editor=moduleInfo('gta6-story-editor',['ps5'],{titleIds:[title],workspaceMode:'required',pcEditorTitle:title,ui:'web'});
    const other=moduleInfo('ps5-only',['ps5'],{titleIds:[title],workspaceMode:'required'});
    const catalog=[other,editor];
    assert.equal(supportsPCSave(other),false);
    assert.equal(supportsPCSave(editor),true);
    assert.equal(matchesTitle(editor,title),true);
    assert.equal(installedCount(catalog,'pc'),1);
    const games=buildLibrary({catalog});
    assert.deepEqual(games.find(g=>g.current.key==='pc:GTA6').current.modules.map(m=>m.id),[editor.id]);
    assert.equal(games.find(g=>g.current.key==='ps5:'+title).current.modules.length,2);
    const view=renderToStaticMarkup(h(PCSavePage,{bridged:false,catalog,preferred:editor.id}));
    assert.match(view,/独立 ASAV/);
    assert.match(view,/本机存档/);
    assert.match(view,/支持的 PS5 \/ Xbox 存档可直接在本机转换/);
    assert.match(view,/gta6-story-editor/);
    assert.doesNotMatch(view,/ps5-only/);
    const picker=renderToStaticMarkup(h(ModuleBackupPicker,{module:editor,backups:[],onPC:()=>{}}));
    assert.match(picker,/打开 PC 存档或 ASAV/);
    assert.doesNotMatch(picker,/请先从 PS5/);
});

test('game identities survive missing modules, deduplicate tools and isolate editions',async()=>{
    const {buildLibrary,defaultEditor,gameMatches}=await server.ssrLoadModule('/src/features/game-library/games.ts');
    const backups=[{titleId:'pPsA00001',titleName:'Forest',createdAt:90,hasImported:true},{titleId:'PPSA00001',createdAt:91},{titleId:'PPSA99999',titleName:'River'}];
    const catalog=['web','editor'].map(ui=>moduleInfo(ui,['ps5'],{titleIds:['PPSA00001','PPSA00002'],ui}));
    catalog.push(moduleInfo('tool',['pc'],{workspaceMode:'none'}));
    const profiles=['PPSA00001','PPSA00002'].map(titleId=>({platform:'ps5',titleId,seriesKey:'one',name:'Forest',alias:'森林'}));
    const rows=buildLibrary({catalog,backups,profiles,added:[{platform:'pc',name:'Forest',titleId:'PPSA00001'}]});
    assert.equal(rows.length,3);
    const forest=rows.find(g=>gameMatches(g,'森林'));
    assert.equal(forest.editions.length,2);
    assert.equal(forest.editions[1].backups.length,0);
    assert.equal(forest.current.backups.length,2);
    assert.equal(forest.current.backups[0].createdAt,91);
    assert.equal(defaultEditor(forest.current).ui,'editor');
    assert.equal(defaultEditor(forest.current,'web').ui,'web');
    assert.equal(rows.find(g=>g.current.name==='River').current.modules.length,0);
    assert.equal(rows.find(g=>g.current.platform==='pc').current.modules.length,0);
    const html=renderToStaticMarkup(h(GameLibraryPage,{...libraryProps,backups,catalog:[],platform:'all'}));
    for(const text of ['Forest','River','列表视图','封面视图','导入使用','导入到自己的 PS5','查找编辑器'])assert.ok(html.includes(text),text);
});

test('explicit title filter, optional workspace and no-workspace modules',async()=>{
    const {needsBackupPicker,backupsForModule}=await server.ssrLoadModule('/src/game-modules/workspaces.ts');
    const rows=['PPSA00001','PPSA00002'].map(titleId=>({titleId,hasWorkspace:true}));
    const module=moduleInfo('utility',['ps5'],{workspaceMode:'optional'});
    assert.ok(needsBackupPicker(module));
    assert.deepEqual(backupsForModule(module,rows,'PPSA00002'),[rows[1]]);
    assert.deepEqual(backupsForModule({...module,workspaceMode:'none',titleIds:['PPSA00001']},rows),[]);
});

test('platform workspaces attach universal modules once and do not create games for tools', async () => {
    const {buildLibrary} = await server.ssrLoadModule('/src/features/game-library/games.ts');
    const pc = moduleInfo('pc-tool', ['pc'], {workspaceMode:'optional'});
    const console = moduleInfo('console-tool', ['ps5'], {workspaceMode:'required'});
    const standalone = moduleInfo('standalone', ['pc'], {workspaceMode:'none'});
    const editor = moduleInfo('editor', ['pc','ps5'], {
        pcEditorTitle:'PPSA00001', titleIds:['GTA6','GTA6','PPSA00001','PPSA00001'],
    });
    const rows = buildLibrary({catalog:[pc,console,standalone,editor]});
    assert.equal(rows.length,2);
    const modules = key => rows.find(game => game.current.key === key).current.modules.map(module => module.id).sort();
    assert.deepEqual(modules('pc:GTA6'), ['editor','pc-tool']);
    assert.deepEqual(modules('ps5:PPSA00001'), ['console-tool','editor']);
    assert.deepEqual(buildLibrary({catalog:[pc,console,standalone]}), []);
});

test('cross-slot edits are explicit, scoped, validated and rendered by the host',async()=>{
    const {syncTargets,crossSlotPatch}=await server.ssrLoadModule('/src/features/module-ui/fields.ts');
    const fields=['a','b','c'].map(id=>({id,label:id,type:'integer',control:'slider',min:0,max:100,step:2,syncKey:'level',readOnly:id==='c'}));
    const index=syncTargets([{fields}]);
    assert.deepEqual(crossSlotPatch(fields[0],{a:6,b:0,c:0},index),{b:6});
    assert.deepEqual(crossSlotPatch(fields[0],{a:3,b:0},index),{});
    const html=renderToStaticMarkup(h(ModuleFormFields,{fields:[...fields,{id:'note',type:'text',control:'textarea',label:'说明'}],values:{a:6,b:0,c:0},siblings:index}));
    assert.match(html,/type="range"/);assert.match(html,/<textarea/);assert.match(html,/应用到其他 1 个槽位/);
});

test('conditional drafts reset as one change and optional controls render locally',async()=>{
 const {dependentDraft,activeField,shown}=await server.ssrLoadModule('/src/features/module-ui/fields.ts');
 const opt={label:'地图',value:'map'};
 const fields=[{id:'on',type:'boolean',label:'提示'},{id:'p',type:'text',label:'范围',control:'multiselect',options:[opt],visibleWhen:{field:'on',equals:true}},{id:'type',type:'select',label:'样式',control:'search',options:[opt],enabledWhen:{field:'on',equals:true}}];
 const base={on:true,p:'[]',type:null};
 const values=dependentDraft(fields,base,{on:false,p:'["map"]',type:'map'});
 assert.deepEqual(values,{on:false,p:'[]',type:null});
 assert.equal(shown(fields[1],values),false);
 assert.equal(activeField(fields[2],values),false);
 const html=renderToStaticMarkup(h(ModuleFormFields,{fields,values:base,baseline:base,layout:'table'}));
 assert.match(html,/筛选选项/);assert.match(html,/xc-choice-grid/);
});

test('the PS5 decrypt picker groups games inside the selected console user only', async () => {
    const {gamesForOwner} = await server.ssrLoadModule('/src/components/DecryptScope.tsx');
    const {TransferDialog} = await server.ssrLoadModule('/src/components/TransferDialog.tsx');
    const saves = [
        {owner:'aa',titleId:'PPSA00001',titleName:'First Game',size:120},
        {owner:'aa',titleId:'ppsa00001',size:40},
        {owner:'bb',titleId:'PPSA00001',titleName:'Other Owner',size:80},
        {owner:'bb',titleId:'PPSA00002',titleName:'Hidden Game',size:220},
    ];
    const games = gamesForOwner(saves,'AA');
    assert.equal(games.length,1);
    assert.equal(games[0].size,160);
    assert.equal(games[0].id,'PPSA00001');
    const html = renderToStaticMarkup(h(TransferDialog,{
        status:{state:'ready',users:[{id:'aa',saveCount:2},{id:'bb',saveCount:2}],saves},onDownload:noop,
    }));
    assert.match(html,/全部解密/);
    assert.match(html,/单个游戏/);
    assert.match(html,/单个存档槽/);
    assert.match(html,/First Game/);
    assert.doesNotMatch(html,/Hidden Game|Other Owner/);
});

test('single-slot decryption waits for a choice, then reports the editable image count', async () => {
    const {TransferDialog} = await server.ssrLoadModule('/src/components/TransferDialog.tsx');
    const {isPS5TransferActive} = await server.ssrLoadModule('/src/hooks/usePS5Transfer.ts');
    const status = {
        state:'choose_decrypt',operation:'download',decryptScope:'slot',totalImages:2,
        decryptChoices:[{id:'opaque1',name:'sdimg_first',size:10},{id:'opaque2',name:'sdimg_second',size:20}],
    };
    assert.equal(isPS5TransferActive(status),true);
    const html = renderToStaticMarkup(h(TransferDialog,{status,onChooseDecrypt:noop}));
    assert.match(html,/sdimg_first/);
    assert.match(html,/sdimg_second/);
    assert.match(html,/disabled="">解密所选槽位/);
    assert.match(html,/取消解密/);
    assert.doesNotMatch(html,/下载并全部解密|pairing-spinner/);
    const done = renderToStaticMarkup(h(TransferDialog,{status:{...status,state:'imported',decryptSlot:'sdimg_second'}}));
    assert.match(done,/已解密 second/);
    assert.match(done,/1 \/ 2 个存档镜像/);
    assert.match(done,/其余槽位保持加密/);
});

test('pairing displays the active console separately from the advertised PC name', async () => {
    const {PairingDialog} = await server.ssrLoadModule('/src/components/PairingDialog.tsx');
    const render = (sourceName) => renderToStaticMarkup(h(PairingDialog, {
        console: {name: 'Other PS5', host: '192.0.2.10', hostId: 'bb'},
        status: {state: 'waiting', name: 'PS5-385', hostId: 'aa', host: '192.0.2.1', sourceName},
    }));
    const html = render('xcsaveps5 Pairing');
    assert.match(html, /目标主机 · PS5-385/);
    assert.match(html, /在 PS5 上选择这台电脑<\/small><strong>xcsaveps5 Pairing<\/strong>/);
    assert.doesNotMatch(html, /Other PS5/);
    assert.equal(html.match(/PS5-385/g)?.length, 1);
    const other = render('Test Source');
    assert.match(other, /Test Source/);
    assert.doesNotMatch(other, /xcsaveps5 Pairing/);
});

test('PS5 return diagnostics retain the game ID and sizes without the desktop error prefix',async()=>{
    const {cleanError}=await server.ssrLoadModule('/src/lib/format.ts');
    const detail='备份目录核对失败。PPSA00001 的存档大小不一致。游戏目录为 500 字节，备份记录为 600 字节。';
    assert.equal(cleanError(new Error('RuntimeError: '+detail)),detail);
    assert.equal(cleanError('RuntimeError: '+detail),detail);
    assert.equal(cleanError('读取失败 RuntimeError: detail'),'读取失败 RuntimeError: detail');
});

test('save library imports offline and asks before decrypting images from a backup', async () => {
    const {SavesPage} = await server.ssrLoadModule('/src/pages/SavesPage.tsx');
    const {LibraryDialog} = await server.ssrLoadModule('/src/components/LibraryDialog.tsx');
    const backup = {id: 'local', localOnly: true, hasRawBackup: true, titleId: 'UNKNOWN',
        titleName: '待解密存档', ownerName: '本地导入', owner: 'imported', images: 1, slots: [],
        decryptImages: [{id: 'files/0', name: 'sdimg_example', titleId: 'UNKNOWN', size: 100}]};
    const saved = {...backup, id:'saved', localOnly: false, hasImported:true, hasWorkspace:true};
    const html = renderToStaticMarkup(h(contexts.PS5BackupsContext.Provider,
        {value: {backups:[backup,saved],settings:null,loading:false,error:'',refresh:noop}},
        h(SavesPage,{recent:[],bridged:true})));
    for (const text of ['导入存档','解密存档','重新解密','继续编辑','本地导入']) assert.ok(html.includes(text),text);
    assert.doesNotMatch(html, /重新下载并导入|UNKNOWN/);
    const pick = renderToStaticMarkup(h(LibraryDialog,{}));
    assert.match(pick,/选择文件夹/);
    assert.match(pick,/sce_sys\/param.sfo/);
    assert.doesNotMatch(pick,/开始解密/);
    const loose = renderToStaticMarkup(h(LibraryDialog,{initial:backup}));
    assert.match(loose,/sdimg_example/);
    assert.match(loose,/开始解密/);
    assert.doesNotMatch(loose,/一个游戏|UNKNOWN/);
    const known = renderToStaticMarkup(h(LibraryDialog,{initial:{...saved,decryptImages:[
        {...backup.decryptImages[0],titleId:'PPSA01234'},
        {id:'files/1',name:'sdimg_other',titleId:'PPSA01234',size:256}
    ]}}));
    for (const text of ['解密范围','全部镜像','另存为新副本','role="combobox"']) assert.ok(known.includes(text), text);
    const retry = renderToStaticMarkup(h(LibraryDialog,{initial:{...saved,decryptImages:[
        {...backup.decryptImages[0],titleId:'PPSA01234'},
        {id:'files/1',selected:true,name:'sdimg_other',titleId:'PPSA01234',size:256}
    ]}}));
    assert.match(retry, /value="slot" role="combobox"/);
    assert.match(retry, /一个存档槽/);
    assert.match(retry, /搜索槽位、文件名或游戏 ID/);
    assert.match(retry, /value="files\/1" role="combobox"/);
    assert.match(retry, /sdimg_other/);
    assert.doesNotMatch(retry, /<select\b/);
});

test('custom control preserves real slot keys and matches multi-part queries across fields', async () => {
    const {Select, filterChoices} = await server.ssrLoadModule('/src/components/Select.tsx');
    const slots = [
        {value:'a', number:1, label:'sdimg_Memory', detail:'PPSA01234', meta:'20.00 MB'},
        {value:'b', number:2, label:'sdimg_Memory', detail:'PPSA05678', meta:'8.00 MB'},
    ];
    assert.deepEqual(filterChoices(slots, 'PPSA05678 ｍｅｍ'), [slots[1]]);
    assert.deepEqual(filterChoices(slots, '1 20.00'), [slots[0]]);
    assert.deepEqual(filterChoices(slots, 'missing'), []);
    assert.equal(filterChoices(slots, '  '), slots);
    const html = renderToStaticMarkup(h(Select, {options: slots, label:'存档槽', value:'b', onChange:noop, disabled:true}));
    assert.match(html, /role="combobox"[^>]*disabled=""/);
    assert.match(html, /8\.00 MB/);
    assert.doesNotMatch(html, /PPSA01234/);
});
test('custom dropdown fits the available viewport and opens above a low anchor', async () => {
    const {menuPlacement} = await server.ssrLoadModule('/src/components/Select.tsx');
    const area = {width: 600, height: 480};
    for (const top of [15, 225, 405]) {
        const rect = {left: 440, width: 150, top, bottom: top + 40};
        const p = menuPlacement(rect,area,true,16);
        assert.ok(p.left > 0 && p.left+p.width < area.width);
        assert.ok(p.maxHeight > 0 && p.offset+p.maxHeight < area.height);
        if (top !== 225) assert.equal(p.up,top > 225);
    }
});

test('VODKA feedback exposes real milestones and keeps committed results visible after a refresh failure',async()=>{
    const {VodkaOperationPanel}=await server.ssrLoadModule('/src/features/vodka/VodkaOperationPanel.tsx');
    const base={title:'生成导入副本',status:'busy',message:'正在转换',startedAt:Date.now(),step:3,steps:5};
    const view=state=>renderToStaticMarkup(h(VodkaOperationPanel,{state,onClose:noop}));
    const busy=view(base);
    assert.match(busy,/role="progressbar"/);
    assert.match(busy,/aria-valuemax="5"/);
    assert.match(busy,/aria-valuenow="2"/);
    assert.match(busy,/当前步骤 3 \/ 5/);
    assert.doesNotMatch(busy,/关闭进度提示/);
    const unknown=view({...base,step:undefined,steps:undefined});
    assert.match(unknown,/is-indeterminate/);
    assert.doesNotMatch(unknown,/aria-valuenow=/);
    const completed=view({...base,status:'done',step:5,finishedAt:Date.now(),notice:'副本已保存'});
    assert.match(completed,/aria-valuenow="5"/);
    assert.match(completed,/关闭进度提示/);
    const failed=view({...base,status:'error',notice:'新版本已写入并校验',error:'刷新列表失败'});
    assert.match(failed,/role="alert"/);
    assert.match(failed,/新版本已写入并校验/);
    assert.match(failed,/刷新列表失败/);
    assert.match(view({...base,status:'cancel'}),/已取消/);
});

test('cancelling a tracked operation records cancellation and releases its active guard',async()=>{
    const {trackTask,TaskCancelled,hasActiveTasks}=await server.ssrLoadModule('/src/features/desktop/tasks.ts');
    const previousWindow=globalThis.window;
    const events=new EventTarget(),statuses=[];
    events.addEventListener('xc:task',event=>statuses.push(event.detail.status));
    globalThis.window=events;
    try {
        await assert.rejects(trackTask('cancelled',async()=>{assert.equal(hasActiveTasks(),true);throw new TaskCancelled();}));
        assert.deepEqual(statuses,['busy','cancel']);
        assert.equal(hasActiveTasks(),false);
        statuses.length=0;
        await assert.rejects(trackTask('failed',async()=>{throw new Error('file failure');}));
        assert.deepEqual(statuses,['busy','error']);
        assert.equal(hasActiveTasks(),false);
    } finally {if(previousWindow===undefined)delete globalThis.window;else globalThis.window=previousWindow;}
});

test('PS5 import empty list and slot mismatch explain recovery before deleting saves',async()=>{
 const {TransferDialog}=await server.ssrLoadModule('/src/components/TransferDialog.tsx');
 const props={console:{name:'PS5',host:'192.168.1.5'},targetTitleId:'PPSA01547',canRetry:true,onRetry:noop,onClose:noop,onDirectImport:noop};
 const ready=renderToStaticMarkup(h(TransferDialog,{...props,status:{state:'ready',users:[{id:'A',name:'Alice',saveCount:2}],saves:[]}}));
 for(const label of ['选择接收用户与槽位','这位用户没有匹配的游戏存档','这不等于配对失效','暂时不要解除配对或删除主机存档'])assert.ok(ready.includes(label),label);
 assert.match(ready,/disabled=""[^>]*>.*?导入到这台 PS5/s);
 const match=renderToStaticMarkup(h(TransferDialog,{...props,targetTitleId:' ppsa01547 ',status:{state:'ready',users:[{id:'A',name:'Alice',saveCount:2}],saves:[{id:1,owner:'A',titleId:'PPSA01547',titleName:'目标游戏',size:123}]}}));
 assert.match(match,/目标游戏/);assert.doesNotMatch(match,/这位用户没有匹配的游戏存档/);
 const failure=renderToStaticMarkup(h(TransferDialog,{...props,status:{state:'failed',operation:'download',error:'导入存档的槽位与主机上的槽位对不上'}}));
 for(const label of ['导入尚未完成','下一步怎么做','自动保存对应自动槽','重新读取'])assert.ok(failure.includes(label),label);
});

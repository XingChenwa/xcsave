import {before,after,test} from 'node:test';
import assert from 'node:assert/strict';
import {createElement as h} from 'react';
import {renderToStaticMarkup as render} from 'react-dom/server';
import {createServer} from 'vite';

let server;
before(async()=>{server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',esbuild:{jsx:'automatic'}});});
after(async()=>{await server?.close();});

const noop=()=>{};
const launchers=()=>[
    {id:'vodka',name:'VODKA / Vodka Continued',detail:'VODKA 与 Vodka Continued 启动器',detected:true,folder:'C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data',defaultFolder:'C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data',autoDetected:true,slots:4,running:false,writable:true,writeReason:'',format:'xgamesave',selected:true},
    {id:'tequila',name:'Tequila',detail:'Tequila 启动器',detected:true,folder:'C:\\Users\\Player\\Tequila\\data',defaultFolder:'',autoDetected:false,slots:2,running:false,writable:true,writeReason:'',format:'xgamesave',selected:false},
    {id:'larpcity',name:'LarpCity',detail:'LarpCity 启动器',detected:false,folder:'',defaultFolder:'',autoDetected:false,slots:0,running:false,writable:true,writeReason:'',format:'xgamesave',selected:false},
    {id:'darner',name:'Darner',detail:'Darner 启动器',detected:true,folder:'C:\\Users\\Player\\darner\\data',defaultFolder:'',autoDetected:false,slots:1,running:true,writable:false,writeReason:'请先关闭正在运行的启动器或游戏（VODKA.exe）',format:'xgamesave',selected:false},
    {id:'cnf',name:'CNF Launcher',detail:'CNF 中文启动器',detected:false,folder:'',defaultFolder:'',autoDetected:false,slots:0,running:false,writable:true,writeReason:'',format:'cnf',selected:false},
];
const stateOf=(overrides={})=>({launchers:launchers(),selected:'vodka',warnings:[],...overrides});
const sectionProps={loading:false,busy:false,bridged:true,onSelect:noop,onChooseFolder:noop,onRetry:noop,onOpenSync:noop};
const cardOf=(html,id)=>{
    const marker=`data-launcher="${id}"`;
    const at=html.indexOf(marker);
    assert.ok(at>=0,'missing launcher card '+id);
    const start=html.lastIndexOf('<article',at);
    const end=html.indexOf('</article>',at);
    return html.slice(start,end);
};

const previewSlots=()=>[
    {slot:'SARC0001',title:'自动保存',sourceTime:1767400000,targetTime:0,sourceSize:2048,targetSize:0,targetState:'absent',conflict:false,selected:true},
    {slot:'SARC0002',title:'手动存档 1',sourceTime:1767400100,targetTime:1767399900,sourceSize:4096,targetSize:3800,targetState:'older',conflict:false,selected:true},
    {slot:'SARC0003',title:'手动存档 2',sourceTime:1767400200,targetTime:1767400500,sourceSize:5000,targetSize:5200,targetState:'newer',conflict:true,selected:false},
    {slot:'SARC0004',title:'自动保存 2',sourceTime:1767400300,targetTime:1767400300,sourceSize:3000,targetSize:3000,targetState:'same',conflict:false,selected:false},
];
const syncPreview=(overrides={})=>{
    const slots=overrides.slots||previewSlots();
    return {
        source:'vodka',target:'tequila',sourceName:'VODKA / Vodka Continued',targetName:'Tequila',
        sourceFolder:'C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data',
        targetFolder:'C:\\Users\\Player\\Tequila\\data',
        slots,backupDir:'C:\\Backups\\pc\\sync\\tequila\\20260103T000000Z-preview',
        warnings:[],running:false,...overrides,
    };
};

test('launcher section renders every launcher with selected state, status badges and folder actions',async()=>{
    const {PCSaveLauncherSection}=await server.ssrLoadModule('/src/features/pc-launchers/PCSaveLauncherSection.tsx');
    const html=render(h(PCSaveLauncherSection,{...sectionProps,state:stateOf()}));
    for(const name of ['VODKA / Vodka Continued','Tequila','LarpCity','Darner','CNF Launcher']) assert.ok(html.includes(name),'missing launcher '+name);
    assert.match(html,/id="pc-launcher-heading"[^>]*>选择启动器</);
    assert.ok(html.includes('同步到其他启动器'));
    assert.equal((html.match(/data-launcher="/g)||[]).length,5);

    const vodka=cardOf(html,'vodka');
    assert.match(vodka,/class="pc-launcher-card is-selected"/);
    assert.match(vodka,/data-selected="true"/);
    assert.match(vodka,/aria-pressed="true"/);
    assert.match(vodka,/已检测/);
    assert.match(vodka,/4 个槽位/);
    assert.ok(vodka.includes('C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data'));
    assert.ok(vodka.includes('title="C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data"'));
    assert.ok(vodka.includes('更改目录'));
    assert.match(vodka,/pc-launcher-check[\s\S]*?<svg/);

    const tequila=cardOf(html,'tequila');
    assert.doesNotMatch(tequila,/is-selected/);
    assert.match(tequila,/aria-pressed="false"/);
    assert.match(tequila,/已配置/);
    assert.doesNotMatch(tequila,/已检测|运行中|未找到/);
    assert.ok(tequila.includes('更改目录'));

    const larpcity=cardOf(html,'larpcity');
    assert.match(larpcity,/未找到/);
    assert.match(larpcity,/尚未选择存档目录/);
    assert.match(larpcity,/0 个槽位/);
    assert.ok(larpcity.includes('选择目录'));
    assert.ok(larpcity.includes('aria-label="选择目录 · LarpCity"'));

    const darner=cardOf(html,'darner');
    assert.match(darner,/运行中/);
    assert.match(darner,/已配置/);
    assert.ok(darner.includes('title="请先关闭正在运行的启动器或游戏（VODKA.exe）"'));

    const cnf=cardOf(html,'cnf');
    assert.match(cnf,/CNF Launcher/);
    assert.match(cnf,/未找到/);
    assert.ok(cnf.includes('选择目录'));

    // Hosts without write-back support show a reason badge instead of 运行中.
    const readOnlyReason='本设备可编辑副本并另存 ASAV；直接写回启动器存档仅支持 Windows 和 Linux';
    const readOnly=launchers().map(row=>({...row,running:false,writable:false,writeReason:row.id==='vodka'?readOnlyReason:''}));
    const readOnlyHtml=render(h(PCSaveLauncherSection,{...sectionProps,state:{...stateOf(),launchers:readOnly}}));
    const readOnlyVodka=cardOf(readOnlyHtml,'vodka');
    assert.match(readOnlyVodka,/无法写回/);
    assert.doesNotMatch(readOnlyVodka,/运行中/);
    assert.ok(readOnlyVodka.includes(`title="${readOnlyReason}"`));
    assert.doesNotMatch(cardOf(readOnlyHtml,'tequila'),/无法写回/);

    // Each card has one selection button and one separate folder button; the
    // folder action is not nested inside the selection button.
    for(const id of ['vodka','larpcity','darner','cnf']){
        const card=cardOf(html,id);
        assert.equal((card.match(/<button/g)||[]).length,2,'expected two buttons in '+id);
        const pickEnd=card.indexOf('</button>');
        const action=card.slice(pickEnd);
        assert.ok(action.includes('pc-launcher-foot'),'footer action must follow the selection button in '+id);
        assert.match(action,/<button type="button" class="btn sm pc-launcher-folder-btn"/);
        const label=id==='vodka'||id==='darner'?'更改目录':'选择目录';
        assert.match(action,new RegExp(`aria-label="${label} · `));
    }
    assert.doesNotMatch(html,/pc-launcher-empty/);
});

test('launcher section handles missing folders, warnings, empty, loading, error and unbridged states',async()=>{
    const {PCSaveLauncherSection}=await server.ssrLoadModule('/src/features/pc-launchers/PCSaveLauncherSection.tsx');
    const missing=render(h(PCSaveLauncherSection,{...sectionProps,state:stateOf({selected:'larpcity'})}));
    assert.match(missing,/data-launcher="larpcity" data-selected="true"/);
    assert.match(missing,/aria-pressed="true"/);
    assert.ok(missing.includes('未找到存档目录，请选择该启动器的 data / 存档目录。'));

    const warned=render(h(PCSaveLauncherSection,{...sectionProps,state:stateOf({warnings:['检测到旧版启动器存档布局']})}));
    assert.ok(warned.includes('检测到旧版启动器存档布局'));

    const empty=render(h(PCSaveLauncherSection,{...sectionProps,state:{launchers:[],selected:'',warnings:[]}}));
    assert.ok(empty.includes('未检测到可用启动器'));
    assert.ok(empty.includes('重新检测'));
    assert.doesNotMatch(empty,/pc-launcher-card/);

    const pending=render(h(PCSaveLauncherSection,{...sectionProps,state:stateOf(),busy:true,pendingId:'tequila'}));
    const pendingTequila=cardOf(pending,'tequila');
    assert.match(pendingTequila,/is-pending/);
    assert.match(pendingTequila,/data-pending="true"/);
    assert.match(pendingTequila,/pc-spin/);
    assert.ok(pending.includes('正在更新启动器与存档列表…'));
    assert.match(pending,/aria-busy="true"/);
    assert.doesNotMatch(cardOf(pending,'vodka'),/data-pending="true"/);

    const loading=render(h(PCSaveLauncherSection,{...sectionProps,loading:true}));
    assert.match(loading,/pc-launcher-skeleton/);
    assert.ok(loading.includes('正在检测启动器…'));
    assert.doesNotMatch(loading,/pc-launcher-card/);
    // The sync entry is disabled while the launcher list is loading.
    assert.match(loading,/class="btn primary pc-sync-open" disabled=""/);

    const failed=render(h(PCSaveLauncherSection,{...sectionProps,error:'无法启动检测'}));
    assert.ok(failed.includes('无法读取启动器列表'));
    assert.ok(failed.includes('无法启动检测'));
    assert.ok(failed.includes('重试'));

    const unbridged=render(h(PCSaveLauncherSection,{...sectionProps,bridged:false}));
    assert.ok(unbridged.includes('启动器检测不可用'));
    assert.ok(unbridged.includes('VODKA、Tequila、LarpCity、Darner 与 CNF Launcher'));
    assert.doesNotMatch(unbridged,/pc-launcher-card/);
});

test('sync helpers default to safe slots, keep conflicts opt-in and keep source and target distinct',async()=>{
    const model=await server.ssrLoadModule('/src/features/pc-launchers/model.ts');
    const slots=previewSlots();
    assert.equal(model.slotIsConflict(slots[0]),false);
    assert.equal(model.slotIsConflict(slots[1]),false);
    assert.equal(model.slotIsConflict(slots[2]),true);
    assert.equal(model.slotIsConflict(slots[3]),false);
    assert.equal(model.slotIsConflict({...slots[3],conflict:true}),true);

    assert.deepEqual(model.defaultSyncSlotSelection(slots),['SARC0001','SARC0002']);
    assert.deepEqual(model.suggestedSyncSlotSelection(slots),['SARC0001','SARC0002']);
    assert.deepEqual(model.toggleSyncSlotSelection(['SARC0001'],'SARC0003',true),['SARC0001','SARC0003']);
    assert.deepEqual(model.toggleSyncSlotSelection(['SARC0001','SARC0003'],'SARC0003',false),['SARC0001']);
    assert.deepEqual(model.toggleSyncSlotSelection([],'SARC0001',true),['SARC0001']);
    assert.deepEqual(model.selectedSyncSlotNames(slots,['SARC0003','SARC0001']),['SARC0001','SARC0003']);
    assert.deepEqual(model.syncSelectionSummary(slots,['SARC0001','SARC0002','SARC0003']),{total:4,selected:3,conflicts:1});

    assert.equal(model.syncSlotStateLabel(slots[0]),'未保存');
    assert.equal(model.syncSlotStateLabel(slots[1]),'目标较旧');
    assert.equal(model.syncSlotStateLabel(slots[2]),'目标较新 · 冲突');
    assert.equal(model.syncSlotStateLabel(slots[3]),'相同内容');
    assert.equal(model.syncSlotStateLabel({...slots[3],conflict:true}),'相同内容 · 冲突');
    assert.equal(model.syncSlotTone(slots[2]),'conflict');
    assert.equal(model.syncSlotTone(slots[1]),'ok');

    const list=launchers();
    assert.deepEqual(model.initialSyncPair(list,'vodka'),{source:'vodka',target:'tequila'});
    assert.deepEqual(model.initialSyncPair(list,'larpcity'),{source:'larpcity',target:'vodka'});
    assert.deepEqual(model.initialSyncPair([],'vodka'),{source:'',target:''});

    const sourceOptions=model.syncLauncherOptions(list,'source','tequila');
    assert.equal(sourceOptions.find(row=>row.value==='larpcity').disabled,true);
    assert.equal(sourceOptions.find(row=>row.value==='vodka').disabled,false);
    const targetOptions=model.syncLauncherOptions(list,'target','vodka');
    assert.equal(targetOptions.find(row=>row.value==='vodka').disabled,true);
    assert.equal(targetOptions.find(row=>row.value==='larpcity').disabled,true);
    assert.equal(targetOptions.find(row=>row.value==='tequila').disabled,false);
    assert.equal(targetOptions.find(row=>row.value==='darner').detail,'C:\\Users\\Player\\darner\\data');

    assert.deepEqual(model.syncPairSelection({source:'vodka',target:'tequila'},list,'source','tequila'),{source:'tequila',target:'vodka'});
    assert.deepEqual(model.syncPairSelection({source:'vodka',target:'tequila'},list,'target','darner'),{source:'vodka',target:'darner'});
    assert.deepEqual(model.syncPairSelection({source:'larpcity',target:'vodka'},list,'source','vodka'),{source:'vodka',target:'tequila'});
    assert.deepEqual(model.swapSyncPair({source:'vodka',target:'tequila'}),{source:'tequila',target:'vodka'});
    assert.equal(model.syncPreviewBlocked({running:true,runningReason:'x'}),true);
    assert.equal(model.syncPreviewBlocked({running:false,runningReason:'x'}),true);
    assert.equal(model.syncPreviewBlocked({running:false,runningReason:''}),false);

    assert.equal(model.libraryLauncherLabel({launcher:'tequila',launcherName:'Tequila'},stateOf()),'Tequila');
    assert.equal(model.libraryLauncherLabel({launcher:'tequila'},stateOf()),'Tequila');
    assert.equal(model.libraryLauncherLabel(undefined,undefined),'VODKA');
    assert.equal(model.originLauncherLabel({launcher:'cnf'},stateOf(),'Tequila'),'CNF Launcher');
    assert.equal(model.originLauncherLabel({},stateOf(),'Tequila'),'Tequila');
});

test('sync dialog explains backup and conflicts, preselects the current launcher and handles empty states',async()=>{
    const {PCSaveSyncDialog}=await server.ssrLoadModule('/src/features/pc-launchers/PCSaveSyncDialog.tsx');
    const base={launchers:launchers(),selected:'vodka',bridged:true,onClose:noop};
    const html=render(h(PCSaveSyncDialog,base));
    assert.match(html,/<dialog[^>]*class="pc-sync-dialog"/);
    assert.match(html,/aria-labelledby="pc-sync-title"/);
    assert.ok(html.includes('同步启动器存档'));
    assert.ok(html.includes('将来源启动器的剧情存档复制到目标启动器'));
    assert.ok(html.includes('目标中较新的槽位会标记为冲突'));
    assert.ok(html.includes('来源启动器'));
    assert.ok(html.includes('目标启动器'));
    assert.ok(html.includes('读取可同步槽位'));
    assert.ok(html.includes('同步前自动完整备份目标存档；不会删除备份'));
    assert.ok(html.includes('先读取两个启动器的剧情槽位'));
    assert.equal((html.match(/<dialog/g)||[]).length,1);
    // Default pair: currently selected launcher -> first other launcher with a folder.
    assert.match(html,/value="vodka"/);
    assert.match(html,/value="tequila"/);
    assert.ok(html.includes('VODKA / Vodka Continued · C:\\Users\\Player\\AppData\\Roaming\\app.skuza.vodka\\data'));
    assert.ok(html.includes('Tequila · C:\\Users\\Player\\Tequila\\data'));
    assert.doesNotMatch(html,/同步完成|同步未全部完成/);

    const empty=render(h(PCSaveSyncDialog,{...base,launchers:[]}));
    assert.ok(empty.includes('暂无可同步的启动器'));
    assert.ok(empty.includes('请先在页面上方检测启动器并选择存档目录，再回来同步。'));
    assert.doesNotMatch(empty,/读取可同步槽位/);
    assert.ok(empty.includes('请先在页面上方选择启动器存档目录。'));

    const missingSource=render(h(PCSaveSyncDialog,{...base,selected:'larpcity'}));
    assert.ok(missingSource.includes('当前启动器尚未选择存档目录，请先在页面上方选择目录。'));
    assert.match(missingSource,/<button type="button" class="btn" disabled="">[\s\S]{0,500}?读取可同步槽位/);

    const onlyVodka=launchers().map(row=>['tequila','darner'].includes(row.id)?{...row,folder:'',detected:false,autoDetected:false,slots:0}:row);
    const noTarget=render(h(PCSaveSyncDialog,{...base,launchers:onlyVodka}));
    assert.ok(noTarget.includes('同步需要两个已选择存档目录的启动器。请先在页面上方的启动器卡片中为另一个启动器选择目录。'));
    assert.match(noTarget,/<button type="button" class="btn" disabled="">[\s\S]{0,500}?读取可同步槽位/);
});

test('sync review highlights conflicts, leaves them unchecked by default and warns on manual overrides',async()=>{
    const {PCSaveSyncReview}=await server.ssrLoadModule('/src/features/pc-launchers/PCSaveSyncReview.tsx');
    const model=await server.ssrLoadModule('/src/features/pc-launchers/model.ts');
    const slots=previewSlots();
    const preview=syncPreview({slots,warnings:['目标启动器已有账号，将写入目标现有账号']});
    const selected=model.defaultSyncSlotSelection(slots);
    const html=render(h(PCSaveSyncReview,{preview,selectedSlots:selected,onToggle:noop,onSelectAll:noop,onClearAll:noop}));
    for(const text of [
        '可同步槽位','未保存','目标较旧','目标较新 · 冲突','相同内容',
        '同步前自动完整备份目标存档；不会删除备份',
        '预计备份位置',
        'C:\\Backups\\pc\\sync\\tequila\\20260103T000000Z-preview',
        '默认选中未保存或目标较旧的槽位；较新或相同的槽位需要手动勾选。',
        '目标启动器已有账号，将写入目标现有账号',
    ]) assert.ok(html.includes(text),'missing '+text);
    assert.ok(html.includes('已选 2 / 4'));
    assert.match(html,/class="pc-sync-slot is-conflict"[^>]*data-slot="SARC0003"/);
    assert.match(html,/class="pc-sync-slot is-checked"[^>]*data-slot="SARC0001"/);
    assert.match(html,/aria-label="SARC0001 · 自动保存 · 未保存" checked=""/);
    assert.match(html,/aria-label="SARC0002 · 手动存档 1 · 目标较旧" checked=""/);
    assert.doesNotMatch(html,/aria-label="SARC0003 · 手动存档 2 · 目标较新 · 冲突" checked=""/);
    assert.doesNotMatch(html,/aria-label="SARC0004 · 自动保存 2 · 相同内容" checked=""/);
    assert.match(html,/aria-label="SARC0003 · 手动存档 2 · 目标较新 · 冲突"/);
    assert.match(html,/aria-label="SARC0004 · 自动保存 2 · 相同内容"/);
    assert.doesNotMatch(html,/已选 \d+ 个冲突槽位/);
    assert.match(html,/全选/); assert.match(html,/取消全选/);

    // Checking a conflict row is allowed, highlighted and raises an explicit warning.
    const overridden=render(h(PCSaveSyncReview,{preview,selectedSlots:[...selected,'SARC0003'],onToggle:noop,onSelectAll:noop,onClearAll:noop}));
    assert.ok(overridden.includes('已选 1 个冲突槽位：继续同步会覆盖目标中较新或相同的进度。'));
    assert.match(overridden,/class="pc-sync-slot is-conflict is-checked"[^>]*data-slot="SARC0003"/);
    assert.match(overridden,/aria-label="SARC0003 · 手动存档 2 · 目标较新 · 冲突" checked=""/);
    assert.ok(overridden.includes('已选 3 / 4'));

    // A running target or game blocks syncing; an unsupported write-back reason is shown too.
    const running=render(h(PCSaveSyncReview,{preview:syncPreview({running:true,runningReason:'请先关闭正在运行的启动器或游戏（VODKA.exe）'}),selectedSlots:selected,onToggle:noop,onSelectAll:noop,onClearAll:noop}));
    assert.ok(running.includes('目标启动器或游戏正在运行，暂时无法同步。'));
    assert.ok(running.includes('VODKA.exe'));
    const unsupported=render(h(PCSaveSyncReview,{preview:syncPreview({runningReason:'本设备可编辑副本并另存 ASAV；直接写回仅支持 Windows 和 Linux'}),selectedSlots:selected,onToggle:noop,onSelectAll:noop,onClearAll:noop}));
    assert.ok(unsupported.includes('本设备可编辑副本并另存 ASAV；直接写回仅支持 Windows 和 Linux'));
    assert.doesNotMatch(unsupported,/目标启动器或游戏正在运行/);

    const noSlots=render(h(PCSaveSyncReview,{preview:syncPreview({slots:[],warnings:[],backupDir:''}),selectedSlots:[],onToggle:noop,onSelectAll:noop,onClearAll:noop}));
    assert.ok(noSlots.includes('没有找到可同步的剧情槽位。'));
    assert.ok(noSlots.includes('读取槽位后显示预计备份位置。'));
});

test('sync result reports versions, pending and failed slots, verification and backup path',async()=>{
    const {PCSaveSyncResultView}=await server.ssrLoadModule('/src/features/pc-launchers/PCSaveSyncResult.tsx');
    const done=render(h(PCSaveSyncResultView,{sourceName:'VODKA / Vodka Continued',targetName:'Tequila',result:{
        source:'vodka',target:'tequila',targetFolder:'C:\\Tequila\\data',backupDir:'C:\\Backups\\sync\\tequila\\run-1',
        completed:[{slot:'SARC0001',version:4,targetTime:1767400000},{slot:'SARC0002',version:2,targetTime:1767400100}],pending:[],verified:true,
    }}));
    for(const text of ['同步完成','已完成 2 个槽位 · 全部槽位已通过回读校验。','SARC0001','v4','回读校验','已通过','C:\\Backups\\sync\\tequila\\run-1','同步前自动完整备份目标存档；不会删除备份']){
        assert.ok(done.includes(text),'missing '+text);
    }
    assert.doesNotMatch(done,/同步未全部完成|尚未完成|预计备份位置/);
    assert.ok(done.includes('备份位置'));

    const partial=render(h(PCSaveSyncResultView,{sourceName:'VODKA / Vodka Continued',targetName:'Tequila',result:{
        source:'vodka',target:'tequila',targetFolder:'C:\\Tequila\\data',backupDir:'C:\\Backups\\sync\\tequila\\run-2',
        completed:[{slot:'SARC0001',version:4,targetTime:1767400000}],pending:['SARC0002'],failed:'目标写入回读校验失败，已保留备份',verified:false,
    }}));
    for(const text of ['同步未全部完成','已完成 1 / 2 个槽位 · 其余槽位尚未完成，请查看原因。','尚未完成','目标写入回读校验失败，已保留备份','未通过','C:\\Backups\\sync\\tequila\\run-2']){
        assert.ok(partial.includes(text),'missing '+text);
    }
    assert.ok(partial.includes('VODKA / Vodka Continued'));
    assert.ok(partial.includes('Tequila'));

    const copied=render(h(PCSaveSyncResultView,{sourceName:'VODKA',targetName:'Tequila',result:{
        source:'vodka',target:'tequila',targetFolder:'',backupDir:'C:\\Backups\\x',completed:[{slot:'SARC0001',version:1,targetTime:0}],pending:[],verified:true,storageCopied:true,
    }}));
    assert.ok(copied.includes('配套存储'));
    assert.ok(copied.includes('已复制'));
});

test('PC save page puts the launcher section first and keeps the existing manage flow and deep links',async()=>{
    const {PCSavePage}=await server.ssrLoadModule('/src/pages/PCSavePage.tsx');
    const props={bridged:false,catalog:[],onShare:noop,onCommunity:noop,onRefresh:noop,onStop:noop,onStore:noop};
    const page=render(h(PCSavePage,props));
    assert.ok(page.includes('选择启动器'));
    assert.ok(page.includes('同步到其他启动器'));
    assert.ok(page.includes('PC 存档'));
    assert.doesNotMatch(page,/PC 存档 · VODKA/);
    assert.ok(page.includes('VODKA、Tequila、LarpCity、Darner 与 CNF Launcher'));
    assert.ok(page.includes('无需额外导入密钥文件'));
    assert.equal((page.match(/同步到其他启动器/g)||[]).length,1);
    assert.ok(page.includes('刷新'));
    assert.ok(page.includes('打开历史备份'));
    assert.equal((page.match(/aria-current="step"/g)||[]).length,1);
    assert.ok(page.indexOf('选择启动器')<page.indexOf('选择来源'));
    assert.ok(page.indexOf('选择启动器')<page.indexOf('pc-step-nav'));
    assert.doesNotMatch(page,/pc-folder-picker|pc-match-list|预览并全部替换/);

    const source={id:'share',title:'GTA VI',platform:'pc',titleId:'GTA6',files:['SARC0001','SARC0002'],encodings:{SARC0001:'JSAV',SARC0002:'JSAV'}};
    const shared=render(h(PCSavePage,{...props,share:source}));
    assert.ok(shared.includes('此分享尚未写入 VODKA。下载记录继续保留，确认替换后才会写入游戏。'));
    assert.ok(shared.includes('2 个剧情槽位'));
    assert.ok(shared.includes('选择启动器'));
});

test('local import target follows the selected launcher while legacy state keeps the VODKA fallback',async()=>{
    const {VodkaImportCard}=await server.ssrLoadModule('/src/features/vodka/VodkaImportCard.tsx');
    const source={id:'share',title:'GTA VI',platform:'pc',titleId:'GTA6',files:['SARC0001'],encodings:{SARC0001:'JSAV'}};
    const props={bridged:true,busy:false,source,run:noop,call:noop,ready:noop,onBack:noop,folderPicker:null};
    const tequila=render(h(VodkaImportCard,{...props,state:{folder:'C:\\Tequila\\data',launcher:'tequila',launcherName:'Tequila',saves:[{slot:'SARC0001',provider:'player',version:2,supported:true,title:'自动保存'}]}}));
    assert.ok(tequila.includes('本机 Tequila'));
    assert.doesNotMatch(tequila,/本机 VODKA/);
    const legacy=render(h(VodkaImportCard,{...props,state:{folder:'C:\\Vodka\\data',saves:[{slot:'SARC0001',provider:'player',version:2,supported:true,title:'自动保存'}]}}));
    assert.ok(legacy.includes('本机 VODKA'));
});

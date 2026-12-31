import {before,after,test} from 'node:test';
import assert from 'node:assert/strict';
import {createElement as h} from 'react';
import {renderToStaticMarkup as render} from 'react-dom/server';
import {createServer} from 'vite';

let server;
before(async()=>{server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',esbuild:{jsx:'automatic'}});});
after(async()=>{await server?.close();});
const noop=()=>{};
const source={id:'share',title:'GTA VI',platform:'pc',titleId:'GTA6',files:['SARC0001','SARC0002'],encodings:{SARC0001:'JSAV',SARC0002:'JSAV'}};
const slot=name=>({slot:name,provider:'player',version:3,supported:true,title:name});

test('guided PC import shows all-slot preview and blocks unmatched slots',async()=>{
    const {VodkaImportCard}=await server.ssrLoadModule('/src/features/vodka/VodkaImportCard.tsx');
    const props={bridged:true,busy:false,source,run:noop,call:noop,ready:noop,onBack:noop,folderPicker:null};
    const incomplete=render(h(VodkaImportCard,{...props,state:{folder:'selected',saves:[slot('SARC0001')]}}));
    assert.match(incomplete,/全部槽位匹配预览/);
    assert.match(incomplete,/未找到目标槽位/);
    assert.match(incomplete,/disabled="">生成副本并继续/);
    const complete=render(h(VodkaImportCard,{...props,state:{folder:'selected',saves:[slot('SARC0001'),slot('SARC0002')]}}));
    assert.doesNotMatch(complete,/未找到目标槽位/);
    assert.match(complete,/<button class="btn primary">生成副本并继续/);
    assert.match(complete,/原始存档不会在这一步被替换/);
    const ambiguous=render(h(VodkaImportCard,{...props,state:{folder:'selected',saves:[slot('SARC0001'),slot('SARC0002'),{...slot('SARC0001'),provider:'other'}]}}));
    assert.match(ambiguous,/目标不唯一/);
    assert.match(ambiguous,/disabled="">生成副本并继续/);
});

test('slot matching handles automatic slot aliases, duplicate sources and player boundaries',async()=>{
    const {matchVodkaSlots}=await server.ssrLoadModule('/src/features/vodka/wizard.ts');
    const saves=[slot('SARC0015'),{...slot('SARC0015'),provider:'other'},slot('SARC0002')];
    assert.equal(matchVodkaSlots(['memory.dat'],saves,'player')[0].target.slot,'SARC0015');
    assert.equal(matchVodkaSlots(['memory.dat'],saves,'')[0].issue,'ambiguous');
    assert.ok(matchVodkaSlots(['A/memory.dat','B/SARC0015'],saves,'player').every(row=>row.issue==='duplicate'));
    assert.equal(matchVodkaSlots(['SARC0099'],saves,'player')[0].issue,'missing');
});

test('replacement success is a closeable dialog with voluntary support, and partial results remain explicit',async()=>{
    const {PCSaveSuccessDialog}=await server.ssrLoadModule('/src/features/vodka/PCSaveSuccessDialog.tsx');
    const completed=[{record:'one',slot:'SARC0001',version:4,verified:true,backup:'original-backup'}];
    const done=render(h(PCSaveSuccessDialog,{onClose:noop,result:{total:1,completed,pending:[]}}));
    assert.match(done,/<dialog/);assert.match(done,/aria-labelledby="pc-result-title"/);
    assert.match(done,/存档替换完成/);assert.match(done,/https:\/\/support.q2.hk\//);
    assert.match(done,/如果 xcsave 帮到了你/);assert.match(done,/免费开源项目/);
    assert.match(done,/>完成<\/button>/);
    const partial=render(h(PCSaveSuccessDialog,{onClose:noop,result:{total:2,completed,pending:['two'],failed:'目标版本已变化'}}));
    assert.match(partial,/部分槽位尚未完成/);assert.match(partial,/1 \/ 2/);assert.match(partial,/目标版本已变化/);
    assert.doesNotMatch(partial,/存档替换完成|support.q2.hk/);
});

test('PC source choice starts compact and keeps target controls for the next step',async()=>{
    const {PCSavePage}=await server.ssrLoadModule('/src/pages/PCSavePage.tsx');
    const first=render(h(PCSavePage,{bridged:false,catalog:[],onShare:noop,onCommunity:noop,onRefresh:noop,onStop:noop,onStore:noop}));
    assert.match(first,/aria-current="step"/);assert.match(first,/选择来源/);assert.match(first,/确认目标/);assert.match(first,/编辑与替换/);
    assert.doesNotMatch(first,/pc-folder-picker|pc-match-list|预览并全部替换/);
    const imported=render(h(PCSavePage,{bridged:false,catalog:[],share:source,onShare:noop,onCommunity:noop,onRefresh:noop,onStop:noop,onStore:noop}));
    assert.match(imported,/2 个剧情槽位/);assert.match(imported,/此分享尚未写入/);
});

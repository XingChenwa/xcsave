import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {createServer} from 'vite';

// Reopening a background task has status only: it must still name the slots
// the user should load, including the autosave-only warning after completion.
test('background and completed transfers keep slot instructions without a preview', async () => {
    const hook = 'test-upload-state';
    const modules = 'test-upload-modules';
    const server = await createServer({configFile:false,server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',esbuild:{jsx:'automatic'},plugins:[{
            name:'upload-fixtures',enforce:'pre',
            resolveId(id,importer) {
                if (!importer?.endsWith('/components/UploadDialog.tsx')) return;
                if (id === '../hooks/usePS5Upload') return hook;
                if (id === '../game-modules') return modules;
            },
            load(id) {
                if (id === hook) return `export let fixture; export function setFixture(value){fixture=value;} export function usePS5Upload(){return fixture;}`;
                if (id === modules) return `export function moduleById(id){return id==='sample'?{slotLabels:{'memory.dat':'自动保存'},autosaveSlots:['memory.dat']}:undefined;}`;
            },
        }]});
    try {
        const {UploadDialog} = await server.ssrLoadModule('/src/components/UploadDialog.tsx');
        const {setFixture} = await server.ssrLoadModule(hook);
        for (const state of ['upload_waiting_console','upload_waiting_receipts','upload_complete']) {
            setFixture({loading:false,starting:false,preview:null,localError:'',
                status:{state,moduleId:'sample',changedSlots:['memory.dat'],changedSaveNames:['Encrypted-Slot-01'],name:'Living Room',changedImages:1}});
            const html = renderToStaticMarkup(h(UploadDialog,{open:true,packPath:'workspace',onClose(){}}));
            assert.match(html,/<strong>Encrypted-Slot-01<\/strong>/);
            assert.match(html,/memory.dat/);
            assert.match(html,/自动保存/);
            assert.match(html,/加载游戏/);
            assert.match(html,/Living Room/);
            if (state === 'upload_complete') {assert.match(html,/请加载自动保存槽查看/);assert.match(html,/upload-success-hero/);} else assert.doesNotMatch(html,/upload-success-hero/);
            assert.doesNotMatch(html,/确认并开始传回/);
        }
        setFixture({loading:false,preview:null,localError:'',status:{state:'upload_complete',message:'存档已成功传回 PS5（SaveNexus(CN) 回执待确认，请在存档服务中重试）'}});
        assert.match(renderToStaticMarkup(h(UploadDialog,{open:true,packPath:'workspace',onClose(){}})),/回执待确认/);
        setFixture({loading:false,preview:null,localError:'',status:{state:'upload_complete',changedSlots:['custom-slot']}});
        assert.match(renderToStaticMarkup(h(UploadDialog,{open:true,packPath:'workspace',onClose(){}})),/custom-slot/);
    } finally {await server.close();}
});

test('native status normalization preserves module and slots and supports older hosts', async () => {
    const bridge='test-upload-native';
    const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',plugins:[{
            name:bridge,enforce:'pre',resolveId(id,importer){
                if(id==='../bindings/xcsavebeta'&&importer?.endsWith('/src/api.ts'))return bridge;
            },load(id){if(id===bridge)return `export let fixture={}; export function setFixture(value){fixture=value}; export const Desktop={PS5UploadStatus:async()=>fixture};`;},
        }]});
    try {
        const {backend}=await server.ssrLoadModule('/src/api.ts');
        const {setFixture}=await server.ssrLoadModule(bridge);
        setFixture({state:'upload_complete',moduleId:'sample',changedSlots:['slot-a','slot-b'],changedSaveNames:['Encrypted-Slot-01']});
        const result=await backend.ps5UploadStatus();
        assert.equal(result.moduleId,'sample');
        assert.deepEqual(result.changedSaveNames,['Encrypted-Slot-01']);
        assert.deepEqual(result.changedSlots,['slot-a','slot-b']);
        setFixture({state:'idle'});
        assert.deepEqual((await backend.ps5UploadStatus()).changedSlots,[]);
        assert.deepEqual((await backend.ps5UploadStatus()).changedSaveNames,[]);
    }finally{await server.close();}
});


test('replacement preview shows the selected source progress rather than its package summary', async () => {
    const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',esbuild:{jsx:'automatic'}});
    try {
        const {SaveDialog}=await server.ssrLoadModule('/src/pages/SaveCommunity.tsx');
        const source={id:'source',title:'Game',titleId:'PPSA99999',slots:2,size:100,
            files:['slot-a/save.dat','slot-b/save.dat'],progress:'Combined summary',
            fileProgress:{'slot-a/save.dat':'Chapter 2','slot-b/save.dat':'Chapter 9'}};
        const html=renderToStaticMarkup(h(SaveDialog,{flow:{mode:'local',path:'workspace',intent:'replace',
            selection:{source,file:'slot-b/save.dat',batch:false,folder:''}},backups:[],close(){},published(){},workspace(){}}));
        assert.match(html,/<small>游戏进度 Chapter 9<\/small>/);
        assert.match(html,/slot-b\/save.dat/);
    } finally {await server.close();}
});


test('guided community save uses the fixed replacement target instead of standalone import', async () => {
    const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',esbuild:{jsx:'automatic'}});
    try {
        const {SaveDialog}=await server.ssrLoadModule('/src/pages/SaveCommunity.tsx');
        const source={id:'source',title:'Sample game',titleId:'PPSA12345',slots:1,size:4,files:['memory.dat'],encodings:{'memory.dat':'JSAV'}};
        const html=renderToStaticMarkup(h(SaveDialog,{flow:{mode:'use',intent:'ps5',item:{id:'shared',titleId:'PPSA12345'},selection:{source,file:'memory.dat',batch:false,folder:''}},targetDir:'/fixed/backup',targetTitleId:'PPSA12345',backups:[],close(){},published(){},workspace(){}}));
        assert.match(html,/来源文件/);
        assert.doesNotMatch(html,/将导入全部槽位和游戏文件/);
        assert.doesNotMatch(html,/连接 PS5 后继续/);
    } finally {await server.close();}
});

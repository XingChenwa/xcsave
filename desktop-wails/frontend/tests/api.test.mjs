import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'vite';

test('native cancellation only handles the expected late acknowledgement of a cancelled call', async () => {
    const server = await createServer({configFile:false, server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]}, appType:'custom'});
    try {
        const {cancelNativeCall, isExpectedNativeCancellation} = await server.ssrLoadModule('/src/lib/nativeCancellation.ts');
        let cancelled = 0;
        const call = {cancel() {cancelled++;}};
        const runtimeError = message => Object.assign(new Error(message), {name:'RuntimeError'});
        const late = (promise, cause) => Object.assign(new Error('late native error'), {name:'CancelledRejectionError',promise,cause});
        assert.equal(isExpectedNativeCancellation(late(call, runtimeError('context canceled'))), false);
        cancelNativeCall(call);
        assert.equal(cancelled, 1);
        assert.equal(isExpectedNativeCancellation(late(call, runtimeError('context canceled'))), true);
        assert.equal(isExpectedNativeCancellation(late({}, runtimeError('context canceled'))), false);
        assert.equal(isExpectedNativeCancellation(late(call, runtimeError('disk full'))), false);
        assert.equal(isExpectedNativeCancellation(late(call, runtimeError('context deadline exceeded'))), false);
        assert.equal(isExpectedNativeCancellation(runtimeError('context canceled')), false);
    } finally {await server.close();}
});

test('backup requests honour abort before starting and remove the abort handler on completion', async () => {
    const bridge = 'xc-backup-cancellation';
    const server = await createServer({configFile:false, server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]}, appType:'custom', plugins:[{
            name:bridge,enforce:'pre',
            resolveId(id,importer) {if(id==='../bindings/xcsavebeta'&&importer?.endsWith('/src/api.ts'))return bridge;},
            load(id) {if(id===bridge)return `
                export const calls=[];
                export const Desktop={DecryptPS5Backup(...args){
                    let resolve,reject;
                    const job=new Promise((a,b)=>{resolve=a;reject=b});
                    const call={args,resolve,reject,job,cancelled:0};
                    job.cancel=()=>{call.cancelled++;reject(new Error('context canceled'))};
                    calls.push(call);return job;
                }};`;
            },
        }]});
    try {
        const {backend} = await server.ssrLoadModule('/src/api.ts');
        const {calls} = await server.ssrLoadModule(bridge);
        const aborted = new AbortController();aborted.abort();
        await assert.rejects(backend.decryptPS5Backup('id','all','','',aborted.signal), {name:'AbortError'});
        assert.equal(calls.length, 0);
        const active = new AbortController();
        const pending = backend.decryptPS5Backup('id','game','TITLE','',active.signal);
        const rejection = assert.rejects(pending, /context canceled/);
        active.abort();await rejection;
        assert.deepEqual(calls[0].args, ['id','game','TITLE','']);
        assert.equal(calls[0].cancelled, 1);
        const completed = new AbortController();
        const result = backend.decryptPS5Backup('id','all','','',completed.signal);
        calls[1].resolve({id:'new-backup'});
        assert.equal((await result).id, 'new-backup');
        completed.abort();
        assert.equal(calls[1].cancelled, 0);
    } finally {await server.close();}
});

test('paged editor keeps revisions, page cursors and opaque catalogue IDs intact across the native bridge', async()=>{
 const bridge='xc-paged-editor-boundary';
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',plugins:[{name:bridge,enforce:'pre',resolveId(id,importer){if(id==='../bindings/xcsavebeta'&&importer?.endsWith('/src/api.ts'))return bridge},load(id){if(id===bridge)return `export const calls=[];export const Desktop=new Proxy({},{get:(_,key)=>async(...args)=>{calls.push([key,...args]);return {revision:'next'};}});`}}]});
 try {const {backend}=await server.ssrLoadModule('/src/api.ts');const {calls}=await server.ssrLoadModule(bridge);const query={categoryId:'slot.stats',offset:23720,limit:40,search:'全目录',params:{detail:'opaque'}};const instruction={workspaceId:'work',revision:'rev-2',query,rowId:'r23759',actionId:'add',values:{model:'18446744073709551615'}};
  await backend.moduleEditorPage('module','session',query);assert.deepEqual(calls.at(-1),['ModuleEditorPage','module','session',query]);
  await backend.moduleEditorAction('module','session',instruction);assert.deepEqual(calls.at(-1),['ModuleEditorAction','module','session',instruction]);
  await backend.moduleEditorOptions('module','session',{...instruction,fieldId:'model',search:'全部',offset:200});assert.equal(calls.at(-1).at(-1).offset,200);assert.equal(calls.at(-1).at(-1).revision,'rev-2');
  await backend.saveModuleEditor('module','session','rev-3');assert.deepEqual(calls.at(-1),['SaveModuleEditor','module','session','rev-3']);
 }finally{await server.close()}
});

test('single and batch imports pass explicit conversion choice to native code, defaulting to off', async () => {
    const bridge='xc-conversion-boundary';
    const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',plugins:[{
        name:bridge,enforce:'pre',resolveId(id,importer){if(id==='../bindings/xcsavebeta'&&importer?.endsWith('/src/api.ts'))return bridge;},
        load(id){if(id===bridge)return `export const calls=[];export const Desktop=new Proxy({ReplaceSaveFileWithConversion:async(...args)=>{calls.push(args);return 'single';},ReplaceSaveBatchWithConversion:async(...args)=>{calls.push(args);return 'batch';}},{get:(target,key)=>target[key]||(()=>Promise.resolve({}))});`;},
    }]});
    try {
        const {backend}=await server.ssrLoadModule('/src/api.ts');const {calls}=await server.ssrLoadModule(bridge);
        assert.equal(await backend.replaceSaveFile('ws','memory.dat','digest','source','SARC0012'),'single');
        assert.equal(calls.at(-1).at(-1),false);
        await backend.replaceSaveFile('ws','memory.dat','digest','source','SARC0012',true);
        assert.deepEqual(calls.at(-1),['ws','memory.dat','digest','source','SARC0012',true]);
        const targets=[{path:'image-000/slot/memory.dat',digest:'old'}];
        await backend.replaceSaveBatch('ws','source','',targets);
        assert.equal(calls.at(-1).at(-1),false);
        await backend.replaceSaveBatch('ws','source','',targets,true);
        assert.deepEqual(calls.at(-1),['ws','source','',targets,true]);
    } finally {await server.close();}
});

test('the native return API preserves timing and verification choice through normalization', async () => {
    const bridge = 'xc-native-return-test';
    const server = await createServer({
        configFile: false,
        server: {middlewareMode: true, hmr: false},
        optimizeDeps: {noDiscovery: true, entries: []},
        appType: 'custom',
        plugins: [{
            name: 'native-return-boundary',
            enforce: 'pre',
            resolveId(id, importer) {
                if (id === '../bindings/xcsavebeta' && importer?.endsWith('/src/api.ts')) return bridge;
            },
            load(id) {
                if (id !== bridge) return;
                return `
                    const raw = {
                        state: 'upload_verifying',startedAt:1800000000000,phaseStartedAt:1800000001000,
                        verifyRoundTrip:true,encryptionPhase:'processing',encryptionTotal:1
                    };
                    export const Desktop = new Proxy({
                        PS5UploadStatus:async()=>raw,
                        StartPS5Upload:async(path,token,verify)=>({
                            ...raw,verifyRoundTrip:verify,
                            name:path==='workspace'&&token==='confirmed'?'called-with-confirmation':'bad-arguments'
                        }),
                        LibraryProgress:async()=>({
                            active:true,kind:'decrypt',phase:'downloading',startedAt:raw.startedAt,
                            phaseStartedAt:raw.phaseStartedAt,downloadedBytes:512,downloadTotalBytes:1024
                        })
                    }, {get:(target,name)=>target[name]||(()=>Promise.resolve({}))});
                `;
            },
        }],
    });
    try {
        const {backend} = await server.ssrLoadModule('/src/api.ts');
        const current = await backend.ps5UploadStatus();
        assert.equal(current.startedAt, 1800000000000);
        assert.equal(current.phaseStartedAt, 1800000001000);
        assert.equal(current.verifyRoundTrip, true);
        assert.equal(current.encryptionPhase, 'processing');
        for (const selected of [false, true]) {
            const started = await backend.startPS5Upload('workspace','confirmed',selected);
            assert.equal(started.name,'called-with-confirmation');
            assert.equal(started.verifyRoundTrip,selected);
            assert.equal(started.startedAt,current.startedAt);
        }
        const library = await backend.libraryProgress();
        assert.equal(library.phase,'downloading');
        assert.equal(library.downloadedBytes,512);
        assert.equal(library.downloadTotalBytes,1024);
    } finally {
        await server.close();
    }
});

test('a cancelled module confirmation never reaches the native stop method', async () => {
    const bridge='xc-desktop-stop-guard';
    const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},
        optimizeDeps:{noDiscovery:true,entries:[]},appType:'custom',plugins:[{
            name:bridge,enforce:'pre',
            resolveId(id,importer){if(id==='../bindings/xcsavebeta'&&importer?.endsWith('/src/api.ts'))return bridge;},
            load(id){if(id===bridge)return `export const calls=[];export const Desktop=new Proxy({StopExternalModule:async id=>{calls.push(id);return {id,running:false};}},{get:(object,key)=>object[key]||(()=>Promise.resolve({}))});`;},
        }],
    });
    let dialogs,state;
    try {
        const {backend}=await server.ssrLoadModule('/src/api.ts');
        ({calls:globalThis.__stopCalls}=await server.ssrLoadModule(bridge));
        dialogs=await server.ssrLoadModule('/src/lib/desktopDialogs.ts');
        state=await server.ssrLoadModule('/src/features/module-ui/sessionState.ts');
        state.formSessions.set('editor:working',{dirty:true,saving:false});
        const cancelled=backend.stopExternalModule('editor');
        assert.equal(globalThis.__stopCalls.length,0);
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,false);
        assert.equal(await cancelled,false);
        assert.equal(globalThis.__stopCalls.length,0);
        const approved=backend.stopExternalModule('editor');
        dialogs.finishDesktopDialog(dialogs.getDesktopDialog().id,true);
        assert.equal(await approved,true);
        assert.deepEqual(globalThis.__stopCalls,['editor']);
    } finally {
        state?.formSessions.clear();dialogs?.cancelDesktopDialogs();delete globalThis.__stopCalls;
        await server.close();
    }
});

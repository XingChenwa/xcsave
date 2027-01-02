import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'vite';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';

test('import target preserves the selected console and never substitutes an offline selection',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
 try{
  const {preferredImportConsole}=await server.ssrLoadModule('/src/hooks/usePS5ImportTarget.ts');
  const first={hostId:'001122334455',name:'Other PS5'},selected={hostId:'aabbccddeeff',name:'My PS5'};
  assert.equal(preferredImportConsole([first,selected],'AABBCCDDEEFF'),selected);
  assert.equal(preferredImportConsole([first],'aabbccddeeff'),null);
  assert.equal(preferredImportConsole([first,selected],''),null);
  assert.equal(preferredImportConsole([selected],''),selected);
 }finally{await server.close();}
});

test('direct import names target-user selection and keeps import behind an explicit action',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
 try{
  const {TransferDialog}=await server.ssrLoadModule('/src/components/TransferDialog.tsx');
  const html=renderToStaticMarkup(h(TransferDialog,{status:{state:'ready',hostId:'aabbccddeeff',users:[{id:'user-a',name:'Player One',saveCount:1}],saves:[{owner:'user-a',titleId:'PPSA12345',titleName:'Example game',size:4}]},console:{name:'My PS5',hostId:'aabbccddeeff',host:'192.168.1.50'},targetTitleId:'PPSA12345',canRetry:true,busy:false,onCancel(){},onRetry(){},onClose(){},onDirectImport(){}}));
  assert.match(html,/aria-label="选择目标用户"/);
  assert.match(html,/Player One/);assert.match(html,/My PS5/);assert.match(html,/导入到这台 PS5/);
  assert.doesNotMatch(html,/配对并选择目标用户/);
 }finally{await server.close();}
});


test('linked library saves return directly while unbound imports keep target selection',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
 try{
  const {libraryPS5ReturnPlan}=await server.ssrLoadModule('/src/features/ps5-workflow/return-target.ts');
  const linked={localOnly:false,hostId:'aabbccddeeff',owner:'user-b',hasWorkspace:true,workspacePath:'/linked/workspace',downloadDir:'/linked/backup'};
  assert.deepEqual(libraryPS5ReturnPlan(linked),{mode:'return',path:'/linked/workspace'});
  assert.deepEqual(libraryPS5ReturnPlan({...linked,localOnly:true}),{mode:'import',path:'/linked/workspace'});
  assert.equal(libraryPS5ReturnPlan({...linked,hostId:''}).mode,'import');
  assert.equal(libraryPS5ReturnPlan({...linked,owner:''}).mode,'import');
  assert.deepEqual(libraryPS5ReturnPlan({...linked,hasWorkspace:false,workspacePath:'',hasImported:true,importedPath:'/linked/local/imported.zip'}),{mode:'return',path:'/linked/local/imported.zip'});
 }finally{await server.close();}
});

import {test} from 'node:test';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import assert from 'node:assert/strict';
import {createServer} from 'vite';
import vue from '@vitejs/plugin-vue';
import {createSSRApp} from 'vue';
import {renderToString} from 'vue/server-renderer';

for (const [platform, enabled] of [['MacIntel',false],['Win32',true]]) {
 test(`PC save navigation and routes on ${platform}`,async()=>{
  const descriptor=Object.getOwnPropertyDescriptor(globalThis,'navigator');
  Object.defineProperty(globalThis,'navigator',{configurable:true,value:{platform,userAgent:platform==='MacIntel'?'Macintosh':'Windows NT',maxTouchPoints:0}});
  const server=await createServer({configFile:false,plugins:[vue()],server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
  try {
   const flags=await server.ssrLoadModule('/src/lib/platform.ts');
   assert.equal(flags.pcSavesEnabled,enabled);
   const {WindowControls}=await server.ssrLoadModule('/src/components/layout/WindowControls.tsx');
   const controls=renderToStaticMarkup(h(WindowControls,{controls:{available:true,maximized:false,close(){},minimize(){},toggleMaximise(){}}}));
   assert.equal(controls.includes('is-mac'),!enabled);
   for(const label of ['关闭','最小化','最大化'])assert.ok(controls.includes(label));
   const routes=await server.ssrLoadModule('/src/lib/routes.ts');
   assert.equal(routes.parseRouteHash('#/pc?module=demo').name,enabled?'pc':'workbench');
   assert.equal(routes.routeToHash({name:'pc'}),enabled?'#/pc':'#/workbench');
   assert.equal(Boolean(routes.parseRouteHash('#/community?pc=1').pc),enabled);
   const {supportsPCSave}=await server.ssrLoadModule('/src/game-modules/workspaces.ts');
   assert.equal(supportsPCSave({kind:'external',platforms:['pc'],pcEditorTitle:'GTA6'}),enabled);
   const {default:Rail}=await server.ssrLoadModule('/src/components/layout/RailView.vue');
   const noop=()=>{};
   const rail=await renderToString(createSSRApp(Rail,{model:{active:'workbench',badges:{},status:{},signedIn:false,select:noop,account:noop,mount:noop}}));
   assert.equal(rail.includes('PC 存档'),enabled);
   assert.match(rail,/存档库/);
   const {default:Workbench}=await server.ssrLoadModule('/src/features/workbench/Workbench.vue');
   const model={catalog:[],bridged:true,busyOpen:false,opened:null,recent:[],backups:[],icons:{},language:'zh-CN',status:null,settings:null,loading:false,error:'',refresh:noop,onOpenPC:noop,onOpenSaves:noop,onOpenLibrary:noop,onOpenDevices:noop,onOpenStore:noop,onOpenSettings:noop};
   const workbench=await renderToString(createSSRApp(Workbench,{model}));
   assert.equal(workbench.includes('PC 存档'),enabled);
   assert.match(workbench,/从 PS5 下载/);
  } finally {
   await server.close();
   if(descriptor)Object.defineProperty(globalThis,'navigator',descriptor);else delete globalThis.navigator;
  }
 });
}

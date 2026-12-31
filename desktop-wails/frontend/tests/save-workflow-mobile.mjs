import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {readFile,mkdir} from 'node:fs/promises';
import {createServer} from 'vite';
const {chromium,expect}=createRequire(new URL('../../../module-server/console/package.json',import.meta.url))('@playwright/test');
const base=await readFile(new URL('./desktop-ui.mjs',import.meta.url),'utf8');
const flow=await readFile(new URL('./save-workflow-ui.mjs',import.meta.url),'utf8');
const baseFixture=base.slice(base.indexOf('function hostFixture(backend)'));
const workflowFixture=flow.slice(flow.indexOf('function workflowFixture(backend)'));
const out=new URL('../../../dist/save-workflow-previews-1033/',import.meta.url);
await mkdir(out,{recursive:true});
const server=await createServer({server:{host:'127.0.0.1',port:0,hmr:false}});
let browser;
try{
 await server.listen();
 const origin='http://127.0.0.1:'+server.httpServer.address().port;
 browser=await chromium.launch({channel:'msedge',headless:true});
 for(const platform of ['android','ios']){
  const page=await browser.newPage({viewport:{width:390,height:844},locale:'zh-CN',hasTouch:true});
  const errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.addInitScript(os=>{
   Object.defineProperty(navigator,'userAgent',{value:os==='android'?'Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36':'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0) AppleWebKit/605.1.15'});
   Object.defineProperty(navigator,'platform',{value:os==='android'?'Linux armv8l':'iPhone'});
  },platform);
  await page.route('**/*',async route=>{
   const u=new URL(route.request().url());if(u.origin!==origin)return route.abort();
   if(u.pathname!=='/src/api.ts')return route.continue();
   const r=await route.fetch();return route.fulfill({response:r,body:(await r.text())+'\n;('+baseFixture+')(backend);\n;('+workflowFixture+')(backend);'});
  });
  for(const view of ['saves','devices']){
   await page.goto(origin+'/#/'+view);
   await expect(page.locator(view==='saves'?'.workflow-backup-item':'.devices-console')).toHaveCount(view==='saves'?6:2);
   for(const width of [320,390,768]){
    await page.setViewportSize({width,height:844});
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),platform+' '+view+' overflow at '+width);
   }
   await page.setViewportSize({width:390,height:844});
   await page.screenshot({path:new URL(platform+'-'+view+'.png',out).pathname.replace(/^\/(\w:)/,'$1')});
  }
  assert.deepEqual(errors,[]);
  console.log(platform+': save library and device layouts passed at 320/390/768');
  await page.close();
 }
}finally{await browser?.close();await server.close();}


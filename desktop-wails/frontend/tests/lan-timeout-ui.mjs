import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {readFile,mkdir} from 'node:fs/promises';
import {createServer} from 'vite';
const {chromium,expect}=createRequire(new URL('../../../module-server/console/package.json',import.meta.url))('@playwright/test');
const base=await readFile(new URL('./desktop-ui.mjs',import.meta.url),'utf8');
const flow=await readFile(new URL('./save-workflow-ui.mjs',import.meta.url),'utf8');
const baseFixture=base.slice(base.indexOf('function hostFixture(backend)'));
const workflowFixture=flow.slice(flow.indexOf('function workflowFixture(backend)'));
const out=new URL('../../../dist/local-network-previews-1034/',import.meta.url);
await mkdir(out,{recursive:true});
const server=await createServer({server:{host:'127.0.0.1',port:0,hmr:false}});
let browser;
try{
 await server.listen();
 const origin='http://127.0.0.1:'+server.httpServer.address().port;
 browser=await chromium.launch({channel:'msedge',headless:true});
 for(const os of ['windows','darwin'])for(const locale of ['zh-CN','en']){
  const page=await browser.newPage({viewport:{width:1280,height:1000},locale});
  const errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.addInitScript(os=>{
   Object.defineProperty(navigator,'platform',{value:os==='darwin'?'MacIntel':'Win32'});
   if(os==='darwin')Object.defineProperty(navigator,'maxTouchPoints',{value:0});
  },os);
  await page.route('**/*',async route=>{
   const u=new URL(route.request().url());if(u.origin!==origin)return route.abort();
   if(u.pathname!=='/src/api.ts')return route.continue();
   const r=await route.fetch();
   return route.fulfill({response:r,body:(await r.text())+'\n;('+baseFixture+')(backend);\n;('+workflowFixture+')(backend);\n;('+timeoutFixture.toString()+')(backend);'});
  });
  await page.goto(origin+'/#/devices');
  await expect(page.locator('.workflow-next-button')).toHaveText(locale==='en'?'Read save list':'读取存档列表');
  await page.evaluate(os=>{window._wails=window._wails||{};window._wails.environment={OS:os,Arch:'amd64',Debug:false};},os);
  await page.locator('.workflow-next-button').click();
  const help=page.locator('.transfer-dialog .local-network-access');
  await expect(help).toBeVisible();
  await expect(help.locator('.local-network-diagnosis strong')).toHaveText(locale==='en'?'Console response timed out':'主机响应超时');
  await expect(help.locator('.local-network-diagnosis')).toContainText('TCP');
  await expect(help.getByRole('button',{name:locale==='en'?'Allow local network access':'允许局域网访问',exact:true})).toBeEnabled();
  if(os==='darwin')await expect(help.getByRole('button',{name:locale==='en'?'Incoming connection settings':'传入连接设置',exact:true})).toBeVisible();
  await page.screenshot({path:new URL(os+'-'+locale+'-read-timeout.png',out).pathname.replace(/^\/(\w:)/,'$1')});
  for(const width of [390,720,1280]){
   await page.setViewportSize({width,height:1000});
   assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'timeout dialog page overflow '+width);
   assert(await help.evaluate(node=>node.scrollWidth<=node.clientWidth+1),'timeout helper overflow '+width);
  }
  assert.deepEqual(errors,[]);
  console.log(os+' '+locale+': real transfer dialog exposes TCP read-timeout help and scoped permission actions');
  await page.close();
 }
}finally{await browser?.close();await server.close();}

function timeoutFixture(backend){
 window.workflowFixture.authorized=true;
 backend.appInfo=async()=>({version:'1.0.34'});
 backend.startPS5Transfer=async()=>{throw new Error('无法连接 PS5 控制通道：read tcp4 192.168.31.33:58286->192.168.31.125:1004: i/o timeout');};
}

import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {createServer} from 'vite';

test('failed app updates offer fixed GitHub and QQ recovery without accelerator URLs',async()=>{
 const fixture='test-update-recovery-state';
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'},plugins:[{name:fixture,enforce:'pre',resolveId(id,importer){if(id==='./ModuleTransferProvider'&&importer?.endsWith('/AppUpdateCard.tsx'))return fixture;},load(id){if(id===fixture)return `export function useModuleTransfer(){return {channel:'stable',update:{available:true,release:{version:'1.0.95',size:4}},status:{kind:'app',state:'failed',version:'1.0.95',message:'下载未完成',error:'自动下载更新暂时不可用'},checking:false,busy:false,checkedAt:0}}`;}}]});
 try{
  const {AppUpdateCard}=await server.ssrLoadModule('/src/features/module-store/AppUpdateCard.tsx');
  const html=renderToStaticMarkup(h(AppUpdateCard,{bridged:true,currentVersion:'1.0.94'}));
  assert.match(html,/https:\/\/github.com\/XingChenwa\/xcsave\/releases\/tag\/v1.0.95/);
  assert.match(html,/https:\/\/qm.qq.com\/q\/nJ9rKw3tcW/);
  assert.match(html,/752968020/);assert.match(html,/复制下载地址/);assert.doesNotMatch(html,/ghfast.top/);
  const {UpdateDownloadHelp,isUpdateDownloadFailure,updateDownloadFailureText}=await server.ssrLoadModule('/src/features/module-store/UpdateDownloadHelp.tsx');
  const invalid=renderToStaticMarkup(h(UpdateDownloadHelp,{bridged:false,version:'https://private.invalid'}));
  assert.match(invalid,/releases\/latest/);assert.doesNotMatch(invalid,/private.invalid/);
  const old='更新下载线路均未成功，请稍后重试：Get https://ghfast.top/package: 下载地址不能指向内网或本机';
  assert.equal(isUpdateDownloadFailure(old),true);assert.doesNotMatch(updateDownloadFailureText(old),/ghfast|内网/);
  assert.equal(isUpdateDownloadFailure('存档服务返回 HTTP 401'),false);
 }finally{await server.close();}
});

import {test} from 'node:test';import assert from 'node:assert/strict';
import {createServer} from 'vite';import {createElement as h} from 'react';import {renderToStaticMarkup} from 'react-dom/server';

test('xcsave login keeps a copyable link while waiting or after a transient network error',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
 try{
  const {LoginPage}=await server.ssrLoadModule('/src/pages/LoginPage.tsx');
  const link='https://xcsave.fun/auth/browser/'+'c'.repeat(43);
  const html=renderToStaticMarkup(h(LoginPage,{starting:false,waiting:true,error:'Temporary network failure',loginInfo:{browserUrl:link,browserOpened:false,loginId:'public-id',expiresAt:9999999999,interval:3},onLogin(){},onCancelLogin(){}}));
  assert.ok(html.includes(link));assert.match(html,/复制登录链接/);assert.match(html,/打开登录页/);assert.match(html,/readonly/i);assert.match(html,/Temporary network failure/);assert.doesNotMatch(html,/使用杂鱼账号登录/);
  const failed=renderToStaticMarkup(h(LoginPage,{starting:false,waiting:false,error:'无法连接账号中心',onLogin(){},onCancelLogin(){}}));
  assert.match(failed,/当前没有可用的客户端登录链接/);assert.doesNotMatch(failed,/aria-label="登录链接"/);
 }finally{await server.close();}
});

test('both save services expose their browser authorization link for manual copy',async()=>{
 const hook='test-browser-link-service';
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'},plugins:[{name:hook,enforce:'pre',resolveId(id,importer){if(id==='../hooks/useGarlicSaves'&&importer?.endsWith('/SaveServiceCard.tsx'))return hook;},load(id){if(id===hook)return `export let fixture;export function setFixture(v){fixture=v}export function useGarlicSaves(){return fixture}`;}}]});
 try{
  const {SaveServiceCard}=await server.ssrLoadModule('/src/components/SaveServiceCard.tsx'),{setFixture}=await server.ssrLoadModule(hook);
  for(const provider of ['moon','garlic']){
   const url=(provider==='moon'?'https://notgot.xyz/device':'https://garlicsaves.com/device')+'#user_code=SAMPLE';
   setFixture({status:{provider,signedIn:false},waiting:true,checking:false,starting:false,authError:'Temporary network failure',authStart:{verificationUrl:url,userCode:'SAMPLE',expiresAt:9999999999,browserOpened:false}});
   const html=renderToStaticMarkup(h(SaveServiceCard,{bridged:true}));
   assert.ok(html.includes(url));assert.match(html,/复制授权链接/);assert.match(html,/打开授权页/);assert.match(html,/Temporary network failure/);assert.match(html,/readonly/i);
  }
 }finally{await server.close();}
});


test('public first-party artwork retries only on the fixed website gateway',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom',esbuild:{jsx:'automatic'}});
 try{
  const {officialArtworkFallback}=await server.ssrLoadModule('/src/components/ContentArtwork.tsx');
  for(const path of ['artwork/item/cover','game-icons/PPSA12345','avatars/user/hash'])assert.equal(officialArtworkFallback('https://api.xcsave.fun/v2/'+path),'https://xcsave.fun/client-api/v2/'+path);
  for(const url of ['https://other.test/v2/artwork/item/cover','http://api.xcsave.fun/v2/artwork/item/cover','https://api.xcsave.fun:444/v2/artwork/item/cover','https://api.xcsave.fun/v2/auth/browser/ticket','https://api.xcsave.fun/v2/downloads/key','https://api.xcsave.fun/v2/artwork/item/cover?token=private','https://user:password@api.xcsave.fun/v2/artwork/item/cover'])assert.equal(officialArtworkFallback(url),'');
 }finally{await server.close();}
});

import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'vite';

test('website module destinations survive routing and reload without becoming executable URLs',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom'});
 try{
  const {parseRouteHash,routeToHash}=await server.ssrLoadModule('/src/lib/routes.ts');
  const route={name:'library',view:'store',platform:'all',module:'story-editor'};
  assert.deepEqual(parseRouteHash(routeToHash(route)),route);
  for(const value of ['https://other.example/p.zip','../local','story-editor?run=1','', 'x'.repeat(49)]){
   assert.equal(parseRouteHash('#/library?view=store&module='+encodeURIComponent(value)).module,undefined);
  }
  assert.equal(parseRouteHash('#/library?module=story-editor').module,undefined);
  const save={name:'community',save:'a'.repeat(48)};
  assert.deepEqual(parseRouteHash(routeToHash(save)),save);
  assert.equal(parseRouteHash('#/community?save=../local').save,undefined);
 }finally{await server.close()}
});

test('guided save has its own stable page and navigation identity',async()=>{
 const server=await createServer({configFile:false,server:{middlewareMode:true,hmr:false},optimizeDeps:{noDiscovery:true},appType:'custom'});
 try{
  const {parseRouteHash,routeToHash,railForRoute}=await server.ssrLoadModule('/src/lib/routes.ts');
  const route={name:'guided-save'};
  assert.equal(routeToHash(route),'#/guided-save');
  assert.deepEqual(parseRouteHash(routeToHash(route)),route);
  assert.equal(railForRoute(route),'guided-save');
  assert.deepEqual(parseRouteHash('#/devices'),{name:'devices'});
 }finally{await server.close();}
});

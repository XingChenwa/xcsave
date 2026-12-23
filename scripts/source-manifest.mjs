import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {readFileSync,writeFileSync} from 'node:fs';
import {fileURLToPath} from 'node:url';
import {resolve} from 'node:path';

const root=fileURLToPath(new URL('../',import.meta.url));
const path=resolve(root,'SOURCE_MANIFEST.json');
const previous=JSON.parse(readFileSync(path,'utf8'));
const main=readFileSync(resolve(root,'main.go'),'utf8');
const sourceSnapshot=/const sourceSnapshot = "([^"]+)"/.exec(main)[1];
const version=/const publicVersion = "([^"]+)"/.exec(main)[1];
const config=readFileSync(resolve(root,'frontend/src/public-config.ts'),'utf8');
if(!config.includes(`export const sourceSnapshot='${sourceSnapshot}';`))throw Error('Frontend and Go source snapshots differ');
const names=[...new Set(execFileSync('git',['ls-files','--cached','--others','--exclude-standard','-z'],{cwd:root,encoding:'utf8'}).split('\0').filter(name=>name&&name!=='SOURCE_MANIFEST.json'&&!name.startsWith('frontend/dist/')))].sort();
const files=names.map(file=>{
 const original=readFileSync(resolve(root,file));let bytes=original;
 if(!original.includes(0)){
  try{bytes=Buffer.from(new TextDecoder('utf-8',{fatal:true}).decode(original).replace(/\r\n/g,'\n'));}catch{}
 }
 return {file,bytes:bytes.length,sha256:createHash('sha256').update(bytes).digest('hex')};
});
const manifest={...previous,version,sourceSnapshot,hashEncoding:'UTF-8 text uses LF line endings; binary files use original bytes',includedScope:['general UI','local themes','ordinary file management','module transport SDK and demonstration','developer documentation'],files};
if(process.argv.includes('--check')){
 if(previous.version!==version||previous.sourceSnapshot!==sourceSnapshot||JSON.stringify(previous.files)!==JSON.stringify(files))throw Error('Source manifest is stale; run node scripts/source-manifest.mjs');
 console.log(`Source manifest OK: ${version}; ${files.length} files`);
}else{
 manifest.updatedAt=new Date().toISOString();
 writeFileSync(path,JSON.stringify(manifest,null,2)+'\n');
 console.log(`Updated source manifest: ${version}; ${files.length} files`);
}

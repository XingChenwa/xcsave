import {test} from 'node:test';
import assert from 'node:assert/strict';
import {parseTheme,resolveTheme,readTheme,defaultTheme} from '../src/theme.ts';
test('theme colors and text labels remain ordinary validated data',()=>{
 const input={...defaultTheme,name:'Blue notes',mode:'dark',colors:{accent:'#abcdef'},texts:{files:'My files'}};
 const theme=parseTheme(input);assert.equal(resolveTheme(theme,false).accent,'#abcdef');assert.equal(theme.texts.files,'My files');
 assert.equal(resolveTheme(theme,false).bg,'#10151f');assert.equal(input.name,'Blue notes');
});
test('URLs, CSS, script-like color values and unknown text keys are rejected',()=>{
 for(const colors of [{accent:'url(https://example.invalid)'},{accent:'red;display:none'},{unknown:'#aabbcc'}])assert.throws(()=>parseTheme({...defaultTheme,colors}));
 assert.throws(()=>parseTheme({...defaultTheme,texts:{html:'<script>'}}));
 assert.throws(()=>parseTheme({...defaultTheme,backgroundImage:'https://example.invalid/a.png'}));
 assert.throws(()=>parseTheme({...defaultTheme,backgroundImage:'data:image/svg+xml,<svg/>'}));
});
test('local PNG data can be exported without external requests',()=>{
 const image='data:image/png;base64,'+btoa('\x89PNG\r\n\x1a\nabcdefgh');
 const theme=parseTheme({...defaultTheme,backgroundImage:image});assert.equal(theme.backgroundImage,image);
 assert.throws(()=>parseTheme({...defaultTheme,backgroundImage:'data:image/png;base64,'+btoa('invalid data')}));
});
test('corrupt or blocked local storage falls back to a usable default',()=>{
 assert.equal(readTheme({getItem:()=>'{bad'}).mode,'system');
 assert.equal(readTheme({getItem:()=>{throw Error('blocked');}}).name,'xcsave');
});

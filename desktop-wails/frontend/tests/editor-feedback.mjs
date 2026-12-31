// UI-only regression: all responses below are synthetic and contain no save data.
import {createServer} from 'vite';
import {createRequire} from 'node:module';
import {strict as assert} from 'node:assert';
import {mkdir, writeFile, unlink} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';

const {chromium} = createRequire(new URL('../../../module-server/console/package.json', import.meta.url))('playwright');
const server = await createServer({cacheDir: 'node_modules/.vite-editor-feedback', server: {host: '127.0.0.1', port: 0, strictPort: false, hmr: false}});
const output = new URL('../../../dist/.editor-feedback-11517/', import.meta.url);
const fixturePath = new URL('.editor-feedback-fixture.jsx', import.meta.url);
await mkdir(output, {recursive: true});
let browser;
let fixtureCreated = false;
try {
    await writeFile(fixturePath, entrySource(), {flag: 'wx'});
    fixtureCreated = true;
    await server.listen();
    const origin = 'http://127.0.0.1:' + server.httpServer.address().port;
    browser = await chromium.launch({channel: 'msedge', headless: true});
    const page = await browser.newPage({viewport: {width: 1280, height: 860}, locale: 'zh-CN'});
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route(origin + '/feedback-test', route => route.fulfill({contentType: 'text/html', body: '<html><body><div id="root"></div><script type="module" src="/tests/.editor-feedback-fixture.jsx"></script></body></html>'}));
    await page.goto(origin + '/feedback-test');
    await page.getByRole('button', {name: 'Hook test'}).waitFor();
    await page.getByRole('button', {name: 'Hook test'}).click();
    await page.getByRole('button', {name: '停止等待', exact: true}).click();
    await page.getByRole('alert').filter({hasText: '已停止等待'}).waitFor();
    assert.equal(await page.getByRole('button', {name: '重新读取状态'}).isDisabled(), true);
    await page.evaluate(() => window.resolveSynthetic({title: 'late result'}));
    await page.getByRole('button', {name: '重新读取状态'}).waitFor({state: 'visible'});
    await page.waitForFunction(() => !document.querySelector('.module-read-feedback button').disabled);
    assert.equal(await page.getByText('late result', {exact: true}).count(), 0);

    await page.getByRole('button', {name: 'Timeout test'}).click();
    await page.getByRole('alert').filter({hasText: '等待结果超时'}).waitFor();
    assert.equal(await page.getByRole('button', {name: '重新读取状态'}).isDisabled(), true);
    await page.evaluate(() => window.rejectSynthetic(new Error('late rejection')));
    await page.waitForFunction(() => !document.querySelector('.module-read-feedback button').disabled);
    assert.match(await page.getByRole('alert').innerText(), /等待结果超时/);

    await page.getByRole('button', {name: 'Failed page'}).click();
    await page.getByRole('alert').filter({hasText: 'synthetic read failure'}).waitFor();
    assert.equal(await page.getByText('所有修改已保存', {exact: true}).count(), 0);
    await page.getByText('保存状态尚未确认', {exact: true}).waitFor();
    assert.equal(await page.getByRole('button', {name: '传回 PS5', exact: true}).isDisabled(), true);
    assert.equal(await page.getByRole('button', {name: '保存全部', exact: true}).isDisabled(), true);
    await page.screenshot({path: fileURLToPath(new URL('synthetic-page-error.png', output))});

    await page.getByRole('button', {name: 'Pending page'}).click();
    assert.equal(await page.getByText('所有修改已保存', {exact: true}).count(), 0);
    await page.getByRole('button', {name: '停止等待', exact: true}).click();
    await page.getByRole('alert').filter({hasText: '已停止等待'}).waitFor();
    await page.evaluate(() => window.resolveSynthetic(window.syntheticPage));
    assert.equal(await page.getByText('所有修改已保存', {exact: true}).count(), 0);

    await page.getByRole('button', {name: 'Ready page'}).click();
    await page.getByText('Synthetic row', {exact: true}).waitFor();
    await page.getByText('所有修改已保存', {exact: true}).waitFor();
    assert.deepEqual(errors, []);
    console.log('Synthetic UI checks passed: cancellation, timeout, ignored late responses, unavailable save state, disabled actions, successful read.');
} finally {
    await browser?.close();
    await server.close();
    if (fixtureCreated) await unlink(fixturePath);
}

function entrySource() { return `
import React, {useCallback, useState} from 'react';
import {createRoot} from 'react-dom/client';
import '/src/style.css';
import '/src/studio.css';
import '/src/features/module-ui/module-ui.css';
import {backend} from '/src/api.ts';
import PagedEditor from '/src/features/module-ui/PagedStandardEditor.tsx';
import {ReadFeedback} from '/src/features/module-ui/ReadFeedback.tsx';
import {useReadFeedback} from '/src/features/module-ui/useReadFeedback.ts';
const state={revision:'1',dirty:false,changeCount:0,undoCount:0,redoCount:0};
const doc={schemaVersion:2,title:'Synthetic editor',fields:[],values:{},state,categories:[{id:'test',name:'Synthetic category',fields:[]}]};
window.syntheticPage={categoryId:'test',offset:0,limit:40,total:1,rows:[{id:'one',title:'Synthetic row',actions:[]}],actions:[],state};
function deferred(){return new Promise((resolve,reject)=>{window.resolveSynthetic=resolve;window.rejectSynthetic=reject;});}
function Hook({timeout}){const load=useCallback(()=>deferred(),[]);const read=useReadFeedback(load,timeout);return React.createElement(ReadFeedback,{loading:read.loading,error:read.error,pending:read.pending,onCancel:read.cancel,onRetry:read.retry});}
function App(){const [view,setView]=useState(''),[key,setKey]=useState(0);const select=(next)=>{backend.moduleEditorPage=()=>next==='Failed page'?Promise.reject(new Error('synthetic read failure')):next==='Pending page'?deferred():Promise.resolve(window.syntheticPage);setKey(k=>k+1);setView(next);};return React.createElement(React.Fragment,null,
React.createElement('nav',null,...['Hook test','Timeout test','Failed page','Pending page','Ready page'].map(label=>React.createElement('button',{key:label,onClick:()=>select(label)},label))),
view&&React.createElement('main',{key,style:{height:720}},view==='Hook test'||view==='Timeout test'?React.createElement(Hook,{timeout:view==='Timeout test'?70:120000}):React.createElement(PagedEditor,{presentation:{id:'synthetic',sessionId:String(key),name:'Synthetic editor',mode:'editor',workspaceId:'synthetic-workspace'},document:doc})));}
createRoot(document.getElementById('root')).render(React.createElement(App));
`; }

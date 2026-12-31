import {test} from 'node:test';
import assert from 'node:assert/strict';
import {libraryFiles,libraryBackupKey,fileGroupSize,preparedBackup,workspaceEditor} from '../src/features/ps5-workflow/library-files.ts';
const row=(id,more={})=>({id,titleId:'PPSA00001',titleName:'Moon story',platform:'ps5',gameId:'demo',owner:'9007199254740993',ownerName:'Alice',hostId:'001122334455',hostName:'Living room',host:'192.168.1.2',timestamp:id,hasWorkspace:true,workspacePath:'demo/'+id+'/workspace',hasImported:true,importedPath:'demo/'+id+'/copy.asav',hasRawBackup:true,size:999,slots:[],...more});

test('file catalog retains backup, image and case-sensitive file identities without constructing filesystem paths',()=>{
    const rows=[row('a',{slots:[{name:'Data.bin',image:'one',size:100},{name:'data.bin',image:'one',size:101},{name:'../metadata-only.dat',image:'two',size:102}]}),row('b',{slots:[{name:'Data.bin',image:'one',size:200}]})];
    const {files}=libraryFiles(rows);
    assert.equal(files.length,4);assert.equal(new Set(files.map(file=>file.key)).size,4);
    assert.equal(files[2].name,'../metadata-only.dat');
    assert.equal(files[2].backup.workspacePath,'demo/a/workspace');
    assert(files.every(file=>file.editable));
    assert.equal(rows[0].slots.length,3);
});
test('original containers and incomplete records stay read-only even when a separate editable workspace exists',()=>{
    const {files}=libraryFiles([row('prepared',{decryptImages:[{id:'image',name:'original.bin',size:600}]}),row('raw',{hasWorkspace:false,workspacePath:'',hasImported:false,importedPath:'',decryptImages:[{id:'raw',name:'raw.bin',size:300}]})]);
    assert.deepEqual(files.map(file=>[file.kind,file.editable]),[['workspace',true],['original',false],['original',false]]);
    assert.deepEqual(fileGroupSize(files),{known:true,total:900,partial:true});
    assert.equal(preparedBackup(row('missing',{hasWorkspace:false,hasImported:true,workspacePath:'',importedPath:''})),false);
});
test('search narrows actual file rows by game, user, filename and backup ID',()=>{
    const rows=[row('snapshot-a',{titleName:'Moon adventure',slots:[{name:'story.dat',image:'game',size:1},{name:'settings.dat',image:'game',size:2}]})];
    assert.deepEqual(libraryFiles(rows,'ＭＯＯＮ Alice story').files.map(file=>file.name),['story.dat']);
    assert.equal(libraryFiles(rows,'snapshot-a settings').files[0].name,'settings.dat');
    assert.equal(libraryFiles(rows,'story settings').files.length,0);
});
test('missing filename metadata yields an honest workspace or record row rather than a fabricated file',()=>{
    const prepared=libraryFiles([row('a',{slots:[{name:'',image:'',size:0}]})]).files;
    assert.equal(prepared[0].kind,'workspace');assert.equal(prepared[0].size,undefined);
    const raw=libraryFiles([row('b',{hasWorkspace:false,hasImported:false,slots:[],decryptImages:[]})]).files;
    assert.equal(raw[0].kind,'record');assert.equal(raw[0].editable,false);
    assert.equal(workspaceEditor(row('a')),true);
    assert.equal(workspaceEditor(row('b',{hasWorkspace:false,workspacePath:'',raw:false})),false);
});

test('each snapshot retains its own branch even for identical game and filenames',()=>{
    const a=row('first',{slots:[{name:'story.dat',size:10},{name:'profile.dat',size:20}]}),b=row('second',{slots:[{name:'story.dat',size:30}]});
    const files=libraryFiles([a,b]).files;
    assert.equal(files[0].backupKey,files[1].backupKey);
    assert.notEqual(files[0].backupKey,files[2].backupKey);
    assert.equal(files[2].backupKey,libraryBackupKey(files[2].gameKey,'second',b.workspacePath));
    assert.deepEqual(files.filter(file=>file.backupKey===files[0].backupKey).map(file=>file.name),['story.dat','profile.dat']);
    const elsewhere=libraryFiles([{...a,hostId:'aabbccddeeff'}]).files[0];
    assert.notEqual(elsewhere.backupKey,files[0].backupKey);
    const copied=libraryFiles([a,{...a,workspacePath:'copied/first/workspace'}]).files;
    assert.equal(copied.length,4);
    assert.notEqual(copied[0].backupKey,copied[2].backupKey);
    assert.notEqual(copied[0].key,copied[2].key);
});

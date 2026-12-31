import {test} from 'node:test';
import assert from 'node:assert/strict';
import {filterBackups,cleanFilters,backupState,backupHost,backupsForConsole,readLibraryFilters,saveLibraryFilters,readPreferredConsole,savePreferredConsole,deviceNextStep} from '../src/features/ps5-workflow/model.ts';

const row=(id,extra={})=>({id,titleId:'PPSA00001',titleName:'Moon 2',platform:'ps5',owner:'A1',ownerName:'Alice',hostId:'001122334455',host:'192.168.1.2',hostName:'Living Room',createdAt:1700000000000,size:100,slots:[],hasRawBackup:true,hasImported:false,...extra});
test('save filters combine source, user, state and multi-term Unicode search without changing input',()=>{
    const rows=[row('raw'),row('ready',{hasWorkspace:true,createdAt:1700000001000}),row('other',{owner:'B2',ownerName:'Bob'}),row('ps4',{platform:'ps4',hasImported:true})];
    const filters=cleanFilters({query:'ＭＯＯＮ Alice',host:'001122334455',owner:'a1',state:'editable',platform:'ps5'});
    assert.deepEqual(filterBackups(rows,filters,'en').map(b=>b.id),['ready']);
    assert.deepEqual(rows.map(b=>b.id),['raw','ready','other','ps4']);
    assert.equal(backupState(row('missing',{hasRawBackup:false})),'missing');
    assert.equal(backupHost(row('local',{localOnly:true})),'local');
});
test('date units, stable ties and numeric game names have deterministic order',()=>{
    const rows=[row('seconds',{createdAt:1700000000}),row('milliseconds',{createdAt:1700000000000}),row('new',{createdAt:1700000002000,titleName:'Moon 10'})];
    assert.deepEqual(filterBackups(rows,cleanFilters({})).map(b=>b.id),['new','seconds','milliseconds']);
    assert.deepEqual(filterBackups(rows,cleanFilters({sort:'name'}),'en').map(b=>b.id),['seconds','milliseconds','new']);
});
test('preferences tolerate corrupt or unavailable storage and never remember arbitrary device addresses',()=>{
    const entries=new Map(),store={getItem:k=>entries.get(k),setItem:(k,v)=>entries.set(k,v)};
    saveLibraryFilters(cleanFilters({state:'editable',query:'Alice'}),store);
    assert.equal(readLibraryFilters(store).query,'Alice');
    savePreferredConsole('001122AABBCC',store);assert.equal(readPreferredConsole(store),'001122aabbcc');
    savePreferredConsole('192.168.1.2',store);assert.equal(readPreferredConsole(store),'001122aabbcc');
    assert.equal(readLibraryFilters({getItem(){throw new Error('blocked')}}).state,'all');
    assert.equal(cleanFilters({sort:'__proto__',state:'anything',platform:'bad/route'}).sort,'newest');
    assert.equal(cleanFilters({platform:12345}).platform,'all');
    assert.equal(cleanFilters({host:'001122334455',legacyHost:'example.invalid'}).legacyHost,undefined);
    assert.equal(cleanFilters({host:'all',legacyHost:'192.168.1.2'}).legacyHost,undefined);
});
test('console shortcuts respect host identity and exclude local imports',()=>{
    const console={hostId:'001122334455',host:'192.168.1.2'};
    const rows=[row('match'),row('legacy',{hostId:''}),row('different',{hostId:'aabbccddeeff'}),row('local',{localOnly:true})];
    assert.deepEqual(backupsForConsole(rows,console).map(b=>b.id),['match','legacy']);
    assert.deepEqual(filterBackups(rows,cleanFilters({host:console.hostId,legacyHost:console.host})).map(b=>b.id),['match','legacy']);
});
test('device next action never bypasses service readiness or an active task',()=>{
    const base={selected:true,checking:false,serviceReady:true,pairingChecking:false,paired:true,ready:false,active:false};
    assert.equal(deviceNextStep(base),'browse');
    assert.equal(deviceNextStep({...base,serviceReady:false}),'service');
    assert.equal(deviceNextStep({...base,paired:false}),'pair');
    assert.equal(deviceNextStep({...base,pairingChecking:true}),'checking');
    assert.equal(deviceNextStep({...base,pairingError:true}),'retry');
    assert.equal(deviceNextStep({...base,pairingError:true,ready:true}),'browse');
    assert.equal(deviceNextStep({...base,selected:false,active:true}),'task');
});

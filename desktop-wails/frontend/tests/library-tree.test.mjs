import {test} from 'node:test';
import assert from 'node:assert/strict';
import {groupBackups,cleanLibraryView,branchExpanded,toggleLibraryBranch,readLibraryView,saveLibraryView} from '../src/features/ps5-workflow/library-tree.ts';

const row=(id,extra={})=>({id,titleId:'PPSA00001',titleName:'Shared title',platform:'ps5',gameId:'demo',owner:'9007199254740992',ownerName:'Same name',hostId:'001122334455',host:'192.168.1.2',hostName:'Same console name',size:100,...extra});

test('group identities include source, exact user strings, platform and game IDs',()=>{
    const rows=[row('a'),row('b'),row('other-user',{owner:'9007199254740993'}),row('other-game',{titleId:'PPSA00002'}),row('other-platform',{platform:'ps4'}),row('other-console',{hostId:'aabbccddeeff'})];
    const groups=groupBackups(rows);
    assert.equal(groups.length,2);
    assert.equal(groups[0].users.length,2);
    assert.equal(groups[0].users[0].games.length,3);
    assert.deepEqual(groups[0].users[0].games[0].backups.map(b=>b.id),['a','b']);
    assert.equal(groups[0].bytes,500);
    assert.equal(groups[0].count,5);
    assert.equal(groups[0].users[1].owner,'9007199254740993');
    assert.deepEqual(rows.map(b=>b.id),['a','b','other-user','other-game','other-platform','other-console']);
    assert.equal(rows[0].size,100);
});

test('legacy, local and missing identity records are not silently attributed to a known console or user',()=>{
    const groups=groupBackups([row('known'),row('legacy',{hostId:''}),row('local',{localOnly:true}),row('unknown-a',{hostId:'',host:'',owner:'',ownerName:'Alice',gameId:'',titleId:'UNKNOWN'}),row('unknown-b',{hostId:'',host:'',owner:'',ownerName:'Bob',gameId:'',titleId:'UNKNOWN',size:-1})]);
    assert.deepEqual(groups.map(g=>g.kind),['console','legacy','local','unknown']);
    assert.equal(groups[3].users[0].name,'');
    assert.equal(groups[3].users[0].games.length,2);
    assert.equal(groups[3].bytes,100);
    assert.equal(groups.reduce((n,g)=>n+g.count,0),5);
});

test('collapse rules survive refresh ordering while all/none operations need no per-record keys',()=>{
    let view=cleanLibraryView({mode:'grouped'});
    assert.equal(branchExpanded(view,'source',0),true);
    assert.equal(branchExpanded(view,'user',1),false);
    view=toggleLibraryBranch(view,'user',1);
    assert.equal(branchExpanded(view,'user',1),true);
    const rows=[row('a'),row('b',{owner:'another'})];
    const keys=groupBackups(rows).map(g=>g.key);
    assert.deepEqual(groupBackups([...rows].reverse()).map(g=>g.key),keys);
    assert.equal(branchExpanded({...view,openness:'all',branches:[]},'new-game',2),true);
    assert.equal(branchExpanded({...view,openness:'none',branches:[]},'new-source',0),false);
});

test('presentation storage rejects corrupt values, bounds overrides and tolerates disabled storage',()=>{
    const values=new Map(),store={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v)};
    const view=toggleLibraryBranch(cleanLibraryView({mode:'grouped'}),'user',1);
    saveLibraryView(view,store);
    assert.deepEqual(readLibraryView(store),view);
    assert.deepEqual(readLibraryView({getItem(){throw Error('blocked')}}),{mode:'list',openness:'sources',branches:[]});
    assert.deepEqual(cleanLibraryView({mode:12,openness:'bad',branches:[['x','yes'],[{},true],['x',false],['x',true],['bad\nkey',true]]}),{mode:'list',openness:'sources',branches:[['x',true]]});
    assert.equal(cleanLibraryView({branches:Array.from({length:2500},(_,i)=>['node-'+i,true])}).branches.length,2000);
    assert.doesNotThrow(()=>saveLibraryView(view,{setItem(){throw Error('quota')}}));
});

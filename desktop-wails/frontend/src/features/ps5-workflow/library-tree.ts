import type {PS5Backup} from '../../types';

export type LibraryView = {
    mode:'list'|'grouped';
    openness:'sources'|'all'|'none';
    branches:Array<[string,boolean]>;
};
export type BackupGameGroup={key:string;title:string;titleId:string;platform:string;bytes:number;backups:PS5Backup[]};
export type BackupUserGroup={key:string;name:string;owner:string;bytes:number;count:number;games:BackupGameGroup[]};
export type BackupSourceGroup={key:string;kind:'console'|'legacy'|'local'|'unknown';filter:string;name:string;address:string;bytes:number;count:number;users:BackupUserGroup[]};

const storageKey='xcsave:library-view:v1';
type Store=Pick<Storage,'getItem'|'setItem'>;
const identity=(value:string|undefined)=>String(value||'').normalize('NFKC').trim().toLowerCase();
const key=(parts:unknown[])=>JSON.stringify(parts);
const size=(value:number)=>Number.isFinite(value)&&value>0?value:0;
function storage():Store|undefined{try{return globalThis.localStorage;}catch{return undefined;}}

export function cleanLibraryView(value:unknown):LibraryView{
    const source=value&&typeof value==='object'&&!Array.isArray(value)?value as Partial<LibraryView>:{};
    const branches=new Map<string,boolean>();
    if(Array.isArray(source.branches))for(const row of source.branches.slice(-2000)){
        if(Array.isArray(row)&&row.length===2&&typeof row[0]==='string'&&row[0].length<=4096&&!/[\x00-\x1f]/.test(row[0])&&typeof row[1]==='boolean')branches.set(row[0],row[1]);
    }
    return {mode:source.mode==='grouped'?'grouped':'list',openness:source.openness==='all'||source.openness==='none'?source.openness:'sources',branches:[...branches]};
}
export function readLibraryView(store=storage()):LibraryView{
    try{return cleanLibraryView(JSON.parse(store?.getItem(storageKey)||'{}'));}catch{return cleanLibraryView(null);}
}
export function saveLibraryView(value:LibraryView,store=storage()){
    try{store?.setItem(storageKey,JSON.stringify(cleanLibraryView(value)));}catch{/* Presentation preferences are optional. */}
}
export function branchExpanded(view:LibraryView,nodeKey:string,depth:number,branches:ReadonlyMap<string,boolean>=new Map(view.branches)){
    const override=branches.get(nodeKey);
    return override??(view.openness==='all'||view.openness==='sources'&&depth===0);
}
export function toggleLibraryBranch(view:LibraryView,nodeKey:string,depth:number):LibraryView{
    const branches=new Map(view.branches);
    const next=!branchExpanded(view,nodeKey,depth);
    branches.delete(nodeKey);branches.set(nodeKey,next);
    return cleanLibraryView({...view,branches:[...branches]});
}

// Presentation only. No route, destination, request or authorization changes.
// Keys include source, user and game identity; display names never identify users.
export function groupBackups(backups:PS5Backup[]):BackupSourceGroup[]{
    const sources=new Map<string,BackupSourceGroup>();
    const users=new Map<string,BackupUserGroup>();
    const games=new Map<string,BackupGameGroup>();
    for(const backup of backups){
        const hostId=identity(backup.hostId),address=identity(backup.host);
        const kind:BackupSourceGroup['kind']=backup.localOnly?'local':hostId?'console':address?'legacy':'unknown';
        const sourceId=kind==='console'?hostId:kind==='legacy'?address:'';
        const sourceKey=key(['source',kind,sourceId]);
        let source=sources.get(sourceKey);
        if(!source){source={key:sourceKey,kind,filter:kind==='local'?'local':sourceId||'unknown',name:backup.hostName||'',address:backup.host||'',bytes:0,count:0,users:[]};sources.set(sourceKey,source);}
        const owner=identity(backup.owner);
        const userKey=key([sourceKey,'user',owner?['id',owner]:['unknown']]);
        let user=users.get(userKey);
        if(!user){user={key:userKey,name:owner?backup.ownerName||'':'',owner:owner?backup.owner||'':'',bytes:0,count:0,games:[]};users.set(userKey,user);source.users.push(user);}
        const platform=identity(backup.platform)||'ps5';
        const titleId=identity(backup.titleId);
        const gameId=identity(backup.gameId);
        const gameIdentity=titleId&&titleId!=='unknown'?['title',titleId]:gameId&&gameId!=='unknown'?['module',gameId]:['backup',backup.id];
        const gameKey=key([userKey,'game',platform,gameIdentity]);
        let game=games.get(gameKey);
        if(!game){game={key:gameKey,title:backup.titleName||'',titleId:titleId&&titleId!=='unknown'?backup.titleId:'',platform,bytes:0,backups:[]};games.set(gameKey,game);user.games.push(game);}
        const bytes=size(backup.size);
        game.backups.push(backup);game.bytes+=bytes;user.bytes+=bytes;user.count++;source.bytes+=bytes;source.count++;
    }
    return [...sources.values()];
}

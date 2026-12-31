import type {PS5Backup} from '../../types';
import {groupBackups,type BackupSourceGroup} from './library-tree.ts';

export type LibraryFile={
    key:string;kind:'file'|'original'|'workspace'|'record';name:string;label:string;image:string;size?:number;
    editable:boolean;backup:PS5Backup;sourceKey:string;userKey:string;gameKey:string;backupKey:string;
};
const normal=(text:unknown)=>String(text??'').normalize('NFKC').toLowerCase().trim();
const bytes=(value:unknown)=>typeof value==='number'&&Number.isFinite(value)&&value>=0?value:undefined;

export function preparedBackup(backup:PS5Backup){
    return Boolean(backup.hasWorkspace&&backup.workspacePath?.trim());
}
export function workspaceEditor(backup:PS5Backup){
    return preparedBackup(backup);
}

export function libraryBackupKey(gameKey:string,backupId:string,sourcePath=''){
    return JSON.stringify([gameKey,'backup',backupId,sourcePath]);
}

// Metadata only: never build an OS path from a displayed file name.
export function libraryFiles(backups:PS5Backup[],query=''):{sources:BackupSourceGroup[];files:LibraryFile[]}{
    const sources=groupBackups(backups),files:LibraryFile[]=[],seen=new Set<string>();
    const tokens=normal(query).split(/\s+/).filter(Boolean);
    for(const source of sources)for(const user of source.users)for(const game of user.games)for(const backup of game.backups){
        const backupKey=libraryBackupKey(game.key,backup.id,backup.downloadDir||backup.workspacePath||'');
        const common=[backup.id,backup.titleId,backup.titleName,backup.owner,backup.ownerName,backup.hostId,backup.host,backup.hostName,backup.timestamp].join(' ');
        const add=(kind:LibraryFile['kind'],name:string,label:string,image:string,size:unknown)=>{
            const key=JSON.stringify([backupKey,kind,image,name]);
            if(seen.has(key))return;seen.add(key);
            if(!tokens.every(token=>normal([common,name,label,image].join(' ')).includes(token)))return;
            files.push({key,kind,name,label,image,size:bytes(size),editable:kind!=='original'&&kind!=='record'&&preparedBackup(backup),backup,sourceKey:source.key,userKey:user.key,gameKey:game.key,backupKey});
        };
        const slots=(backup.slots||[]).filter(slot=>typeof slot.name==='string'&&slot.name.trim());
        const originals=(backup.decryptImages||[]).filter(image=>image.name||image.id);
        if(slots.length){for(const slot of slots)add('file',slot.name,slot.label||'',slot.image||'',slot.size);}
        else{
            if(preparedBackup(backup))add('workspace','', '', '',undefined);
            if(originals.length){for(const image of originals)add('original',image.name||image.id,'','',image.size);}
            else if(!preparedBackup(backup))add('record',backup.timestamp||backup.id,'','',backup.size);
        }
    }
    return {sources,files};
}

export function fileGroupSize(files:LibraryFile[]){
    const known=files.filter(file=>file.size!==undefined);
    return {known:known.length>0,total:known.reduce((sum,file)=>sum+(file.size??0),0),partial:known.length!==files.length};
}

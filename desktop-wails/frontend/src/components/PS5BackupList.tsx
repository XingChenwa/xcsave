import {libraryPS5ReturnPlan} from '../features/ps5-workflow/return-target';
import {uiText} from '../i18n';
import {useState} from 'react';
import {History} from '../features/desktop/History';
import type {PS5Backup} from '../types';
import {EMPTY_MODULE, moduleById} from '../game-modules';
import {ContentArtwork} from './ContentArtwork';
import {formatDateTime, prettySize} from '../lib/format';
import {backupProgressSummary, slotDisplayNameForModule, slotProgressText} from '../lib/slots';
import {backupState} from '../features/ps5-workflow/model';
import {Icon} from './Icon';
import '../features/ps5-workflow/workflow.css';

// One row per backup. Images are not counted as editor slots.
export function PS5BackupList({backups,loading,error,bridged,busyOpen,emptyRoot,onDecrypt,onReplace,onImportPS5,onOpenBackup,onRefresh}:{
    backups:PS5Backup[];loading:boolean;error:string;bridged:boolean;busyOpen:boolean;emptyRoot?:string;
    onDecrypt?:(backup:PS5Backup)=>void;onReplace?:(backup:PS5Backup)=>void;onImportPS5?:(backup:PS5Backup)=>void;
    onOpenBackup:(backup:PS5Backup)=>void;onRefresh:()=>void;
}) {
    const [history,setHistory]=useState<PS5Backup>();
    const canOpen=bridged&&!busyOpen;
    if(loading&&backups.length===0)return <div className="backup-empty backup-loading"><span className="studio-state-icon"><Icon name="refresh" size={20}/></span><p>{uiText('正在读取存档备份…')}</p></div>;
    if(error)return <div className="backup-empty backup-error" role="alert"><span className="studio-state-icon"><Icon name="alert" size={20}/></span><p>{uiText('读取存档备份失败')}</p><span>{error}</span><button type="button" className="btn sm" onClick={onRefresh}><Icon name="refresh" size={14}/>{uiText('重新读取')}</button></div>;
    if(backups.length===0)return <div className="backup-empty"><span className="studio-state-icon"><Icon name="inbox" size={20}/></span><p>{uiText('还没有存档备份')}</p><span>{uiText('可从本机导入或从 PS5 下载。编辑使用独立副本。')}</span><details><summary>{uiText('备份保存位置')}</summary><code>{emptyRoot||uiText('在设置中查看或选择备份目录')}</code></details></div>;
    return <div className="backup-list workflow-backup-list">
        {history&&<History backup={history} close={()=>setHistory(undefined)} refresh={onRefresh}/>}
        {backups.map(backup=>{
            const slots=backup.slots||[],slotCount=backup.slotCount||slots.length;
            const gameModule=moduleById(backup.gameId)||EMPTY_MODULE;
            const progress=backupProgressSummary(slots),state=backupState(backup);
            const directReturn=libraryPS5ReturnPlan(backup).mode==='return';
            const editable=state==='editable',canPrepare=Boolean(onDecrypt&&backup.hasRawBackup&&backup.decryptImages?.length);
            return <article className="backup-item workflow-backup-item" key={backup.id} data-backup-id={backup.id}>
                <ContentArtwork className="backup-cover" src={gameModule.cover} moduleId={backup.gameId} titleId={backup.titleId} title={backup.titleName||backup.titleId}/>
                <div className="backup-main">
                    <div className="backup-head">
                        <div className="backup-title"><strong>{backup.titleName||uiText('未知游戏')}{backup.titleId&&backup.titleId!=='UNKNOWN'&&<em>{backup.titleId}</em>}</strong>
                            <small>{backup.ownerName||backup.owner||uiText('未记录用户')}{' · '}{backup.localOnly?uiText('本地导入'):backup.hostName||backup.host||'PS5'}</small></div>
                        <span className={`workflow-backup-state is-${state}`}><Icon name={editable?'check-circle':state==='missing'?'alert':'layers'} size={13}/>{uiText(editable?'可编辑副本':state==='missing'?'需要检查文件':'待准备编辑')}</span>
                    </div>
                    <div className="backup-facts">
                        <span className="backup-platform">{(backup.platform||'ps5').toUpperCase()}</span>
                        <span>{slotCount>0?`${slotCount}${uiText(' 个存档槽')}`:`${backup.images||0}${uiText(' 个镜像')}`}</span>
                        {backup.size>0&&<span>{prettySize(backup.size)}</span>}
                        <span>{formatDateTime(backup.createdAt)}</span>
                        {backup.timestamp?.includes('-copy-')&&<span className="backup-badge">{uiText('恢复副本')}</span>}
                        {progress&&<span title={progress}>{uiText('进度')} {progress}</span>}
                    </div>
                    <div className="workflow-backup-primary">
                        {editable?<button type="button" className="btn primary sm" disabled={!canOpen} onClick={()=>onOpenBackup(backup)}><Icon name="folder-open" size={14}/>{backup.hasWorkspace?uiText('继续编辑'):backup.raw?uiText('选择编辑器'):slotCount>0?`${uiText('打开存档（全部 ')}${slotCount}${uiText(' 个槽位）')}`:uiText('打开存档')}</button>
                            :canPrepare?<button type="button" className="btn primary sm" disabled={!canOpen} onClick={()=>onDecrypt?.(backup)}><Icon name="unlock" size={14}/>{uiText('解密存档')}</button>
                            :<span className="backup-unavailable">{backup.hasRawBackup?uiText('请展开详情检查备份内容。'):uiText('找不到原始镜像，请检查备份目录。')}</span>}
                        {onImportPS5&&editable&&<button type="button" className="btn sm" disabled={!canOpen} title={uiText(directReturn?'使用已记录的主机和用户，直接确认传回。':'导入到自己的 PS5')} onClick={()=>onImportPS5(backup)}><Icon name="upload" size={14}/>{uiText(directReturn?'传回 PS5':'导入到自己的 PS5')}</button>}
                    </div>
                    <details className="workflow-backup-details">
                        <summary>{uiText('详情与更多操作')}<Icon name="chevron-down" size={13}/></summary>
                        <div>
                            {editable&&slots.length>0?<div className="backup-slots" aria-label={uiText('全部存档槽位')}>
                                <span className="backup-slots-label">{progress?uiText('游戏进度'):backup.decryptSlot?uiText('已解密槽位'):uiText('全部槽位')}</span>
                                {slots.map(slot=>{const text=slotProgressText(slot.progress);return <span key={`${slot.image}/${slot.name}`} className={text?'backup-slot is-progress':'backup-slot'} title={[text,`${slot.image?`${slot.image}/`:''}${slot.name}`].filter(Boolean).join(' · ')}>{text||slotDisplayNameForModule(gameModule,{file:slot.name,label:slot.label})}</span>;})}
                            </div>:<p className="backup-note">{uiText(backup.hasWorkspace?'已有可编辑副本，继续编辑会保留上次保存的修改。':backup.hasImported?'存档已导入。首次打开会创建副本，由编辑器读取存档槽。':backup.hasRawBackup?'已有原始镜像，可在存档库直接解密，无需重新连接 PS5。':'找不到原始镜像，请检查备份目录。')}</p>}
                            {backup.owner&&<p className="workflow-backup-meta">{uiText('用户：')}<code>{backup.owner}</code></p>}
                            {backup.decryptSlot&&backup.hasImported&&<p className="backup-note">{uiText('单槽解密 ·')} {backup.decryptSlot.replace(/^sdimg_/,'')}</p>}
                            <p className="workflow-backup-meta">{uiText('时间戳')} <code>{backup.timestamp}</code></p>
                            <div className="backup-path" title={backup.downloadDir}><Icon name="folder" size={13}/><span>{backup.downloadDir}</span></div>
                            <div className="backup-actions">
                                {editable&&<button type="button" className="btn sm" disabled={!canOpen} onClick={()=>setHistory(backup)}><Icon name="layers" size={14}/>{uiText('版本历史')}</button>}
                                {onReplace&&editable&&<button type="button" className="btn sm" disabled={!canOpen} onClick={()=>onReplace(backup)}><Icon name="upload" size={14}/>{uiText('导入使用')}</button>}
                                {canPrepare&&editable&&<button type="button" className="btn sm" disabled={!canOpen} onClick={()=>onDecrypt?.(backup)}><Icon name="unlock" size={14}/>{uiText('重新解密')}</button>}
                            </div>
                        </div>
                    </details>
                </div>
            </article>;
        })}
    </div>;
}

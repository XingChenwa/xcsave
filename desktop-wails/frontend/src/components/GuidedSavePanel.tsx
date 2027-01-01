import {useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {cleanError} from '../lib/format';
import {SaveCommunity, SaveDialog, type SaveFlow, type ReplacementSummary} from '../pages/SaveCommunity';
import {Icon} from './Icon';
import {UploadDialog} from './UploadDialog';
import type {PS5Backup, RawWorkspaceManifest} from '../types';

export function GuidedSavePanel({path,bridged,close,embedded=false,onStageChange}: {path:string;bridged:boolean;close:()=>void;embedded?:boolean;onStageChange?:(stage:number)=>void}) {
    const [manifest,setManifest]=useState<RawWorkspaceManifest>();
    const [backups,setBackups]=useState<PS5Backup[]>([]);
    const [error,setError]=useState('');
    const [flow,setFlow]=useState<SaveFlow|null>(null);
    const [community,setCommunity]=useState(false);
    const [libraryOpen,setLibraryOpen]=useState(false);
    const [loadingSource,setLoadingSource]=useState(false);
    const live=useRef(true);
    useEffect(()=>{live.current=true;return()=>{live.current=false;};},[]);
    const [prepared,setPrepared]=useState('');
    const [summary,setSummary]=useState<ReplacementSummary>();
    const [sourceKind,setSourceKind]=useState<'library'|'local'|'community'>('local');
    const [review,setReview]=useState(false);
    const [checkingReturn,setCheckingReturn]=useState(false);
    const [returnStarted,setReturnStarted]=useState(0);
    const [complete,setComplete]=useState(false);
    const [game,setGame]=useState('');
    useEffect(()=>{let stopped=false;void Promise.all([backend.ps5ExistingRawWorkspace(path),backend.ps5Backups()]).then(([m,rows])=>{
        if(stopped)return;if(m.localOnly||!m.downloadDir||!m.images.length)throw Error(uiText('请先从目标 PS5 完成原始存档备份'));
        setManifest(m);setBackups(rows);setGame(m.titles[0]?.titleId||'');
    }).catch(e=>{if(!stopped)setError(cleanError(e));});return()=>{stopped=true;};},[path]);
    async function chooseLibrary(row:PS5Backup){
        if(!manifest||loadingSource)return;setLoadingSource(true);setError('');
        try{const sourceWorkspace=await backend.ps5RawWorkspace(row.workspacePath||row.downloadDir);
            const source=await backend.inspectLibraryCollection(sourceWorkspace.id,game);
            if(!live.current){void backend.closeSaveSource(source.id);return;}
            setFlow({mode:'local',path:manifest.downloadDir,intent:'replace',selection:{source,file:source.files?.[0]||'',batch:false,folder:''}});setLibraryOpen(false);
        }catch(e){if(live.current)setError(cleanError(e));}finally{if(live.current)setLoadingSource(false);}
    }
    async function beginReturn(){
        if(!manifest||checkingReturn)return;setCheckingReturn(true);setError('');
        try {const checked=await backend.ps5ExistingRawWorkspace(manifest.workspaceDir);
            if(checked.localOnly||checked.id!==manifest.id||checked.hostId!==manifest.hostId||checked.owner!==manifest.owner||!checked.titles.some(t=>t.titleId===game))throw Error(uiText('目标主机、用户或游戏已变化，请重新开始引导'));
            setReturnStarted(Date.now());setReview(true);
        }catch(e){setError(cleanError(e));}finally{setCheckingReturn(false);}
    }
    async function returned(){
        setReview(false);
        try{const status=await backend.ps5UploadStatus();if(status.state==='upload_complete'&&(status.startedAt||0)>=returnStarted&&status.hostId===manifest?.hostId&&status.owner===manifest?.owner)setComplete(true);}
        catch(e){setError(cleanError(e));}
    }
    useEffect(()=>{onStageChange?.(complete?4:prepared?3:2);},[complete,prepared,onStageChange]);
    const librarySources=backups.filter(b=>b.titleId===game&&(b.hasWorkspace||b.hasImported)&&b.downloadDir!==manifest?.downloadDir);
    const targetGame=manifest?.titles.find(t=>t.titleId===game);
    const sourceLabel=sourceKind==='library'?'存档库':sourceKind==='community'?'社区分享':'本地文件';
    return <div className={embedded?'guided-save-inline':'pairing-overlay'}><section className={embedded?'studio-card guided-save-panel is-embedded':'pairing-dialog guided-save-panel'} role={embedded?undefined:'dialog'} aria-modal={embedded?undefined:true} aria-labelledby="guided-save-title">
        <header className="guided-content-heading"><div><span className="guided-content-eyebrow">{uiText(complete?'本次引导已完成':prepared?'最后一步 · 核对并传回':'第三步 · 选择存档来源')}</span><h2 id="guided-save-title">{uiText(complete?'准备好，继续你的游戏':prepared?'把新进度带回 PS5':'想使用哪份存档？')}</h2><p>{uiText(prepared?'核对下面的替换结果，再打开传回确认。':'选择一份来源存档，接下来核对文件、进度和目标账号。')}</p></div><button className="btn ghost sm" disabled={!!flow||review||loadingSource} onClick={close}>{uiText('结束引导')}</button></header>
        {!embedded&&<ol className="workflow-device-steps" aria-label={uiText('引导进度')}>
            {['原始备份已完成','选择替换存档','确认传回 PS5'].map((label,i)=><li key={label} className={i===0||complete?'is-complete':i===(prepared?2:1)?'is-current':''}>{uiText(label)}</li>)}
        </ol>}
        {error&&<p className="guided-page-error" role="alert">{error}</p>}
        {!manifest&&!error&&<p role="status">{uiText('正在核对目标备份…')}</p>}
        {manifest&&<>
            <div className="guided-target-strip"><span className="guided-target-icon"><Icon name="console" size={23}/></span><div><small>{uiText('本次操作目标')}</small><strong>{manifest.hostName||'PS5'} <span>· {manifest.ownerName||uiText('所选 PS5 用户')}</span></strong></div><div className="guided-target-game"><strong>{targetGame?.name||game}</strong><small>{game}</small></div><span className="guided-backup-badge"><Icon name="shield" size={14}/>{uiText('原始备份已保留')}</span></div>
            {complete?<div className="guided-complete-state" role="status"><span><Icon name="check-circle" size={38}/></span><h3>{uiText('存档已成功传回 PS5')}</h3><p>{uiText('请在游戏中选择对应槽位加载；原备份继续保留在本机。')}</p><button className="btn primary" onClick={close}>{uiText('完成')}</button></div>:prepared?<>
                <div className="guided-review-grid"><section className="guided-review-card"><div className="guided-review-label"><Icon name="file" size={16}/>{uiText('已准备的替换内容')}<span>{uiText(sourceLabel)}</span></div><h3>{summary?.sourceTitle||targetGame?.name||game}</h3><dl><div><dt>{uiText('来源文件')}</dt><dd>{summary?.sourceFile||uiText('未提供')}</dd></div><div><dt>{uiText('游戏进度')}</dt><dd>{summary?.progress||uiText('未提供游戏进度')}</dd></div><div><dt>{uiText('目标文件')}</dt><dd>{summary?.targetFile||uiText('未提供')}</dd></div></dl></section>
                <section className="guided-review-card"><div className="guided-review-label"><Icon name="shield" size={16}/>{uiText('目标身份与确认')}</div><h3>{manifest.ownerName||uiText('所选 PS5 用户')}</h3><dl><div><dt>PSN Hex</dt><dd>{summary?.accountSuffix?'•••• •••• •••• '+summary.accountSuffix:uiText('在传回前核对')}</dd></div><div><dt>{uiText('目标主机')}</dt><dd>{manifest.hostName||'PS5'}</dd></div><div><dt>{uiText('下一步')}</dt><dd>{uiText('核对存档槽并确认传回')}</dd></div></dl></section></div>
                <footer className="guided-review-footer"><div><Icon name="check-circle" size={18}/><span><strong>{uiText('替换副本已准备好')}</strong><small>{uiText('打开确认页后，还需核对槽位并明确确认。')}</small></span></div><div><button className="btn" onClick={()=>{setPrepared('');setSummary(undefined);}}>{uiText('重新选择替换内容')}</button><button className="btn primary" disabled={checkingReturn} onClick={()=>void beginReturn()}><Icon name="upload" size={16}/>{uiText(checkingReturn?'正在核对目标…':'检查并传回 PS5')}</button></div></footer>
            </>:<>
                {manifest.titles.length>1&&<label className="guided-game-select">{uiText('目标游戏')}<select value={game} disabled={loadingSource} onChange={e=>{setGame(e.target.value);setCommunity(false);setLibraryOpen(false);}}>{manifest.titles.map(t=><option key={t.titleId} value={t.titleId}>{t.name||t.titleId}</option>)}</select></label>}
                <div className="guided-source-grid">
                    <button type="button" className={'guided-source-card'+(libraryOpen?' is-selected':'')} aria-label={uiText('从存档库选择')} aria-pressed={libraryOpen} disabled={loadingSource} onClick={()=>{setSourceKind('library');setLibraryOpen(v=>!v);setCommunity(false);}}><span className="guided-source-icon"><Icon name="folder" size={24}/></span><strong>{uiText('从存档库选择')}</strong><p>{uiText('使用本机保存的同游戏存档，保留来源副本。')}</p><span className="guided-source-action">{uiText('浏览存档库')}<Icon name="chevron-right" size={15}/></span></button>
                    <button type="button" className="guided-source-card" aria-label={uiText('导入自己的存档')} disabled={loadingSource} onClick={()=>{setSourceKind('local');setFlow({mode:'local',path:manifest.downloadDir,intent:'replace'});}}><span className="guided-source-icon"><Icon name="file" size={24}/></span><strong>{uiText('导入自己的存档')}</strong><p>{uiText('从电脑选择存档文件、文件夹或 ZIP。')}</p><span className="guided-source-action">{uiText('选择本地文件')}<Icon name="chevron-right" size={15}/></span></button>
                    <button type="button" className={'guided-source-card'+(community?' is-selected':'')} aria-label={uiText('选择社区存档')} aria-pressed={community} disabled={loadingSource} onClick={()=>{setSourceKind('community');setCommunity(v=>!v);setLibraryOpen(false);}}><span className="guided-source-icon"><Icon name="globe" size={24}/></span><strong>{uiText('选择社区存档')}</strong><p>{uiText('浏览同游戏分享，按自己的目标账号处理。')}</p><span className="guided-source-action">{uiText('浏览社区分享')}<Icon name="chevron-right" size={15}/></span></button>
                </div>
                {libraryOpen&&<section className="guided-library-picker" aria-label={uiText('选择存档库来源')}><div className="guided-library-heading"><div><h3>{uiText('选择同一游戏的本机存档')}</h3><p>{uiText('只读取来源存档，替换目标固定为本次引导的备份。')}</p></div><span>{librarySources.length}</span></div>
                    {librarySources.map(b=><button type="button" className="guided-library-row" key={b.id||b.downloadDir} disabled={loadingSource} onClick={()=>void chooseLibrary(b)}><span className="guided-library-icon"><Icon name="file" size={20}/></span><span><strong>{b.titleName||b.titleId}</strong><small>{b.ownerName||b.hostName||uiText('本地存档')} · {b.timestamp||b.titleId}</small></span><span>{uiText('选择此存档')}<Icon name="chevron-right" size={15}/></span></button>)}
                    {!librarySources.length&&<p role="status">{uiText('存档库中没有其它同游戏的可用存档，可以导入本地文件或选择社区存档。')}</p>}
                    {loadingSource&&<p role="status">{uiText('正在读取来源存档…')}</p>}
                </section>}
                {community&&<SaveCommunity selectionOnly titleId={game} bridged={bridged} revision={0} open={next=>{setSourceKind('community');setFlow(next);}}/>}
                <div className="guided-source-note"><Icon name="shield" size={17}/><p>{uiText('只替换所选备份的工作副本，选择来源后还需要核对游戏和目标槽位。')}</p></div>
            </>}
        </>}
        {flow&&manifest&&<SaveDialog flow={flow} targetDir={manifest.downloadDir} targetTitleId={game} backups={backups} close={()=>setFlow(null)} published={()=>{}} onReplacementReady={setSummary} workspace={dir=>{setFlow(null);setPrepared(dir||manifest.workspaceDir);}}/>}
        {review&&manifest&&<UploadDialog open packPath={manifest.workspaceDir} onClose={()=>void returned()} onNotice={(kind,text)=>{if(kind==='error')setError(text);}}/>}
    </section></div>;
}

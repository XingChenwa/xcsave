import {useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {cleanError} from '../lib/format';
import {SaveCommunity, SaveDialog, type SaveFlow} from '../pages/SaveCommunity';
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
    return <div className={embedded?'guided-save-inline':'pairing-overlay'}><section className={embedded?'studio-card guided-save-panel is-embedded':'pairing-dialog guided-save-panel'} role={embedded?undefined:'dialog'} aria-modal={embedded?undefined:true} aria-labelledby="guided-save-title">
        <header className="pairing-dialog-head"><div><h2 id="guided-save-title">{uiText(embedded?(complete?'完成本次引导':prepared?'核对并传回':'选择替换存档'):'引导式存档')}</h2><p>{uiText('原备份已保留，接下来选择替换内容并确认传回。')}</p></div><button className="pairing-close" disabled={!!flow||review||loadingSource} aria-label={uiText('退出引导')} onClick={close}>×</button></header>
        {!embedded&&<ol className="workflow-device-steps" aria-label={uiText('引导进度')}>
            {['原始备份已完成','选择替换存档','确认传回 PS5'].map((label,i)=><li key={label} className={i===0||complete?'is-complete':i===(prepared?2:1)?'is-current':''}>{uiText(label)}</li>)}
        </ol>}
        {error&&<p role="alert">{error}</p>}
        {!manifest&&!error&&<p role="status">{uiText('正在核对目标备份…')}</p>}
        {manifest&&<>
            <div className="pairing-console"><div><strong>{manifest.hostName||'PS5'} · {manifest.ownerName||manifest.owner}</strong><p>{manifest.titles.map(t=>t.name||t.titleId).join(' · ')}</p></div></div>
            {complete?<div role="status"><h3>{uiText('存档已成功传回 PS5')}</h3><p>{uiText('请在游戏中选择对应槽位加载；原备份继续保留在本机。')}</p><button className="btn primary" onClick={close}>{uiText('完成')}</button></div>:prepared?<>
                <h3>{uiText('替换副本已准备好')}</h3><p>{uiText('下一步会核对目标主机、用户和存档槽。检查无误后再确认传回。')}</p>
                <button className="btn primary" disabled={checkingReturn} onClick={()=>void beginReturn()}>{uiText(checkingReturn?'正在核对目标…':'检查并传回 PS5')}</button>
                <button className="btn" onClick={()=>setPrepared('')}>{uiText('重新选择替换内容')}</button>
            </>:<>
                {manifest.titles.length>1&&<label>{uiText('目标游戏')}<select value={game} onChange={e=>{setGame(e.target.value);setCommunity(false);setLibraryOpen(false);}}>{manifest.titles.map(t=><option key={t.titleId} value={t.titleId}>{t.name||t.titleId}</option>)}</select></label>}
                <div className="settings-service-actions"><button className="btn primary" disabled={loadingSource} onClick={()=>{setLibraryOpen(v=>!v);setCommunity(false);}}>{uiText('从存档库选择')}</button><button className="btn" disabled={loadingSource} onClick={()=>setFlow({mode:'local',path:manifest.downloadDir,intent:'replace'})}>{uiText('导入自己的存档')}</button>
                <button className="btn" disabled={loadingSource} onClick={()=>{setCommunity(v=>!v);setLibraryOpen(false);}}>{uiText('选择社区存档')}</button></div>
                <p>{uiText('只替换所选备份的工作副本，选择来源后还需要核对游戏和目标槽位。')}</p>
                {libraryOpen&&<section className="guided-library-picker" aria-label={uiText('选择存档库来源')}><h3>{uiText('选择同一游戏的本机存档')}</h3><p>{uiText('只读取来源存档，替换目标固定为本次引导的备份。')}</p>
                    {backups.filter(b=>b.titleId===game&&(b.hasWorkspace||b.hasImported)&&b.downloadDir!==manifest.downloadDir).map(b=><button type="button" className="guided-library-row" key={b.id||b.downloadDir} disabled={loadingSource} onClick={()=>void chooseLibrary(b)}><span><strong>{b.titleName||b.titleId}</strong><small>{b.ownerName||b.hostName||uiText('本地存档')} · {b.timestamp||b.titleId}</small></span><span>{uiText('选择此存档')}</span></button>)}
                    {!backups.some(b=>b.titleId===game&&(b.hasWorkspace||b.hasImported)&&b.downloadDir!==manifest.downloadDir)&&<p role="status">{uiText('存档库中没有其它同游戏的可用存档，可以导入本地文件或选择社区存档。')}</p>}
                    {loadingSource&&<p role="status">{uiText('正在读取来源存档…')}</p>}
                </section>}
                {community&&<SaveCommunity titleId={game} bridged={bridged} revision={0} open={setFlow}/>}
            </>}
        </>}
        {flow&&manifest&&<SaveDialog flow={flow} targetDir={manifest.downloadDir} targetTitleId={game} backups={backups} close={()=>setFlow(null)} published={()=>{}} workspace={dir=>{setFlow(null);setPrepared(dir||manifest.workspaceDir);}}/>}
        {review&&manifest&&<UploadDialog open packPath={manifest.workspaceDir} onClose={()=>void returned()} onNotice={(kind,text)=>{if(kind==='error')setError(text);}}/>}
    </section></div>;
}

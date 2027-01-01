import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {cleanError} from '../lib/format';
import {PageHeader} from '../components/PageHeader';
import {Icon} from '../components/Icon';
import {SaveServiceCard} from '../components/SaveServiceCard';
import {PairingDialog} from '../components/PairingDialog';
import {TransferDialog} from '../components/TransferDialog';
import {GuidedSavePanel} from '../components/GuidedSavePanel';
import {LocalNetworkAccess, isLANConnectionError} from '../features/desktop/LocalNetworkAccess';
import {useGarlicSaves} from '../hooks/useGarlicSaves';
import {isPS5PairingActive, usePS5Pairing} from '../hooks/usePS5Pairing';
import {isPS5TransferActive, usePS5Transfer} from '../hooks/usePS5Transfer';
import {readPreferredConsole, savePreferredConsole} from '../features/ps5-workflow/model';
import {useAccess} from './LoginPage';
import type {PS5Console, PS5DecryptScope} from '../types';
import '../features/ps5-workflow/workflow.css';
import './guided-save.css';

export function GuidedSavePage({bridged}: {bridged:boolean}) {
    const service=useGarlicSaves(bridged);
    const pair=usePS5Pairing(bridged);
    const transfer=usePS5Transfer();
    const {requireLogin}=useAccess();
    const [consoles,setConsoles]=useState<PS5Console[]>([]);
    const [host,setHost]=useState(readPreferredConsole);
    const [manual,setManual]=useState('');
    const [scanning,setScanning]=useState(false);
    const [error,setError]=useState('');
    const [network,setNetwork]=useState(false);
    const [paired,setPaired]=useState(false);
    const [checking,setChecking]=useState(false);
    const [revision,setRevision]=useState(0);
    const [pairOpen,setPairOpen]=useState(false);
    const [transferOpen,setTransferOpen]=useState(false);
    const [attempt,setAttempt]=useState<'read'|'download'>('read');
    const [path,setPath]=useState('');
    const [stage,setStage]=useState(0);
    const [manageService,setManageService]=useState(false);
    const scanTicket=useRef(0);
    const selected=consoles.find(c=>c.hostId===host)||null;
    const serviceReady=Boolean(service.status?.signedIn);
    const busy=isPS5PairingActive(pair.status)||isPS5TransferActive(transfer.status)||pair.starting||transfer.starting;
    const busyRef=useRef(busy);busyRef.current=busy;
    const ready=transfer.status?.state==='ready'&&transfer.status.hostId===selected?.hostId&&transfer.status.firmware===selected?.firmware;
    const currentStage=path?stage:serviceReady&&!manageService?1:0;

    const scan=useCallback(async(target='')=>{
        if(busyRef.current)return;
        const ticket=++scanTicket.current;setScanning(true);setError('');
        try{const rows=await backend.discoverPS5(target);if(ticket!==scanTicket.current)return;
            setConsoles(rows);setHost(current=>rows.some(c=>c.hostId===current)?current:rows[0]?.hostId||'');
        }catch(e){if(ticket===scanTicket.current){setError(cleanError(e));if(isLANConnectionError(cleanError(e)))setNetwork(true);}}
        finally{if(ticket===scanTicket.current)setScanning(false);}
    },[]);
    useEffect(()=>{if(bridged)void scan();return()=>{scanTicket.current++;};},[bridged,scan]);
    useEffect(()=>{
        if(!bridged||!selected){setPaired(false);return;}
        let stopped=false;setChecking(true);setPaired(false);
        backend.ps5PairingAvailable(selected.hostId,selected.firmware).then(value=>{if(!stopped)setPaired(value);})
            .catch(e=>{if(!stopped)setError(cleanError(e));}).finally(()=>{if(!stopped)setChecking(false);});
        return()=>{stopped=true;};
    },[bridged,selected?.hostId,selected?.firmware,pair.status?.state,revision]);
    useEffect(()=>{if(isPS5PairingActive(pair.status))setPairOpen(true);},[pair.status?.state]);
    useEffect(()=>{if(isPS5TransferActive(transfer.status))setTransferOpen(true);},[transfer.status?.state]);
    useEffect(()=>{const resume=()=>setTransferOpen(true);window.addEventListener('xc:ps5:resume',resume);return()=>window.removeEventListener('xc:ps5:resume',resume);},[]);
    const onConnected=useCallback(()=>{void service.refresh();},[service.refresh]);
    const openPair=async()=>{if(!selected||!serviceReady)return;setError('');const message=await pair.start(selected);if(message)setError(message);else setPairOpen(true);};
    const read=async()=>{
        if(!selected||!serviceReady)return;setError('');setAttempt('read');setPairOpen(false);
        if(!ready){const message=await transfer.start(selected);if(message)setError(message);}
        setTransferOpen(true);
    };
    const download=async(owner:string,scope:PS5DecryptScope,titleId:string)=>{
        if(!serviceReady||!owner||!await requireLogin(uiText('从 PS5 下载存档')))return;
        setAttempt('download');setError('');const message=await transfer.startDownload(owner,scope,titleId);if(message)setError(message);
    };
    const choose=async(id:string)=>{if(id&&await requireLogin(uiText('解密所选存档')))await transfer.chooseDecrypt(id);};

    return <div className="studio-page guided-save-page">
        <PageHeader title={uiText('引导式存档')} description={uiText('从备份原存档到替换和传回，在这里一步步完成。')}
            meta={<span className="studio-status-pill">PS5 · {uiText('独立引导')}</span>}/>
        <ol className="guided-page-steps" aria-label={uiText('引导进度')}>
            {['连接服务','备份原存档','选择替换存档','确认传回 PS5'].map((label,i)=><li key={label} className={i<currentStage?'is-complete':i===currentStage?'is-current':''} aria-current={i===currentStage?'step':undefined}><span>{i<currentStage?<Icon name="check" size={16}/>:String(i+1).padStart(2,'0')}</span><strong>{uiText(label)}</strong></li>)}
        </ol>
        {!bridged&&<p className="guided-page-notice" role="status">{uiText('请在 xcsave 客户端中连接 PS5；浏览器预览不会发起局域网操作。')}</p>}
        {error&&<p className="guided-page-error" role="alert">{error}</p>}
        {path?<GuidedSavePanel embedded path={path} bridged={bridged} onStageChange={setStage} close={()=>{setPath('');setStage(0);setError('');}}/>:<div className="guided-page-grid">
            <section className="studio-card guided-page-main">
                <div className="guided-page-kicker"><Icon name={serviceReady&&!manageService?'console':'shield'} size={18}/>{uiText(serviceReady&&!manageService?'第二步 · 保留原始备份':'第一步 · 连接存档服务')}</div>
                {(!serviceReady||manageService)?<><h2>{uiText('先连接你的存档服务')}</h2><p className="guided-page-description">{uiText('选择服务并完成授权，然后继续选择 PS5 和目标游戏。')}</p><SaveServiceCard bridged={bridged} onConnected={onConnected}/>{serviceReady&&<button className="btn" onClick={()=>{setManageService(false);void service.refresh();}}>{uiText('返回引导')}</button>}</>:<>
                    <div className="guided-page-section-head"><div><h2>{uiText('选择要操作的 PS5')}</h2><p>{uiText('主机需开机并与客户端连接同一局域网。')}</p></div><button className="btn sm" disabled={!bridged||scanning||busy} onClick={()=>void scan()}><Icon name="refresh" size={15}/>{uiText(scanning?'正在搜索…':'重新搜索')}</button></div>
                    <div className="guided-page-consoles" role="group" aria-label={uiText('选择主机')}>
                        {consoles.map(c=><button key={c.hostId} className={'guided-console'+(host===c.hostId?' is-selected':'')} aria-pressed={host===c.hostId} disabled={busy} onClick={()=>{setHost(c.hostId);savePreferredConsole(c.hostId);setError('');}}><Icon name="console" size={25}/><span><strong>{c.name||'PS5'}</strong><small>{c.host}</small></span><Icon name={host===c.hostId?'check-circle':'chevron-right'} size={18}/></button>)}
                        {!consoles.length&&<p role="status">{uiText(scanning?'正在搜索同一网络':'尚未发现 PS5')}</p>}
                    </div>
                    <form className="guided-page-manual" onSubmit={e=>{e.preventDefault();const ip=manual.trim();if(!/^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/.test(ip)){setError(uiText('请输入有效的 IPv4 地址，例如 192.168.1.50'));return;}void scan(ip);}}><input aria-label={uiText('主机 IP 地址')} placeholder={uiText('输入主机 IP 地址')} value={manual} onChange={e=>setManual(e.target.value)} disabled={busy}/><button className="btn" disabled={!bridged||scanning||busy}>{uiText('搜索此地址')}</button></form>
                    <div className="guided-page-next"><p>{uiText('选择用户和目标游戏，完成备份后会自动进入替换步骤。原始备份保留在本机。')}</p>
                        <button className="btn primary" disabled={!bridged||!selected||checking||busy} onClick={()=>void ((paired||ready)?read():openPair())}><Icon name={(paired||ready)?'download':'console'} size={17}/>{uiText(checking?'正在检查配对…':(paired||ready)?'选择用户与游戏':'先配对这台 PS5')}</button>
                        {selected&&!busy&&<button className="btn ghost sm" disabled={checking} onClick={()=>{setError('');setRevision(v=>v+1);}}>{uiText('重新检查配对')}</button>}
                        {busy&&<button className="btn primary" onClick={()=>{if(isPS5PairingActive(pair.status)||pair.starting)setPairOpen(true);else setTransferOpen(true);}}>{uiText('查看进行中的任务')}</button>}
                    </div>
                </>}
            </section>
            <aside className="studio-card guided-page-aside"><span className="guided-page-emblem"><Icon name="layers" size={28}/></span><h2>{uiText('每一步，都有确认')}</h2><p>{uiText('先备份，再选择替换内容，最后核对目标主机、用户和存档槽。')}</p><ul><li><Icon name="shield" size={17}/>{uiText('保留原始备份')}</li><li><Icon name="folder" size={17}/>{uiText('支持本地与社区存档')}</li><li><Icon name="check-circle" size={17}/>{uiText('确认后才开始传回')}</li></ul>{serviceReady&&<div className="guided-page-connected"><Icon name="check-circle" size={16}/>{uiText('存档服务已连接')}<button type="button" className="workflow-text-button" disabled={busy} onClick={()=>setManageService(true)}>{uiText('切换服务')}</button></div>}</aside>
        </div>}
        {network&&<LocalNetworkAccess bridged={bridged} connectionError={error} onReady={()=>{setNetwork(false);void scan();}}/>}
        {pairOpen&&<PairingDialog status={pair.status} console={selected} error={error||pair.localError} canRetry={!!selected&&serviceReady} busy={pair.starting} onCancel={()=>void pair.cancel()} onRetry={()=>void openPair()} onReadUsers={paired?()=>void read():undefined} onClose={()=>setPairOpen(false)}/>}
        {transferOpen&&<TransferDialog status={error&&attempt==='read'&&!isPS5TransferActive(transfer.status)?null:transfer.status} console={transfer.status?.hostId===selected?.hostId?selected:null} error={error||transfer.localError} canRetry={!!selected&&serviceReady} busy={transfer.starting} initialScope="game" autoOpenWorkspace openWorkspaceLabel={uiText('继续引导：选择替换存档')} onCancel={()=>void transfer.cancel()} onRetry={()=>void read()} onDownload={serviceReady?download:undefined} onChooseDecrypt={choose} onOpenRawWorkspace={dir=>{setPath(dir);setStage(2);setTransferOpen(false);setError('');}} attempt={attempt} onClose={()=>setTransferOpen(false)}/>}
    </div>;
}

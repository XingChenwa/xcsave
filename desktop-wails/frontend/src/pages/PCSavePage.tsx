import {useEffect,useRef,useState} from 'react';
import type {SaveSource} from '../../bindings/xcsavebeta/models';
import {backend} from '../api';
import {Icon} from '../components/Icon';
import {PageHeader} from '../components/PageHeader';
import {Select} from '../components/Select';
import type {PCSaveLauncherInfo,PCSaveLaunchersState} from '../features/pc-launchers/types';
import {PCSaveLauncherSection} from '../features/pc-launchers/PCSaveLauncherSection';
import {PCSaveSyncDialog} from '../features/pc-launchers/PCSaveSyncDialog';
import {launcherBlockReasonLabel,libraryLauncherLabel,originLauncherLabel,selectedLauncherInfo} from '../features/pc-launchers/model';
import type {VodkaBatchResult,VodkaLibraryState,VodkaRecord} from '../features/vodka/types';
import {VodkaImportCard} from '../features/vodka/VodkaImportCard';
import {VodkaOperationPanel} from '../features/vodka/VodkaOperationPanel';
import {PCSaveSuccessDialog} from '../features/vodka/PCSaveSuccessDialog';
import {useVodkaOperation} from '../features/vodka/useVodkaOperation';
import {TaskCancelled} from '../features/desktop/tasks';
import {uiText} from '../i18n';
import {confirmAction} from '../lib/desktopDialogs';
import {cleanError,formatDateTime,prettySize} from '../lib/format';
import {pcShareFiles} from '../lib/saveReplacement';
import type {ExternalModuleInfo} from '../types';
import './pc-saves.css';

type Props={bridged:boolean;catalog:ExternalModuleInfo[];preferred?:string;share?:SaveSource;
    onShare:(source?:SaveSource)=>void;onCommunity:()=>void;onRefresh:()=>Promise<void>;
    onStandalone:(id:string)=>void;onStop:(id:string)=>Promise<boolean>;onStore:()=>void};

export function PCSavePage({bridged,catalog,share,onShare,onCommunity,onRefresh,onStop,onStore}:Props) {
    const [state,setState]=useState<VodkaLibraryState>();
    const [loading,setLoading]=useState(bridged);
    const [launcherState,setLauncherState]=useState<PCSaveLaunchersState>();
    const [launcherLoading,setLauncherLoading]=useState(bridged);
    const [launcherError,setLauncherError]=useState('');
    const [launcherPending,setLauncherPending]=useState('');
    const [syncOpen,setSyncOpen]=useState(false);
    const operation=useVodkaOperation(bridged);
    const {run,call,setNotice}=operation;
    const busy=loading||operation.busy;
    const [step,setStep]=useState(1);
    const [kind,setKind]=useState<'local'|'import'|'asav'|undefined>(share?'import':undefined);
    const [source,setSource]=useState(share);
    const [path,setPath]=useState('');
    const [slotKey,setSlotKey]=useState('');
    const [activeIds,setActiveIds]=useState<string[]>([]);
    const [historyIds,setHistoryIds]=useState<string[]>([]);
    const [result,setResult]=useState<VodkaBatchResult>();
    const initialRead=useRef<Promise<unknown>|null>(null);
    const launcherAction=useRef(false);
    const heading=useRef<HTMLDivElement>(null);
    const initialStep=useRef(true);
    const tool=catalog.find(t=>t.id==='gta6-story-editor'&&t.ui==='web'&&t.compatible&&!t.disabled&&!!t.pcEditorTitle);
    const records=state?.records||[];
    const active=activeIds.flatMap(id=>{const row=records.find(item=>item.id===id);return row?[row]:[];});
    const saves=state?.saves.filter(row=>row.supported)||[];
    const chosen=saves.find(row=>JSON.stringify([row.provider,row.slot])===slotKey);
    const currentEditor=catalog.find(row=>row.running&&!!row.workspaceId&&activeIds.includes(row.workspaceId));
    const canWrite=!!active.length&&active.length===activeIds.length&&active.every(row=>row.vodka?.folder)&&!!state?.writable;
    const selectedInfo=selectedLauncherInfo(launcherState);
    const selectedLauncherId=launcherState?.selected||selectedInfo?.id||state?.launcher||'';
    const launcherLabel=libraryLauncherLabel(state,launcherState);

    useEffect(()=>{
        if(!bridged){setLoading(false);setLauncherLoading(false);return;}
        let live=true;
        setLauncherLoading(true);
        initialRead.current ||= run(uiText('读取 PC 存档'),async()=>{
            setLauncherError('');
            try {
                const next=await call(uiText('正在检测启动器…'),'scan',backend.pcSaveLaunchers);
                if(live&&next)setLauncherState(next);
            } catch(cause) {
                if(live)setLauncherError(cleanError(cause));
            } finally {
                if(live)setLauncherLoading(false);
            }
            const next=await call(uiText('正在读取存档列表…'),'scan',backend.vodkaSaveLibrary);
            if(live)setState(next);
        }).finally(()=>{if(live){setLoading(false);setLauncherLoading(false);}});
        return()=>{live=false;};
    },[bridged]);
    useEffect(()=>{if(share){setSource(share);setKind('import');setStep(1);}},[share?.id]);
    useEffect(()=>{if(initialStep.current){initialStep.current=false;return;}heading.current?.focus();},[step]);

    /** Reset the manage flow when the selected launcher changes, keeping a deep-linked share in import mode. */
    function resetForLauncher() {
        setStep(1);setSlotKey('');setPath('');setActiveIds([]);setResult(undefined);
        const importing=kind==='import'||!!share;
        setKind(importing?'import':undefined);
        setSource(importing?(share||source):undefined);
    }
    async function refresh() {
        setLauncherError('');
        try {
            const next=await call(uiText('正在检测启动器…'),'scan',backend.pcSaveLaunchers);
            if(next)setLauncherState(next);
        } catch(cause) {
            setLauncherError(cleanError(cause));
        }
        setState(await call(uiText('正在读取存档列表…'),'scan',backend.vodkaSaveLibrary));
        await call(uiText('正在刷新客户端列表…'),undefined,onRefresh);
    }
    function retryLaunchers(){void run(uiText('刷新 PC 存档'),refresh);}
    async function selectLauncher(id:string) {
        if(!bridged||busy||launcherAction.current)return;
        launcherAction.current=true;
        setLauncherPending(id);
        try {
            await run(uiText('切换启动器'),async()=>{
                const previous=launcherState?.selected||state?.launcher||'';
                const next=await call(uiText('正在切换启动器…'),'scan',()=>backend.selectPCSaveLauncher(id));
                if(!next)throw new TaskCancelled();
                setLauncherState(next);
                setLauncherError('');
                const switching=next.selected!==previous||id!==previous;
                if(switching) {
                    resetForLauncher();
                    // Never keep the previous launcher's slots while the new library is loading.
                    setState(undefined);
                }
                setState(await call(uiText('正在读取存档列表…'),'scan',backend.vodkaSaveLibrary));
            });
        } finally {
            launcherAction.current=false;
            setLauncherPending('');
        }
    }
    async function pickLauncherFolder(info:PCSaveLauncherInfo) {
        if(!bridged||busy||launcherAction.current)return;
        const previous=launcherState?.selected||'';
        launcherAction.current=true;
        setLauncherPending(info.id);
        try {
            await run(uiText('选择存档目录'),async()=>{
                const next=await call(uiText('请选择启动器存档目录…'),'scan',()=>backend.selectPCSaveLauncherFolder(info.id,''));
                if(!next)throw new TaskCancelled();
                const updated=next.launchers?.find(row=>row.id===info.id);
                const folderChanged=(updated?.folder||'')!==(info.folder||'');
                const selectionChanged=next.selected!==previous;
                // The backend returns an unchanged state when the native picker is cancelled.
                if(!folderChanged&&!selectionChanged)throw new TaskCancelled();
                setLauncherState(next);
                setLauncherError('');
                // The folder or selected launcher changed; drop stale copies/library for the old target.
                resetForLauncher();
                setState(undefined);
                setState(await call(uiText('正在读取存档列表…'),'scan',backend.vodkaSaveLibrary));
                setSlotKey('');setPath('');
                setNotice(uiText('启动器存档目录已更新。'));
            });
        } finally {
            launcherAction.current=false;
            setLauncherPending('');
        }
    }
    async function chooseFolder(pasted=false) {
        const next=await call(uiText('请选择启动器存档目录…'),'scan',()=>backend.selectVodkaFolder(pasted?path:''));
        if(next.cancelled)throw new TaskCancelled();
        setState(next);setSlotKey('');setPath('');setLauncherError('');
        try {
            const nextLaunchers=await backend.pcSaveLaunchers();
            if(nextLaunchers)setLauncherState(nextLaunchers);
        } catch { /* Cards refresh on the next scan; the library state stays authoritative. */ }
        setNotice(uiText('启动器存档目录已更新。'));
    }
    async function chooseSource(folder:boolean) {
        const name=await call(uiText('请选择存档 ZIP、ASAV 或文件夹…'),undefined,()=>backend.pickSaveSource(folder));
        if(!name)throw new TaskCancelled();
        const next=await call(uiText('正在读取并校验整份存档…'),undefined,()=>backend.inspectSaveSource(name,true));
        if(!pcShareFiles(next).length)throw Error(uiText('这份存档没有支持的 GTA VI 剧情槽位'));
        setSource(next);onShare(undefined);setNotice(uiText('存档已读取，点击下一步选择替换目标。'));
    }
    async function ready(ids:string[]) {
        setActiveIds(ids);setStep(3);operation.setResult(ids[0]);
        setNotice(uiText('编辑副本已准备好。可以编辑，也可以直接预览并替换。'));
        await refresh();
    }
    async function openRecord(row:VodkaRecord) {
        await call(uiText('正在启动内置浏览器编辑器…'),undefined,()=>backend.launchExternalModule(row.module,row.id));
        await refresh();
    }
    async function write() {
        const plans=await call(uiText('正在检查全部写回目标…'),'preview-batch',()=>backend.previewVodkaSaves(activeIds));
        const changed=plans.filter(row=>row.changed);
        if(!changed.length){setNotice(uiText('副本没有修改，无需写回。'));return;}
        const yes=await call(uiText('等待确认替换，尚未修改游戏存档。'),undefined,()=>confirmAction({
            title:activeIds.length>1?uiText('确认替换全部槽位'):uiText('确认替换存档'),tone:'warning',confirmText:uiText('备份并替换'),
            message:uiText('请先退出游戏并暂停云同步。将先检查全部目标版本，再逐槽备份、替换和回读校验。'),
            detail:plans.map(row=>`${row.slot} · v${row.version} → ${row.changed?uiText('新版本'):uiText('内容相同')} · ${prettySize(row.size)}`).join('\n'),
        }));
        if(!yes)throw new TaskCancelled();
        const next=await call(uiText('正在备份并替换存档…'),'write-batch',()=>backend.writeVodkaSaves(activeIds));
        setResult(next);setActiveIds(next.pending);
        setNotice(next.failed?`${uiText('已处理')} ${next.completed.length} / ${next.total}`:uiText('存档已替换并通过回读校验，原始备份已保留。'));
        await refresh();
        if(next.failed)throw Error(next.failed);
    }
    async function exportAll() {
        if(!await call(uiText('正在导出整份 PC 存档…'),'export-collection',()=>backend.exportVodkaCollection(activeIds)))throw new TaskCancelled();
        setNotice(uiText('整份 PC 存档 ZIP 已保存，可以在存档分享中提交，也可以在其他客户端导入。'));
    }
    /** Refresh the page after a sync; when the target is the selected launcher, reload its library too. */
    async function handleSynced(target:string) {
        try {
            const next=await backend.pcSaveLaunchers();
            if(next)setLauncherState(next);
            const current=next?.selected||launcherState?.selected||state?.launcher||'';
            if(target===current) {
                setSlotKey('');setPath('');setActiveIds([]);
                if(step===3)setStep(1);
                // The synced target now has new versions; drop the stale snapshot while reloading.
                setState(undefined);
                setState(await backend.vodkaSaveLibrary());
            }
            setLauncherError('');
        } catch (cause) {
            // Keep the sync result dialog usable; show the refresh failure on the page behind it.
            setLauncherError(cleanError(cause));
        }
    }
    function reset() {setStep(1);setKind(undefined);setSource(undefined);setActiveIds([]);onShare(undefined);operation.dismiss();}

    const folderPicker=<div className="pc-folder-picker">
        <div><Icon name="folder" size={19}/><span>{state?.folder||uiText('尚未选择存档目录')}</span>
            <button className="btn sm" disabled={!bridged||busy} onClick={()=>void run(uiText('选择存档目录'),()=>chooseFolder())}>{state?.folder?uiText('更改目录'):uiText('选择目录')}</button></div>
        <details><summary>{uiText('手动输入目录')}</summary><form className="pc-find" onSubmit={event=>{event.preventDefault();if(path.trim())void run(uiText('读取存档目录'),()=>chooseFolder(true));}}>
            <label><input aria-label={uiText('存档目录路径')} value={path} disabled={!bridged||busy} onChange={event=>setPath(event.target.value)} placeholder={uiText('选择启动器的 data 目录或存档目录')}/></label>
            <button className="btn sm" disabled={!bridged||busy||!path.trim()}>{uiText('读取目录')}</button></form></details>
    </div>;

    return <div className="studio-page pc-saves" aria-busy={busy}>
        <PageHeader title={uiText('PC 存档')} description={uiText('选择启动器并管理 GTA VI 剧情存档：选择槽位、预览并替换，也可以在不同启动器之间同步进度并自动备份目标存档。')}
            actions={<><button className="btn" disabled={busy} onClick={onCommunity}><Icon name="share" size={16}/>{uiText('存档分享')}</button>
                <button className="btn" disabled={!bridged||busy} onClick={()=>void run(uiText('刷新 PC 存档'),refresh)}><Icon name="refresh" size={16}/>{uiText('刷新')}</button></>}/>
        <PCSaveLauncherSection state={launcherState} loading={launcherLoading} busy={busy} bridged={bridged} error={launcherError} pendingId={launcherPending}
            onSelect={id=>void selectLauncher(id)} onChooseFolder={info=>void pickLauncherFolder(info)} onRetry={retryLaunchers} onOpenSync={()=>setSyncOpen(true)}/>
        <nav className="pc-step-nav" aria-label={uiText('PC 存档操作步骤')}><ol>{['选择来源','确认目标','编辑与替换'].map((label,index)=><li key={label} aria-current={step===index+1?'step':undefined} data-complete={step>index+1||undefined}>
            <button type="button" disabled={busy||index+1>step||(index===1&&kind!=='import')} onClick={()=>setStep(index+1)}><span>{step>index+1?<Icon name="check" size={15}/>:index+1}</span><strong>{uiText(label)}</strong></button></li>)}</ol></nav>
        <div ref={heading} className="pc-step-anchor" tabIndex={-1}/>
        {step===1&&<section className="studio-card pc-step-card">
            <div className="pc-step-heading"><span>01</span><div><h2>{uiText('从哪里开始？')}</h2><p>{uiText('选择一种方式，下一步只显示这次操作需要的内容。')}</p></div></div>
            <div className="pc-start-options" role="group" aria-label={uiText('存档来源')}>
                <button type="button" aria-pressed={kind==='local'} disabled={busy} onClick={()=>setKind('local')}><Icon name="monitor" size={23}/><strong>{uiText('本机存档')}</strong><small>{state?.autoDetected?`${uiText('已自动检测')} ${launcherLabel} ${uiText('存档目录')}`:`${uiText('打开')} ${launcherLabel} ${uiText('当前进度')}`}</small></button>
                <button type="button" aria-pressed={kind==='import'} disabled={busy} onClick={()=>setKind('import')}><Icon name="upload" size={23}/><strong>{uiText('导入整份存档')}</strong><small>{uiText('PC / PS5 ZIP 或存档文件夹')}</small></button>
                <button type="button" aria-pressed={kind==='asav'} disabled={busy} onClick={()=>setKind('asav')}><Icon name="file" size={23}/><strong>{uiText('独立 ASAV')}</strong><small>{uiText('编辑并另存一个副本')}</small></button>
            </div>
            {kind==='local'&&<div className="pc-source-body">{folderPicker}<label className="pc-field">{uiText('选择本机剧情存档')}<Select label={uiText('选择本机剧情存档')} value={slotKey} disabled={busy||!saves.length}
                onChange={setSlotKey} options={[{value:'',label:uiText('请选择存档槽位'),disabled:true},...saves.map(row=>({value:JSON.stringify([row.provider,row.slot]),label:`${row.title||row.slot} · v${row.version}`,detail:`${row.slot} · ${row.provider}`,icon:'file' as const}))]}/></label>
                {!saves.length&&<p className="pc-step-note">{busy&&!state?uiText('正在读取存档列表…'):!state?uiText('尚未读取到存档列表，请点击上方「刷新」重试。'):state.folder?uiText('请先在游戏中保存一次，再刷新存档列表。'):uiText('尚未读取到剧情存档，请先在上方为当前启动器选择存档目录。')}</p>}
            </div>}
            {kind==='import'&&<div className="pc-source-body">
                {share&&<p className="pc-step-note">{uiText('此分享尚未写入')} {launcherLabel}{uiText('。下载记录继续保留，确认替换后才会写入游戏。')}</p>}
                <div className="pc-import-drop"><Icon name="file" size={26}/><strong>{source?source.title:uiText('选择要导入的存档')}</strong>
                    <p>{source?`${pcShareFiles(source).length} ${uiText('个剧情槽位')} · ${prettySize(source.size)}`:uiText('支持整份 PC 存档、VODKA 版本 ZIP，以及已解密的 PS5 存档。')}</p>
                    {!!source?.excludedSlots&&<p>{uiText('已排除非剧情槽位：')} {source.excludedSlots}。{uiText('只导入剧情进度，本机设置和账号继续保留。')}</p>}
                    <div className="pc-buttons"><button className="btn" disabled={!bridged||busy} onClick={()=>void run(uiText('读取整份存档'),()=>chooseSource(false))}>{source?uiText('重新选择 ZIP / ASAV'):uiText('选择 ZIP / ASAV')}</button>
                        <button className="btn" disabled={!bridged||busy} onClick={()=>void run(uiText('读取存档文件夹'),()=>chooseSource(true))}>{uiText('选择文件夹')}</button></div>
                </div>
            </div>}
            {kind==='asav'&&<p className="pc-source-body pc-step-note">{uiText('选择 Xbox ASAV v2 文件，先生成编辑副本；支持的 PS5 / Xbox 存档可直接在本机转换与编辑副本。无需额外导入密钥文件。')}</p>}
            {kind==='local'&&!tool&&<p className="pc-step-note"><button className="btn sm" onClick={onStore}>{uiText('安装 GTA VI 内置浏览器修改器')}</button></p>}
            <footer className="pc-step-footer"><span>{uiText('原始文件继续保留，确认替换前不会写入游戏。')}</span>
                <button className="btn primary" disabled={!bridged||busy||!kind||(kind==='import'&&!pcShareFiles(source).length)||(kind==='local'&&(!chosen||!tool||tool.running))||(kind==='asav'&&(!tool||tool.running))}
                    onClick={()=>{if(kind==='import'){setStep(2);operation.dismiss();return;}void run(uiText('准备编辑副本'),async()=>{
                        const id=kind==='asav'?await call(uiText('请选择 ASAV 文件…'),'prepare',()=>backend.chooseVodkaASAV(tool!.id)):
                            await call(uiText('正在准备编辑副本…'),'prepare',()=>backend.prepareVodkaSave(state!.folder,chosen!.provider,chosen!.slot,tool!.id));
                        if(!id)throw new TaskCancelled();await ready([id]);
                    });}}>{kind==='asav'?uiText('打开 ASAV 副本'):uiText('下一步')}<Icon name="chevron-right" size={16}/></button></footer>
        </section>}
        {step===2&&source&&<VodkaImportCard bridged={bridged} busy={busy} state={state} source={source} run={run} call={call} ready={ready} onBack={()=>setStep(1)} folderPicker={folderPicker}/>}
        {step===3&&<section className="studio-card pc-step-card">
            <div className="pc-step-heading"><span>03</span><div><h2>{uiText('编辑与替换')}</h2><p>{uiText('可以直接替换导入的进度；需要调整内容时，先打开内置浏览器编辑。')}</p></div></div>
            <div className="pc-match-list">{active.map(row=><article className="pc-copy-row" key={row.id} id={'pc-record-'+row.id}><Icon name="file" size={20}/><div><strong>{row.sourceName||row.slot.number}</strong><small>{row.importedFrom||uiText('本机存档副本')} · {row.vodka?.folder?`${originLauncherLabel(row.vodka,launcherState,launcherLabel)} · v${row.vodka.version}`:row.vodka?.archiveDigest?'ZIP · v'+row.vodka.version:uiText('独立 ASAV 副本')}</small></div>
                <button className="btn sm" disabled={!bridged||busy||!tool||!!currentEditor||tool.running} onClick={()=>void run(uiText('编辑存档副本'),()=>openRecord(row))}>{uiText('打开编辑器')}</button></article>)}</div>
            {currentEditor&&<div className="pc-editor-notice"><Icon name="info" size={18}/><p>{uiText('编辑器正在运行。完成修改后，请先保存并停止编辑器，再替换或导出。')}</p>
                <button className="btn sm" disabled={busy} onClick={()=>void run(uiText('返回编辑器'),()=>call(uiText('正在显示内置浏览器编辑器…'),undefined,()=>backend.launchExternalModule(currentEditor.id,currentEditor.workspaceId)))}>{uiText('返回编辑器')}</button>
                <button className="btn sm primary" disabled={busy} onClick={()=>void run(uiText('保存后停止模块'),async()=>{if(!await call(uiText('正在保存并停止编辑器…'),undefined,()=>onStop(currentEditor.id)))throw new TaskCancelled();await refresh();})}>{uiText('保存并停止编辑器')}</button></div>}
            {!tool&&<button className="btn" onClick={onStore}>{uiText('安装 GTA VI 内置浏览器修改器')}</button>}
            <p className="pc-step-note"><Icon name="shield" size={16}/>{uiText('替换前请退出游戏并暂停云同步。每个槽位先备份，再写入新版本并回读校验。')}</p>
            {!canWrite&&!!active.length&&<p className="pc-step-note">{state?.writeReason?launcherBlockReasonLabel(state.writeReason):uiText('此副本可编辑和导出；直接替换需要选择本机存档目录。')}</p>}
            <details className="pc-more-actions"><summary>{uiText('其他导出方式')}</summary><div className="pc-buttons">
                {active.length===1&&<button className="btn sm" disabled={busy||!!currentEditor||!bridged} onClick={()=>void run(uiText('另存 ASAV'),async()=>{if(!await call(uiText('正在导出 ASAV 副本…'),'export-asav',()=>backend.exportPCASAV(active[0].id)))throw new TaskCancelled();setNotice(uiText('ASAV 副本已另存并校验。'));})}>{uiText('另存 ASAV')}</button>}
                {active.length===1&&active[0].vodka?.archiveDigest&&<button className="btn sm" disabled={busy||!!currentEditor||!bridged} onClick={()=>void run(uiText('导出 VODKA 版本 ZIP'),async()=>{if(!await call(uiText('正在生成并导出 VODKA ZIP…'),'export-zip',()=>backend.exportVodkaVersion(active[0].id)))throw new TaskCancelled();setNotice(uiText('VODKA 版本 ZIP 已另存，请勿覆盖已有版本目录。'));})}>{uiText('导出 VODKA 版本 ZIP')}</button>}
            </div></details>
            <footer className="pc-step-footer"><button className="btn" disabled={busy} onClick={reset}>{uiText('开始新的操作')}</button><div className="pc-buttons">
                <button className="btn" disabled={!bridged||busy||!!currentEditor||!active.length} onClick={()=>void run(uiText('导出整份 PC 存档'),exportAll)}>{uiText('导出副本 ZIP')}</button>
                <button className="btn primary" disabled={!bridged||busy||!!currentEditor||!canWrite} onClick={()=>void run(uiText('预览并替换存档'),write)}>{uiText(active.length>1?'预览并全部替换':'预览并替换')}<Icon name="chevron-right" size={16}/></button></div></footer>
        </section>}
        {!result&&<VodkaOperationPanel state={operation.feedback} onClose={operation.dismiss} inline onViewResult={operation.feedback?.resultId?()=>setStep(3):undefined}/>}
        {state?.warnings?.map((warning,index)=><p className="pc-inline-error" role="alert" key={index}>{uiText(warning)}</p>)}
        <details className="studio-card pc-history"><summary><Icon name="history" size={17}/>{uiText('历史编辑副本')}<span>{records.length}</span></summary>
            {!records.length&&<p className="pc-guide">{uiText('准备好的编辑副本会保留在这里，可随时继续。')}</p>}
            {records.map(row=><label className="pc-history-row" key={row.id}><input type="checkbox" disabled={busy} checked={historyIds.includes(row.id)} onChange={event=>setHistoryIds(previous=>event.target.checked?[...previous,row.id]:previous.filter(id=>id!==row.id))}/><div><strong>{row.sourceName||row.slot.number}</strong><small>{formatDateTime(row.created)} · {row.importedFrom||uiText('本机副本')}</small></div>
                <button type="button" className="btn sm" disabled={busy} onClick={()=>{setActiveIds([row.id]);setStep(3);operation.dismiss();}}>{uiText('继续')}</button></label>)}
            <div className="pc-buttons"><button className="btn sm" disabled={busy||!historyIds.length} onClick={()=>{setActiveIds(historyIds);setStep(3);operation.dismiss();}}>{uiText('使用选中的副本')}</button>
                <button className="btn sm" disabled={!bridged||busy} onClick={()=>void run(uiText('打开历史备份'),()=>call(uiText('正在打开备份目录…'),undefined,backend.openVodkaBackups))}>{uiText('打开历史备份')}</button></div>
        </details>
        <details className="pc-help"><summary>{uiText('支持范围与操作说明')}</summary><p>{uiText('支持 VODKA、Tequila、LarpCity、Darner 与 CNF Launcher，均仍为实验性。直接写回支持 Windows / Linux；其他平台可编辑副本并导出。整包包含全部支持的剧情槽位，保留本机账号和配套文件；不会导入启动器配置、浏览器数据或其他游戏。')}</p>
            <p>{uiText('启动器之间同步只复制已选剧情槽位；写入前会自动完整备份目标存档，较新或相同的目标槽位默认不选中，需要手动勾选。')}</p>
            <p>{uiText('支持的 PS5 / Xbox 存档可直接在本机转换与编辑副本。无需额外导入密钥文件。')}</p>
            {tool&&<p>{tool.name} · {uiText('内置浏览器')} · {tool.id}</p>}
        </details>
        {result&&<PCSaveSuccessDialog result={result} onClose={()=>{const complete=!result.failed&&!result.pending.length;setResult(undefined);if(complete)reset();}}/>}
        {syncOpen&&<PCSaveSyncDialog launchers={launcherState?.launchers||[]} selected={selectedLauncherId} bridged={bridged} onClose={()=>setSyncOpen(false)} onSynced={target=>handleSynced(target)}/>}
    </div>;
}

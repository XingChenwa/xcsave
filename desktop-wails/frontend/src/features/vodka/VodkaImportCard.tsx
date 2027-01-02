import {useEffect,useState,type ReactNode} from 'react';
import type {SaveSource} from '../../../bindings/xcsavebeta/models';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {Select} from '../../components/Select';
import {uiText} from '../../i18n';
import {pcShareFiles} from '../../lib/saveReplacement';
import {libraryLauncherLabel} from '../pc-launchers/model';
import {TaskCancelled} from '../desktop/tasks';
import type {VodkaCall,VodkaRun} from './useVodkaOperation';
import type {VodkaLibraryState,VodkaVersionTemplate} from './types';
import {importSlot,matchVodkaSlots} from './wizard';

type Props={bridged:boolean;busy:boolean;state?:VodkaLibraryState;source:SaveSource;
    run:VodkaRun;call:VodkaCall;ready:(ids:string[])=>Promise<void>;onBack:()=>void;folderPicker:ReactNode};

export function VodkaImportCard({bridged,busy,state,source,run,call,ready,onBack,folderPicker}:Props) {
    const stories=pcShareFiles(source);
    const [all,setAll]=useState(stories.length>1);
    const [file,setFile]=useState(stories[0]||'');
    const [mode,setMode]=useState('folder');
    const [provider,setProvider]=useState('');
    const [target,setTarget]=useState('');
    const [template,setTemplate]=useState<VodkaVersionTemplate>();
    const saves=state?.saves.filter(row=>row.supported)||[];
    const providers=Array.from(new Set(saves.map(row=>row.provider)));
    const selectedProvider=providers.includes(provider)?provider:providers.length===1?providers[0]:'';
    const keyFor=(row:typeof saves[number])=>JSON.stringify([row.provider,row.slot]);
    const preferred=saves.filter(row=>row.slot===importSlot(file)&&(!selectedProvider||row.provider===selectedProvider));
    const destination=saves.find(row=>keyFor(row)===target)||(preferred.length===1?preferred[0]:undefined);
    const batch=all&&mode==='folder'&&stories.length>1;
    const matches=matchVodkaSlots(stories,saves,selectedProvider);
    const disabled=!bridged||busy;
    const localLauncher=libraryLauncherLabel(state);
    const canPrepare=!!source.id&&!!file&&(mode==='zip'?!!template:!!state?.folder&&(providers.length<=1||!!selectedProvider)&&(batch?matches.every(row=>!!row.target):!!destination));
    useEffect(()=>{setFile(stories[0]||'');setAll(stories.length>1);setMode('folder');setTarget('');setTemplate(undefined);},[source.id]);

    async function prepare() {
        if(!canPrepare)return;
        const ids=batch?await call(uiText('正在校验并生成全部导入副本…'),'import-batch',()=>backend.prepareVodkaImports(source.id,state!.folder,selectedProvider,stories)):
            [await call(uiText('正在生成导入副本…'),'import',()=>backend.prepareVodkaImport({sourceId:source.id,file,
                templateId:mode==='zip'?template!.id:'',folder:mode==='folder'?state!.folder:'',provider:mode==='folder'?destination!.provider:'',
                slot:mode==='zip'?template!.slot:destination!.slot,expectedVersion:mode==='folder'?destination!.version:undefined}))];
        await ready(ids);
    }

    return <section className="studio-card pc-step-card">
        <div className="pc-step-heading"><span>02</span><div><h2>{uiText('确认导入目标')}</h2><p>{uiText('先生成独立副本，下一步再决定是否替换游戏存档。')}</p></div></div>
        <div className="pc-source-summary"><Icon name="file" size={20}/><div><strong>{source.title}</strong><small>{stories.length} {uiText('个剧情槽位')}</small></div></div>
        {stories.length>1&&<fieldset className="pc-choice-group"><legend>{uiText('导入范围')}</legend>
            <label><input type="radio" name="pc-import-range" checked={!all} disabled={disabled} onChange={()=>setAll(false)}/><span>{uiText('单个槽位')}</span></label>
            <label><input type="radio" name="pc-import-range" checked={all} disabled={disabled||mode==='zip'} onChange={()=>setAll(true)}/><span>{uiText('全部槽位')} <small>{stories.length}</small></span></label>
        </fieldset>}
        {!batch&&<label className="pc-field">{uiText('来源槽位')}<Select label={uiText('来源槽位')} value={file} disabled={disabled} onChange={value=>{setFile(value);setTarget('');}}
            options={stories.map(name=>({value:name,label:name,icon:'file'}))}/></label>}
        <fieldset className="pc-choice-group"><legend>{uiText('替换目标')}</legend>
            <label><input type="radio" name="pc-import-mode" checked={mode==='folder'} disabled={disabled} onChange={()=>setMode('folder')}/><span>{uiText('本机')} {localLauncher}<small>{uiText('推荐')}</small></span></label>
            <label><input type="radio" name="pc-import-mode" checked={mode==='zip'} disabled={disabled} onChange={()=>{setMode('zip');setAll(false);}}/><span>{uiText('ZIP 模板')}<small>{uiText('另存副本')}</small></span></label>
        </fieldset>
        {mode==='folder'?<>
            {folderPicker}
            {providers.length>1&&<label className="pc-field">{uiText('目标玩家目录')}<Select label={uiText('目标玩家目录')} value={selectedProvider} disabled={disabled} onChange={value=>{setProvider(value);setTarget('');}}
                options={[{value:'',label:uiText('请选择一个玩家目录'),disabled:true},...providers.map(value=>({value,label:value}))]}/></label>}
            {batch?<div className="pc-match-list" aria-label={uiText('全部槽位匹配预览')}>
                <div className="pc-match-head"><strong>{uiText('将导入全部槽位')}</strong><span>{matches.filter(row=>row.target).length} / {matches.length}</span></div>
                {matches.map(row=><div className="pc-match-row" key={row.file}><span>{row.file}</span><Icon name="chevron-right" size={14}/><span>{row.target?`${row.target.slot} · v${row.target.version}`:uiText(row.issue==='duplicate'?'来源槽位重复':row.issue==='ambiguous'?'目标不唯一':'未找到目标槽位')}</span></div>)}
                {matches.some(row=>!row.target)&&<p className="pc-inline-error" role="alert">{uiText('请为每个来源准备对应的本机槽位，或改为单个导入。不会跳过未匹配的槽位并报告全部成功。')}</p>}
            </div>:<label className="pc-field">{uiText('目标存档槽位')}<Select label={uiText('目标存档槽位')} value={destination?keyFor(destination):''} disabled={disabled||!saves.length} onChange={setTarget}
                options={[{value:'',label:uiText('请选择目标槽位'),disabled:true},...saves.filter(row=>!selectedProvider||row.provider===selectedProvider).map(row=>({value:keyFor(row),label:`${row.slot} · v${row.version}`,detail:row.provider,icon:'file' as const}))]}/></label>}
        </>:<div className="pc-template-pick"><button className="btn" disabled={disabled} onClick={()=>void run(uiText('读取 VODKA ZIP 模板'),async()=>{
            const next=await call(uiText('请选择 vN.zip 模板…'),'template',()=>backend.inspectVodkaTemplate());
            if(!next?.id)throw new TaskCancelled();setTemplate(next);
        })}><Icon name="folder" size={16}/>{uiText('选择 vN.zip 模板')}</button>
            {template&&<p>{template.name} · {template.slot} · v{template.version}</p>}
            <small>{uiText('模板用于生成单个版本 ZIP，无法确认本机当前版本，也不会自动写入游戏。')}</small>
        </div>}
        <p className="pc-step-note"><Icon name="shield" size={16}/>{uiText('保留目标账号和配套文件；原始存档不会在这一步被替换。')}</p>
        <footer className="pc-step-footer"><button className="btn" disabled={busy} onClick={onBack}><Icon name="chevron-left" size={16}/>{uiText('上一步')}</button>
            <button className="btn primary" disabled={disabled||!canPrepare} onClick={()=>void run(uiText('生成导入副本'),prepare)}>{uiText('生成副本并继续')}<Icon name="chevron-right" size={16}/></button></footer>
    </section>;
}

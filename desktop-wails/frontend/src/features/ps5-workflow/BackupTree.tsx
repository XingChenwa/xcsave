import {useEffect,useId,useLayoutEffect,useMemo,useRef,useState,type ComponentProps,type ReactNode,type MouseEvent} from 'react';
import {uiText} from '../../i18n';
import {Icon} from '../../components/Icon';
import {Select,type SelectItem} from '../../components/Select';
import {PS5BackupList} from '../../components/PS5BackupList';
import {RawWorkspaceDialog} from '../../components/RawWorkspaceDialog';
import {prettySize,formatDateTime,cleanError} from '../../lib/format';
import {copyText} from '../../lib/clipboard';
import {backend} from '../../api';
import type {ExternalModuleInfo,RawWorkspaceManifest,PS5Backup} from '../../types';
import {branchExpanded,toggleLibraryBranch,type LibraryView,type BackupSourceGroup} from './library-tree';
import {libraryFiles,libraryBackupKey,fileGroupSize,type LibraryFile} from './library-files';
import type {LibraryFilters} from './model';
import './library-tree.css';

type ListProps=Omit<ComponentProps<typeof PS5BackupList>,'onDecrypt'|'onReplace'|'onImportPS5'>;
type Props=ListProps&{
    view:LibraryView;onViewChange:(view:LibraryView)=>void;query:string;filters:LibraryFilters;
    sources:SelectItem[];owners:SelectItem[];platforms:SelectItem[];
    onFiltersChange:(patch:Partial<LibraryFilters>)=>void;onFilterSource:(source:string)=>void;onResetFilters:()=>void;
    onOpenLocal?:()=>void;switcher:ReactNode;editors:ExternalModuleInfo[];onRefreshEditors:()=>Promise<void>;
    onEditorLaunched:(workspace:RawWorkspaceManifest,module:ExternalModuleInfo)=>void;
};
type Phase='browse'|'select'|'edit';

function sourceName(source:BackupSourceGroup){
    return source.kind==='local'?uiText('本地导入'):source.kind==='unknown'?uiText('未记录主机'):source.name||source.address||'PS5';
}
export function libraryFileName(file:LibraryFile){
    return file.kind==='workspace'?uiText('可编辑工作区'):file.kind==='record'?`${uiText('备份记录')} · ${file.name}`:file.name;
}
function fileKind(file:LibraryFile){
    return uiText(file.kind==='workspace'?'工作区':file.kind==='original'?'原始备份':file.kind==='record'?'备份记录':file.editable?'可编辑文件':'文件记录');
}
function displayBytes(value:number|undefined){
    return value===undefined?'—':value>=1024*1024?(value/(1024*1024)).toFixed(1)+' MiB':prettySize(value);
}
function backupOrigin(backup:PS5Backup){
    return uiText(backup.localOnly?'本地导入':backup.hostId||backup.host?'设备备份':'来源未记录');
}
function backupLabel(backup:PS5Backup){
    const date=formatDateTime(backup.createdAt);
    return `${uiText('备份')} · ${date==='—'?backup.timestamp||backup.id:date}`;
}

export function BackupTree({view,onViewChange,query,filters,sources,owners,platforms,onFiltersChange,onFilterSource,onResetFilters,onOpenLocal,switcher,editors,onRefreshEditors,onEditorLaunched,...list}:Props){
    const prefix=useId();
    const [phase,setPhase]=useState<Phase>('browse');
    const [selectedKey,setSelectedKey]=useState('');
    const [tab,setTab]=useState<'file'|'backup'>('file');
    const [notice,setNotice]=useState('');
    const [failure,setFailure]=useState('');
    const [localBusy,setLocalBusy]=useState('');
    const operation=useRef(false);
    const [searchView,setSearchView]=useState<{query:string;view:LibraryView}>();
    const root=useRef<HTMLDivElement>(null),heading=useRef<HTMLHeadingElement>(null),tree=useRef<HTMLDivElement>(null);
    const scroll=useRef(0);
    const catalog=useMemo(()=>libraryFiles(list.backups,query),[list.backups,query]);
    const currentFiles=useRef(catalog.files);
    currentFiles.current=catalog.files;
    const selected=catalog.files.find(file=>file.key===selectedKey);
    const searching=!!query.trim();
    const current=searching?(searchView?.query===query?searchView.view:{mode:'grouped' as const,openness:'all' as const,branches:[]}):view;
    const branches=useMemo(()=>new Map(current.branches),[current.branches]);
    const expanded=(key:string)=>branchExpanded(current,key,0,branches);
    const update=(next:LibraryView)=>{if(searching)setSearchView({query,view:next});else onViewChange(next);};
    const toggle=(key:string)=>update(toggleLibraryBranch(current,key,0));
    const canEdit=!!selected?.editable&&list.bridged&&!list.busyOpen&&!localBusy;
    const rowLookup=useMemo(()=>{
        const map=new Map<string,LibraryFile[]>();
        for(const file of catalog.files){const rows=map.get(file.gameKey)||[];rows.push(file);map.set(file.gameKey,rows);}
        return map;
    },[catalog.files]);
    const backupRows=useMemo(()=>{
        const map=new Map<string,LibraryFile[]>();
        for(const file of catalog.files){const rows=map.get(file.backupKey)||[];rows.push(file);map.set(file.backupKey,rows);}
        return map;
    },[catalog.files]);

    useEffect(()=>{
        if(selectedKey&&!selected){
            setSelectedKey('');setPhase('browse');setFailure('');setNotice(uiText('所选条目已不在当前结果中，请重新选择。'));
        }else if(phase==='edit'&&selected&&!selected.editable){
            setPhase('select');setFailure(uiText('当前条目没有可用的本地编辑副本。'));
        }
    },[selectedKey,selected,phase]);
    useLayoutEffect(()=>{
        if(phase==='browse'&&tree.current)tree.current.scrollTop=scroll.current;
        if(phase!=='browse'){root.current?.scrollIntoView({block:'start'});heading.current?.focus({preventScroll:true});}
    },[phase]);

    const resolveFile=(file:LibraryFile)=>{
        const current=currentFiles.current.find(entry=>entry.key===file.key);
        if(!current)setFailure(uiText('所选条目已不在当前结果中，请重新选择。'));
        return current;
    };
    const pick=(entry:LibraryFile,nextTab:'file'|'backup'='file',nextPhase:'select'|'edit'='select')=>{
        const file=resolveFile(entry);
        if(!file||nextPhase==='edit'&&(!file.editable||!list.bridged||list.busyOpen||operation.current))return;
        scroll.current=tree.current?.scrollTop||0;
        setSelectedKey(file.key);setTab(nextTab);setFailure('');setNotice('');setPhase(nextPhase);
    };
    const browse=()=>{setPhase('browse');setFailure('');};
    const copy=async(entry:LibraryFile,details=false)=>{
        const file=resolveFile(entry);if(!file)return;
        setFailure('');
        const backup=file.backup;
        const text=details?JSON.stringify({fileName:libraryFileName(file),kind:file.kind,size:file.size,backupId:backup.id,titleId:backup.titleId,game:backup.titleName,user:backup.owner,userName:backup.ownerName,hostId:backup.hostId,host:backup.host,hostName:backup.hostName,localOnly:!!backup.localOnly,backupPath:backup.downloadDir,workspacePath:backup.workspacePath},null,2):libraryFileName(file);
        try{await copyText(text);setNotice(uiText(details?'备份信息已复制。':'名称已复制。'));}catch(cause){setFailure(cleanError(cause));}
    };
    const runLocal=async(entry:LibraryFile,kind:'folder'|'backup'|'export')=>{
        const file=resolveFile(entry);
        if(!file||!file.editable||!list.bridged||list.busyOpen||operation.current)return;
        operation.current=true;setLocalBusy(file.key);setFailure('');
        setNotice(uiText(kind==='backup'?'正在备份整个工作区…':kind==='export'?'正在导出工作区 ZIP…':'正在打开工作区文件夹…'));
        try{
            const path=file.backup.workspacePath||'';
            if(kind==='folder'){await backend.openRawWorkspaceFolder(path);setNotice('');}
            else{
                const saved=await (kind==='backup'?backend.backupExistingWorkspace(path):backend.exportExistingWorkspace(path));
                setNotice(saved?`${uiText(kind==='backup'?'工作区备份已保存：':'工作区 ZIP 已导出：')}${saved}`:'');
            }
        }catch(cause){setNotice('');setFailure(cleanError(cause));}
        finally{operation.current=false;setLocalBusy('');}
    };
    const showActions=(file:LibraryFile,anchor:HTMLElement,x?:number,y?:number)=>{
        const rect=anchor.getBoundingClientRect(),disabled=!file.editable||!list.bridged||list.busyOpen||!!localBusy;
        window.dispatchEvent(new CustomEvent('xc:menu',{detail:{x:x??rect.right-190,y:y??rect.bottom+5,anchor,items:[
            {name:uiText('选择此文件'),run:()=>pick(file)},
            {name:uiText('查看备份信息'),run:()=>pick(file,'backup')},
            {name:uiText('打开已有工作区'),disabled,run:()=>pick(file,'file','edit')},
            {name:uiText('打开工作区文件夹'),disabled,run:()=>void runLocal(file,'folder')},
            {name:uiText('备份整个工作区'),disabled,run:()=>void runLocal(file,'backup')},
            {name:uiText('导出工作区 ZIP…'),disabled,run:()=>void runLocal(file,'export')},
            {name:uiText('复制备份信息'),run:()=>void copy(file,true)},
            {name:uiText('复制名称'),run:()=>void copy(file)},
        ]}}));
    };
    const actions=(event:MouseEvent<HTMLButtonElement>,file:LibraryFile)=>showActions(file,event.currentTarget);
    const edit=()=>{
        if(!canEdit||!selected)return;
        setFailure('');setNotice('');setPhase('edit');
    };
    const showAllSources=filters.host==='all'||catalog.sources.length>1;
    const sourceChoices=sources.map(source=>({...source,meta:source.value==='all'?undefined:source.meta}));

    return <div className="library-template" ref={root}>
        <div className="library-template-top">
            <nav className="library-stepper" aria-label={uiText('存档操作流程')}>
                {(['browse','select','edit'] as const).map((step,index)=>{
                    const active=step===phase,complete=index<(['browse','select','edit'] as const).indexOf(phase);
                    return <button type="button" key={step} className={active?'is-current':complete?'is-complete':''}
                        aria-current={active?'step':undefined} disabled={(step==='select'&&!selected)||(step==='edit'&&!canEdit)}
                        onClick={()=>step==='browse'?browse():step==='select'?setPhase('select'):void edit()}>
                        <span>{complete?<Icon name="check" size={15}/>:index+1}</span>{uiText(step==='browse'?'浏览':step==='select'?'选择':'编辑')}
                    </button>;
                })}
            </nav>
            {switcher}
        </div>
        <div className="library-template-title">
            <h1 ref={heading} tabIndex={-1}>{uiText(phase==='browse'?'浏览存档':phase==='select'?'选择文件':'编辑存档')}</h1>
            <p>{uiText(phase==='browse'?'选择主机配置和游戏。':phase==='select'?'核对文件及所属备份，再继续编辑。':'使用已准备好的本地副本选择编辑器。')}</p>
        </div>
        {failure&&<p className="library-flow-error" role="alert">{failure}</p>}
        {notice&&<p className="library-flow-notice" role="status">{notice}</p>}

        <section className="library-browser studio-card" hidden={phase!=='browse'} aria-label={uiText('浏览本地备份')}>
            <div className="library-browser-filters">
                <label className="library-control"><span>{uiText('主机')}</span><Select label={uiText('选择备份主机')} value={filters.host} options={sourceChoices} onChange={host=>{setSelectedKey('');onFilterSource(host);}}/></label>
                <label className="library-control"><span>{uiText('用户')}</span><Select label={uiText('选择备份用户')} value={filters.owner} options={owners} onChange={owner=>{setSelectedKey('');onFiltersChange({owner});}}/></label>
                <div className="library-browser-actions">
                    <button type="button" className="btn" disabled={!list.bridged||list.loading} onClick={list.onRefresh}><Icon name="refresh" size={15} className={list.loading?'is-spinning':undefined}/>{uiText(list.loading?'正在刷新…':'刷新')}</button>
                    {onOpenLocal&&<button type="button" className="btn" disabled={!list.bridged||list.busyOpen} onClick={onOpenLocal}><Icon name="folder-open" size={15}/>{uiText('打开本地文件…')}</button>}
                </div>
            </div>
            <p className="library-browser-scope">{uiText('主机与用户筛选仅用于浏览本机已有备份。')}</p>
            <label className="library-search">
                <span>{uiText('搜索存档')}</span>
                <div><Icon name="search" size={16}/><input aria-label={uiText('搜索存档')} value={query} maxLength={320} onChange={event=>onFiltersChange({query:event.target.value})} placeholder={uiText('游戏名称、游戏 ID、文件名、用户或备份 ID')}/>
                    {!!query&&<button type="button" className="studio-icon-btn" aria-label={uiText('清除搜索')} onClick={()=>onFiltersChange({query:''})}><Icon name="x" size={14}/></button>}
                </div>
            </label>
            <div className="library-browser-tools">
                <span aria-live="polite">{catalog.files.length} {uiText('个条目')}</span>
                <div>
                    <button type="button" className="workflow-text-button" onClick={()=>update({...current,openness:'all',branches:[]})}>{uiText('展开全部分组')}</button>
                    <button type="button" className="workflow-text-button" onClick={()=>update({...current,openness:'none',branches:[]})}>{uiText('收起全部分组')}</button>
                    <button type="button" className="workflow-text-button" onClick={onResetFilters}>{uiText('清除筛选')}</button>
                </div>
            </div>
            {searching&&<p className="library-search-note">{uiText('搜索时的展开调整仅用于当前结果；清空关键词恢复原来的展开状态。')}</p>}
            <div className="library-file-tree" ref={tree} aria-label={uiText('本地文件树')}>
                {list.error?<div className="library-browser-empty" role="alert"><Icon name="alert" size={24}/><strong>{uiText('读取存档备份失败')}</strong><p>{list.error}</p><button className="btn" onClick={list.onRefresh}>{uiText('重新读取')}</button></div>
                :list.loading&&!catalog.files.length?<div className="library-browser-empty" role="status"><Icon name="refresh" size={24}/>{uiText('正在读取存档备份…')}</div>
                :!catalog.files.length?<div className="library-browser-empty"><Icon name="folder" size={26}/><strong>{uiText('没有符合条件的存档')}</strong><p>{uiText('选择其他主机或用户，或清除关键词后重试。')}</p><button className="btn" onClick={onResetFilters}>{uiText('显示全部备份')}</button></div>
                :catalog.sources.map(source=>{
                    const users=source.users.filter(user=>user.games.some(game=>rowLookup.has(game.key)));
                    if(!users.length)return null;
                    return <div className="library-source" data-source={source.filter} data-source-kind={source.kind} key={source.key}>
                        {showAllSources&&<div className="library-source-label"><Icon name={source.kind==='local'?'folder':'console'} size={15}/><strong>{sourceName(source)}</strong><small>{source.kind==='legacy'?uiText('仅记录地址'):source.address}</small></div>}
                        {users.map(user=>{
                            const games=user.games.filter(game=>rowLookup.has(game.key));
                            return <CompactBranch key={user.key} id={prefix+user.key} level="user" expanded={expanded(user.key)} toggle={()=>toggle(user.key)}
                                title={user.name&&user.owner?`${user.name} · ${user.owner}`:user.owner?`${uiText('用户')} ${user.owner}`:uiText('未记录用户')}
                                meta={`${games.length} ${uiText('个游戏')}`}>
                                {games.map(game=>{
                                    const files=rowLookup.get(game.key)||[],size=fileGroupSize(files);
                                    return <CompactBranch key={game.key} id={prefix+game.key} level="game" expanded={expanded(game.key)} toggle={()=>toggle(game.key)}
                                        title={[game.title||uiText('未知游戏'),game.titleId||game.platform.toUpperCase()].filter(Boolean).join(' · ')}
                                        meta={size.known?(size.partial?'≈ ':'')+displayBytes(size.total):uiText('大小未记录')}>
                                        {game.backups.map(backup=>{
                                            const backupKey=libraryBackupKey(game.key,backup.id,backup.downloadDir||backup.workspacePath||''),rows=backupRows.get(backupKey);
                                            if(!rows?.length)return null;
                                            const first=rows.find(file=>file.editable)||rows[0];
                                            return <div className="library-backup-snapshot" data-backup-group-id={backup.id} key={backupKey}>
                                                <CompactBranch id={prefix+backupKey} level="backup" title={backupLabel(backup)} detail={`ID ${backup.id}`} meta={`${rows.length} ${uiText('个条目')}`} expanded={expanded(backupKey)} toggle={()=>toggle(backupKey)}>
                                                    <div className="library-backup-toolbar">
                                                        <span className="library-backup-origin">{backupOrigin(backup)}</span>
                                                        <span>{uiText(first.editable?'已有本地工作区':'仅有备份记录')}</span>
                                                        <button type="button" className="workflow-text-button" onClick={()=>pick(first,'backup')}>{uiText('查看本次备份')}</button>
                                                        <button type="button" className="btn sm" disabled={!first.editable||!list.bridged||list.busyOpen||!!localBusy} onClick={()=>pick(first,'file','edit')}>{uiText('在这里打开工作区')}</button>
                                                    </div>
                                                    {rows.map(file=><div className="library-file-row" data-library-file-menu data-entry-key={file.key} data-backup-id={file.backup.id} data-entry-kind={file.kind} key={file.key}
                                                        onContextMenu={event=>{event.preventDefault();event.stopPropagation();const anchor=event.currentTarget.querySelector<HTMLElement>('.library-file-name')!;showActions(file,anchor,event.clientX||undefined,event.clientY||undefined);}}
                                                        onKeyDown={event=>{if(event.key==='ContextMenu'||event.key==='F10'&&event.shiftKey){event.preventDefault();event.stopPropagation();showActions(file,event.currentTarget.querySelector<HTMLElement>('.library-file-name')!);}}}>
                                                        <button type="button" className="library-file-name" title={uiText('右键或按 Shift+F10 打开文件操作')} onClick={()=>pick(file)}><span>{libraryFileName(file)}</span>{file.label&&<small>{file.label}</small>}</button>
                                                        <span className={'library-file-state'+(file.editable?' is-editable':'')}>{fileKind(file)}</span>
                                                        <span className="library-file-size">{displayBytes(file.size)}</span>
                                                        <button type="button" className="btn library-file-actions" aria-haspopup="menu" aria-label={`${uiText('文件操作')}: ${libraryFileName(file)}`} onClick={event=>actions(event,file)}>{uiText('操作')}<Icon name="chevron-down" size={13}/></button>
                                                    </div>)}
                                                </CompactBranch>
                                            </div>;
                                        })}
                                    </CompactBranch>;
                                })}
                            </CompactBranch>;
                        })}
                    </div>;
                })}
            </div>
            <details className="library-advanced"><summary>{uiText('筛选与排序')}<Icon name="chevron-down" size={14}/></summary><div>
                <Select label={uiText('筛选平台')} options={platforms} value={filters.platform} onChange={platform=>onFiltersChange({platform})}/>
                <Select label={uiText('筛选准备状态')} options={[{value:'all',label:uiText('全部状态')},{value:'editable',label:uiText('可编辑副本')},{value:'unprepared',label:uiText('待准备编辑')},{value:'missing',label:uiText('需要检查文件')}]} value={filters.state} onChange={state=>onFiltersChange({state:state as LibraryFilters['state']})}/>
                <Select label={uiText('备份排序')} options={[{value:'newest',label:uiText('最近备份')},{value:'oldest',label:uiText('最早备份')},{value:'name',label:uiText('按游戏名称')},{value:'largest',label:uiText('按文件大小')}]} value={filters.sort} onChange={sort=>onFiltersChange({sort:sort as LibraryFilters['sort']})}/>
            </div></details>
        </section>

        {selected&&phase==='select'&&<section className="library-selection studio-card" aria-label={uiText('所选文件')}>
            <div className="library-selection-heading"><span><Icon name={selected.kind==='workspace'?'folder':'file'} size={27}/></span><div><h2>{libraryFileName(selected)}</h2><p>{selected.backup.titleName||selected.backup.titleId} · {selected.backup.ownerName||selected.backup.owner||uiText('未记录用户')}</p></div><span className="studio-pill">{fileKind(selected)}</span></div>
            <div className="library-selection-tabs" role="group" aria-label={uiText('查看信息')}>
                <button type="button" aria-pressed={tab==='file'} onClick={()=>setTab('file')}>{uiText('文件信息')}</button>
                <button type="button" aria-pressed={tab==='backup'} onClick={()=>setTab('backup')}>{uiText('备份信息')}</button>
            </div>
            {tab==='file'?<dl className="library-selection-meta">
                <div><dt>{uiText('文件名')}</dt><dd>{libraryFileName(selected)}</dd></div>
                <div><dt>{uiText('文件大小')}</dt><dd>{displayBytes(selected.size)}</dd></div>
                {selected.image&&<div><dt>{uiText('所属镜像')}</dt><dd>{selected.image}</dd></div>}
                <div><dt>Title ID</dt><dd>{selected.backup.titleId||'—'}</dd></div>
                <div><dt>{uiText('状态')}</dt><dd>{selected.editable?uiText('已有可编辑的本地副本。'):uiText('当前条目没有可用的本地编辑副本。')}</dd></div>
            </dl>:<dl className="library-selection-meta">
                <div><dt>{uiText('备份来源')}</dt><dd>{backupOrigin(selected.backup)}</dd></div>
                <div><dt>{uiText('主机')}</dt><dd>{selected.backup.localOnly?uiText('本地导入'):selected.backup.hostName||selected.backup.host||uiText('未记录主机')}</dd></div>
                <div><dt>{uiText('用户')}</dt><dd>{selected.backup.ownerName||selected.backup.owner||uiText('未记录用户')}{selected.backup.ownerName&&selected.backup.owner?' · '+selected.backup.owner:''}</dd></div>
                <div><dt>{uiText('备份 ID')}</dt><dd>{selected.backup.id}</dd></div>
                <div><dt>{uiText('备份时间')}</dt><dd>{formatDateTime(selected.backup.createdAt)}</dd></div>
                <div><dt>{uiText('备份位置')}</dt><dd>{selected.backup.downloadDir||'—'}</dd></div>
            </dl>}
            <p className="library-selection-hint">{uiText(selected.editable?'下一步打开所属备份的编辑器，进入后选择同名文件。':'可以查看和复制记录信息；只有现有可编辑副本才能进入编辑。')}</p>
            <div className="library-selection-actions"><button type="button" className="btn" onClick={browse}>{uiText('返回浏览')}</button><button type="button" className="btn" onClick={()=>void copy(selected)}>{uiText('复制名称')}</button><button type="button" className="btn primary" disabled={!canEdit} onClick={()=>void edit()}>{uiText('下一步：编辑')}<Icon name="chevron-right" size={15}/></button></div>
        </section>}
        {selected&&phase==='edit'&&<section className="library-edit-stage">
            <div className="library-editor-context studio-card"><div><small>{uiText('所选文件')}</small><strong>{libraryFileName(selected)}</strong><span>{selected.backup.titleName||selected.backup.titleId} · {selected.backup.ownerName||selected.backup.owner||uiText('未记录用户')}</span></div><button type="button" className="btn" onClick={()=>setPhase('select')}>{uiText('返回选择')}</button></div>
            {selected.editable&&<RawWorkspaceDialog inline editorOnly open workspacePath={selected.backup.workspacePath||''}
                expectedTitleId={selected.backup.titleId} expectedOwner={selected.backup.owner} expectedHostId={selected.backup.localOnly?undefined:selected.backup.hostId}
                modules={editors} onRefreshModules={onRefreshEditors} onLaunched={onEditorLaunched} onReplace={()=>{}} onClose={()=>setPhase('select')}
                onNotice={(kind,text)=>kind==='error'?setFailure(text):setNotice(text)}/>}
        </section>}
    </div>;
}
function CompactBranch({id,level,title,detail,meta,expanded,toggle,children}:{id:string;level:'user'|'game'|'backup';title:string;detail?:string;meta:string;expanded:boolean;toggle:()=>void;children:ReactNode}){
    const panel='library-branch-'+encodeURIComponent(id);
    const Heading=level==='user'?'h2':level==='game'?'h3':'h4';
    return <div className={'library-compact-branch is-'+level} data-level={level}>
        <Heading><button type="button" aria-expanded={expanded} aria-controls={panel} onClick={toggle} aria-label={`${expanded?uiText('收起'):uiText('展开')} ${title}${detail?' · '+detail:''}`}><Icon name={expanded?'chevron-down':'chevron-right'} size={13}/><span className="library-branch-copy"><strong>{title}</strong>{detail&&<small>{detail}</small>}</span><small>{meta}</small></button></Heading>
        <div id={panel} hidden={!expanded}>{expanded?children:null}</div>
    </div>;
}

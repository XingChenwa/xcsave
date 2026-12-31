import {language, uiText} from '../i18n';
import {useEffect, useMemo, useState} from 'react';
import {LibraryDialog} from '../components/LibraryDialog';
import type {RecentSave} from '../hooks/useRecentSaves';
import {usePS5Backups} from '../hooks/usePS5Backups';
import {EMPTY_MODULE, moduleById, moduleShortName} from '../game-modules';
import {ContentArtwork} from '../components/ContentArtwork';
import {prettySize, relativeTime} from '../lib/format';
import {Icon} from '../components/Icon';
import {PageHeader} from '../components/PageHeader';
import {PS5BackupList} from '../components/PS5BackupList';
import {Select, type SelectItem} from '../components/Select';
import {backupHost, backupState, cleanFilters, DEFAULT_FILTERS, filterBackups, hasLibraryFilters, matchesBackupHost, readLibraryFilters, saveLibraryFilters, type LibraryFilters} from '../features/ps5-workflow/model';
import type {PS5Backup,ExternalModuleInfo,RawWorkspaceManifest} from '../types';
import '../features/ps5-workflow/workflow.css';
import {BackupTree} from '../features/ps5-workflow/BackupTree';
import {readLibraryView,saveLibraryView} from '../features/ps5-workflow/library-tree';

export function SavesPage({
    canEditLocal, onOpenDevices, recent, bridged, busyOpen, onOpen, onOpenRecent,
    onReplace, onImportPS5, onOpenBackup, onRemoveRecent, initialHost, initialLegacyHost, onScopeChange,
    editors,onRefreshEditors,onEditorLaunched,
}: {
    canEditLocal: boolean; onOpenDevices: () => void; recent: RecentSave[]; bridged: boolean; busyOpen: boolean;
    onOpen: () => void; onOpenRecent: (entry: RecentSave) => void;
    onReplace?: (backup: PS5Backup) => void; onImportPS5?: (backup: PS5Backup) => void;
    onOpenBackup: (backup: PS5Backup) => void; onRemoveRecent: (path: string) => void;
    initialHost?: string; initialLegacyHost?: string; onScopeChange?: (host?: string) => void;
    editors:ExternalModuleInfo[];onRefreshEditors:()=>Promise<void>;onEditorLaunched:(workspace:RawWorkspaceManifest,module:ExternalModuleInfo)=>void;
}) {
    const [library, setLibrary] = useState<{backup?: PS5Backup}>();
    const [view,setView]=useState(readLibraryView);
    useEffect(()=>{saveLibraryView(view);},[view]);
    const [filters, setFilters] = useState<LibraryFilters>(() => {
        const saved=readLibraryFilters();
        return initialHost ? cleanFilters({...saved,...(saved.host!==initialHost?DEFAULT_FILTERS:{}),host:initialHost,legacyHost:initialLegacyHost,sort:saved.sort}) : saved;
    });
    const canOpen=bridged&&!busyOpen;
    const {backups,settings,loading,error,refresh}=usePS5Backups();
    useEffect(()=>{saveLibraryFilters(filters);},[filters]);
    useEffect(()=>{
        if(initialHost)setFilters(previous=>previous.host===initialHost&&previous.legacyHost===initialLegacyHost?previous:cleanFilters({...previous,...(previous.host!==initialHost?DEFAULT_FILTERS:{}),host:initialHost,legacyHost:initialLegacyHost,sort:previous.sort}));
    },[initialHost,initialLegacyHost]);
    const visible=useMemo(()=>filterBackups(backups,filters,language),[backups,filters,language]);
    const narrowed=hasLibraryFilters(filters);
    const games=new Set(backups.map(b=>`${b.platform||'ps5'}:${b.titleId&&b.titleId!=='UNKNOWN'?b.titleId:b.gameId||b.titleName||b.id}`)).size;
    const editable=backups.filter(b=>backupState(b)==='editable').length;
    const totalSize=backups.reduce((sum,b)=>sum+(b.size||0),0);
    const hosts=useMemo(()=>{
        const options=new Map<string,SelectItem>();
        for(const backup of backups){
            const id=backupHost(backup);
            if(!options.has(id))options.set(id,{value:id,label:id==='local'?uiText('本地导入'):id==='unknown'?uiText('未记录主机'):backup.hostName||backup.host||'PS5',detail:backup.host||undefined,icon:id==='local'?'folder':'console'});
        }
        if(filters.host!=='all'&&!options.has(filters.host))options.set(filters.host,{value:filters.host,label:uiText('指定主机'),detail:filters.host});
        return [{value:'all',label:uiText('全部主机')},...options.values()];
    },[backups,filters.host,language]);
    const owners=useMemo(()=>{
        const options=new Map<string,SelectItem>();
        for(const b of backups){
            if(!matchesBackupHost(b,filters))continue;
            if(b.owner&&!options.has(b.owner.toLowerCase()))options.set(b.owner.toLowerCase(),{value:b.owner.toLowerCase(),label:b.ownerName||b.owner,detail:b.ownerName?b.owner:undefined,icon:'user'});
        }
        if(filters.owner!=='all'&&!options.has(filters.owner))options.set(filters.owner,{value:filters.owner,label:uiText('上次选择的用户'),detail:filters.owner});
        return [{value:'all',label:uiText('全部用户')},...options.values()];
    },[backups,filters.host,filters.legacyHost,filters.owner,language]);
    const platforms=[...new Set(['ps5','ps4',...backups.map(b=>(b.platform||'ps5').toLowerCase()),filters.platform])].filter(p=>p!=='all');
    const change=(patch:Partial<LibraryFilters>)=>setFilters(previous=>cleanFilters({...previous,...patch}));
    const reset=()=>{setFilters({...DEFAULT_FILTERS});onScopeChange?.();};
    const filterSource=(host:string)=>{change({host,owner:'all',legacyHost:undefined});onScopeChange?.(host==='all'?undefined:host);};
    const backupList={backups:visible,loading,error,bridged,busyOpen,emptyRoot:settings?.backupRoot,
        onDecrypt:(backup:PS5Backup)=>setLibrary({backup}),onOpenBackup,onReplace,onImportPS5,onRefresh:()=>void refresh()};
    const switcher=<div className="workflow-view-switch" role="group" aria-label={uiText('存档浏览方式')}>
        <button type="button" aria-pressed={view.mode==='list'} onClick={()=>setView(previous=>({...previous,mode:'list'}))}>{uiText('列表视图')}</button>
        <button type="button" aria-pressed={view.mode==='grouped'} onClick={()=>setView(previous=>({...previous,mode:'grouped'}))}>{uiText('分组浏览')}</button>
    </div>;
    const templateSources=hosts.map(source=>{
        if(source.value==='all')return source;
        const count=backups.filter(backup=>matchesBackupHost(backup,{host:source.value,legacyHost:source.value===filters.host?filters.legacyHost:undefined})).length;
        return {...source,label:`${source.label}${/^[a-f0-9]{12}$/i.test(source.value)?' — '+source.value.toUpperCase():''}`,meta:`${count} ${uiText('个备份')}`};
    });

    if(view.mode==='grouped')return <div className="studio-page saves-page workflow-library is-template">
        <BackupTree {...backupList} view={view} onViewChange={setView} query={filters.query} filters={filters} sources={templateSources} owners={owners}
            platforms={[{value:'all',label:uiText('全部平台')},...platforms.map(platform=>({value:platform,label:platform.toUpperCase()}))]}
            onFiltersChange={change} onFilterSource={filterSource} onResetFilters={reset} onOpenLocal={canEditLocal?onOpen:undefined} switcher={switcher}
            editors={editors} onRefreshEditors={onRefreshEditors} onEditorLaunched={onEditorLaunched}/>
    </div>;

    return <div className="studio-page saves-page workflow-library">
        <PageHeader title={uiText('存档库')} description={uiText('找到备份，继续编辑，再按需要传回主机。')}
            actions={<>
                <button type="button" className="btn" disabled={!canOpen} onClick={()=>setLibrary({})}><Icon name="upload" size={15}/>{uiText('导入存档')}</button>
                {canEditLocal&&<button type="button" className="btn" disabled={!canOpen} onClick={onOpen}><Icon name="folder-open" size={15}/>{busyOpen?uiText('正在读取…'):uiText('打开文件')}</button>}
                <button type="button" className="btn primary" onClick={onOpenDevices}><Icon name="download" size={15}/>{uiText('从 PS5 备份')}</button>
            </>}/>
        {library&&<LibraryDialog initial={library.backup} refresh={refresh} open={onOpenBackup} close={()=>setLibrary(undefined)}/>}
        <section className="workflow-library-summary" aria-label={uiText('存档概况')}>
            <div><strong>{backups.length}</strong><span>{uiText('个备份')}</span></div>
            <div><strong>{games}</strong><span>{uiText('个游戏')}</span></div>
            <div><strong>{editable}</strong><span>{uiText('可继续编辑')}</span></div>
            <div><strong>{prettySize(totalSize)}</strong><span>{uiText('备份总大小')}</span></div>
        </section>
        <section className="studio-card saves-list-card saves-backups-card workflow-backup-library">
            <div className="studio-section-head">
                <div><h2>{uiText('本机存档备份')}</h2><p className="workflow-subtitle">{uiText('原始备份与可编辑副本分开保存。')}</p></div>
                <button type="button" className="btn sm" disabled={!bridged||loading} onClick={()=>void refresh()}><Icon name="refresh" size={14} className={loading?'is-spinning':undefined}/>{loading?uiText('正在刷新…'):uiText('刷新备份')}</button>
            </div>
            <div className="workflow-library-toolbar">
                <label className="workflow-library-search"><Icon name="search" size={17}/>
                    <input aria-label={uiText('搜索存档')} placeholder={uiText('搜索游戏、Title ID、用户或主机')} value={filters.query} maxLength={320} onChange={e=>change({query:e.target.value})}/>
                    {filters.query&&<button type="button" className="studio-icon-btn" aria-label={uiText('清除搜索')} onClick={()=>change({query:''})}><Icon name="x" size={14}/></button>}
                </label>
                <Select label={uiText('备份排序')} options={[{value:'newest',label:uiText('最近备份')},{value:'oldest',label:uiText('最早备份')},{value:'name',label:uiText('按游戏名称')},{value:'largest',label:uiText('按文件大小')}]} value={filters.sort} onChange={sort=>change({sort:sort as LibraryFilters['sort']})}/>
            </div>
            <div className="workflow-library-filters">
                <Select label={uiText('筛选主机')} options={hosts} value={filters.host} onChange={host=>{change({host,owner:'all',legacyHost:undefined});onScopeChange?.(host==='all'?undefined:host);}}/>
                <Select label={uiText('筛选用户')} options={owners} value={filters.owner} onChange={owner=>change({owner})}/>
                <Select label={uiText('筛选平台')} options={[{value:'all',label:uiText('全部平台')},...platforms.map(p=>({value:p,label:p.toUpperCase()}))]} value={filters.platform} onChange={platform=>change({platform})}/>
                <Select label={uiText('筛选准备状态')} options={[{value:'all',label:uiText('全部状态')},{value:'editable',label:uiText('可编辑副本')},{value:'unprepared',label:uiText('待准备编辑')},{value:'missing',label:uiText('需要检查文件')}]} value={filters.state} onChange={state=>change({state:state as LibraryFilters['state']})}/>
            </div>
            <div className="workflow-library-resultline">
                <span aria-live="polite">{uiText('显示')} {visible.length} / {backups.length} {uiText('个备份')}</span>
                <div className="workflow-result-actions">
                    {narrowed&&<button type="button" onClick={reset}>{uiText('清除筛选')}</button>}
                    {switcher}
                </div>
            </div>
            {!loading&&!error&&backups.length>0&&visible.length===0?<div className="backup-empty workflow-filter-empty">
                <Icon name="search" size={25}/><strong>{uiText('没有符合条件的存档')}</strong><p>{uiText('试试其他关键词，或清除主机、用户和状态筛选。')}</p>
                <button type="button" className="btn" onClick={reset}>{uiText('显示全部备份')}</button>
            </div>:<PS5BackupList {...backupList}/>}
            {!loading&&!error&&backups.length===0&&<div className="workflow-empty-actions">
                <button type="button" className="btn primary" onClick={onOpenDevices}>{uiText('连接 PS5 并备份')}</button>
                <button type="button" className="btn" disabled={!canOpen} onClick={()=>setLibrary({})}>{uiText('导入本机存档')}</button>
            </div>}
            <details className="workflow-library-help">
                <summary><Icon name="info" size={14}/>{uiText('保存位置与使用说明')}<Icon name="chevron-down" size={14}/></summary>
                <div>
                    {settings&&<p className="saves-backup-root"><span>{uiText('存档目录：')}<code>{settings.backupRoot}</code></span></p>}
                    <p><strong>{uiText('先解密，再打开。')}</strong>{uiText('下载或导入后，先准备可编辑副本，再选择编辑器。已有副本可以继续编辑；原始备份单独保留。')}</p>
                    <p>{uiText('套用其他存档或改区时使用“导入使用”；写回主机使用“传回 PS5”，随后确认目标主机和用户。')}</p>
                </div>
            </details>
        </section>
        {recent.length>0&&<details className="studio-card workflow-recent">
            <summary><span><Icon name="folder-open" size={17}/>{uiText('最近打开')}<small>{recent.length}</small></span><Icon name="chevron-down" size={16}/></summary>
            <div className="saves-list">{recent.map(entry=>{
                const gameModule=moduleById(entry.gameId)||EMPTY_MODULE;
                return <div className="saves-row" key={entry.path}>
                    <button type="button" className="saves-row-main" disabled={!canOpen} title={entry.path} onClick={()=>onOpenRecent(entry)}>
                        <ContentArtwork src={gameModule.cover} moduleId={entry.gameId} title={entry.primaryLabel}/>
                        <span><strong>{entry.primaryLabel||entry.name}</strong><small>{[entry.editorName||moduleShortName(entry.gameId),relativeTime(entry.openedAt)].join(' · ')}</small><em>{entry.name}</em></span>
                        <span className="saves-row-action">{uiText('打开')}<Icon name="chevron-right" size={15}/></span>
                    </button>
                    <button type="button" className="studio-icon-btn saves-remove" aria-label={`${uiText('从最近列表移除 ')}${entry.name}`} title={uiText('从最近列表移除')} onClick={()=>onRemoveRecent(entry.path)}><Icon name="x" size={15}/></button>
                </div>;
            })}</div>
            <p className="saves-footnote"><Icon name="info" size={14}/>{uiText('文件缺失时打开会提示错误，不会修改或删除原始存档。')}</p>
        </details>}
    </div>;
}

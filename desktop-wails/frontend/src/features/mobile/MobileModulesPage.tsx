import {useCallback, useEffect, useRef, useState} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../../api';
import {DesktopDialogHost} from '../../components/DesktopDialogHost';
import {Icon} from '../../components/Icon';
import {backupsForModule, matchesTitle, workspaceMode} from '../../game-modules/workspaces';
import type {usePS5Backups} from '../../hooks/usePS5Backups';
import {cleanError, formatDateTime} from '../../lib/format';
import type {ExternalModuleInfo, PS5Backup} from '../../types';
import {ModuleUIHost} from '../module-ui/ModuleUIHost';
import type {ModuleUIPresentation} from '../module-ui/types';
import {moduleSessionKey, useModuleUI} from '../module-ui/useModuleUI';
import {MobileSheet} from './MobileAuthDialog';
import './mobile-modules.css';

const playable = (m: {platforms: string[]}) => m.platforms.some(p => p === 'ps4' || p === 'ps5');

export function MobileModulesPage({bridge, active, backups, titleId, onClearTitle, onOpen, onDevices}: {
    bridge: boolean; active: boolean; backups: ReturnType<typeof usePS5Backups>;
    titleId: string; onClearTitle: () => void; onOpen: () => void; onDevices: () => void;
}) {
    const [catalog, setCatalog] = useState<ExternalModuleInfo[]>([]);
    const [query, setQuery] = useState('');
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState('');
    const [selected, setSelected] = useState<ExternalModuleInfo>();
    const [detail, setDetail] = useState<string>();
    const [current, setCurrent] = useState<ModuleUIPresentation>();
    const mounted = useRef(true);
    const pending = useRef(false);
    const catalogRequest = useRef<Promise<void> | null>(null);
    const openSession = useCallback((item: ModuleUIPresentation) => {setCurrent(item); onOpen();}, [onOpen]);
    const ui = useModuleUI(bridge, openSession);
    const isCurrent = Boolean(active && current && ui.sessions.some(s => moduleSessionKey(s) === moduleSessionKey(current)));
    const refresh = useCallback(async () => {
        if (!bridge) return;
        if (catalogRequest.current) return catalogRequest.current;
        setLoading(true);
        const request = (async () => {
            try {
                const entries = await backend.moduleCatalog();
                if (mounted.current) {setCatalog(entries.filter(playable)); setError('');}
            } catch (e) {if (mounted.current) setError(cleanError(e));}
            finally {if (mounted.current) setLoading(false);}
        })();
        catalogRequest.current = request;
        try {await request;} finally {if (catalogRequest.current === request) catalogRequest.current = null;}
    }, [bridge]);
    useEffect(() => {mounted.current = true; return () => {mounted.current = false;};}, []);
    useEffect(() => {if (active) void refresh();}, [active, refresh]);
    useEffect(() => {
        if (!bridge) return;
        const stopOpen = Events.On('module-ui:open', () => void refresh());
        const stopClosed = Events.On('module-ui:closed', () => void refresh());
        return () => {stopOpen(); stopClosed();};
    }, [bridge, refresh]);

    async function act(id: string, action: () => Promise<void>) {
        if (pending.current) return;
        pending.current = true; setBusy(id); setError('');
        try {await action();} catch (e) {setError(cleanError(e));}
        finally {pending.current = false; if (mounted.current) setBusy('');}
    }
    async function launch(module: ExternalModuleInfo, backup?: PS5Backup) {
        let workspace = '';
        if (backup) {
            const manifest = await backend.ps5RawWorkspace(backup.workspacePath || backup.downloadDir);
            if (!manifest.id || !manifest.titles.some(t => matchesTitle(module, t.titleId) && t.titleId.toUpperCase() === backup.titleId.toUpperCase())) throw Error('所选存档与模块不匹配，请刷新后重选。');
            workspace = manifest.id;
        }
        const info = await backend.launchExternalModule(module.id, workspace);
        if (info.error) throw Error(info.error);
        setSelected(undefined);
        // The native ready event carries the session and opens it in useModuleUI.
        // Directory and session scans must not hold the launch action open.
        void refresh();
    }
    const shown = catalog.filter(item => (!titleId || item.titleIds?.some(t => t.toUpperCase() === titleId.toUpperCase())) &&
        `${item.name} ${item.description} ${item.titleIds?.join(' ') || ''}`.toLowerCase().includes(query.trim().toLowerCase()));
    const picked = selected ? backupsForModule(selected, backups.backups, titleId || undefined) : [];
    const detailItem = catalog.find(item => item.id === detail);
    return <>
        <div className="m-modules" hidden={!active || Boolean(isCurrent)}>
            <div className="m-module-note"><Icon name="shield" size={22}/><p>原生模块已随应用内置。<span>本地直接打开；模块更新随应用版本提供。</span></p></div>
            <label className="m-search"><Icon name="search" size={19}/><input aria-label="搜索游戏模块" placeholder="搜索游戏名称或 Title ID" value={query} onChange={e => setQuery(e.target.value)}/></label>
            {titleId && <button className="m-module-title-filter" onClick={onClearTitle}>{titleId} · 查看全部游戏<Icon name="x" size={16}/></button>}
            <div className="m-filter-row"><span className="m-small">已内置</span><button className="m-icon-button" aria-label="刷新模块" disabled={loading || !bridge} onClick={() => void refresh()}><Icon name="refresh" size={20}/></button></div>
            {ui.sessions.length > 0 && <section className="m-module-sessions" aria-label="正在编辑">{ui.sessions.map(s => <button key={moduleSessionKey(s)} onClick={() => openSession(s)}><Icon name="sliders" size={19}/><span>继续编辑 · {s.name}</span><Icon name="chevron-right" size={17}/></button>)}</section>}
            {error && <p className="m-error" role="alert">{error}</p>}
            <p className="m-small">{shown.length} 个游戏模块 · 修改仅写入你选择的工作副本</p>
            {loading && !catalog.length && <p role="status">正在读取模块…</p>}
            <div className="m-module-list">{shown.map(item => {
                const {id} = item;
                const installed = item;
                const problem = item.error;
                const opening = item.status === 'starting';
                return <article className="m-module-card" key={id}>
                    <button className="m-module-card-heading" onClick={() => setDetail(id)}><span className="m-file-icon"><Icon name={installed?.ui === 'web' ? 'code' : 'sliders'} size={24}/></span><span><strong>{item.name}</strong><small>{item.platforms.join(' / ').toUpperCase()} · v{item.version}</small></span><Icon name="info" size={18}/></button>
                    <p>{item.description || '选择匹配的存档副本，查看并编辑游戏进度。'}</p>
                    {problem && <p className="m-error" role="alert">{problem}</p>}
                    <div className="m-module-card-actions"><small>{installed.running ? '正在运行' : '随应用内置'}</small>
                        {installed && <button className="m-primary" disabled={!bridge || Boolean(busy) || !installed.compatible || opening} onClick={() => {
                            if (installed.running) {void act(id, () => launch(installed)); return;}
                            if (workspaceMode(installed) !== 'none') {setError(''); setSelected(installed); void backups.refresh();}
                            else setSelected(installed);
                        }}>{busy === id || opening ? '正在打开…' : installed.running ? '继续编辑' : '选择存档'}</button>}

                        {installed?.running && <button className="m-secondary" disabled={Boolean(busy)} onClick={() => void act(id, async () => {if (await backend.stopExternalModule(id)) {setCurrent(undefined); await refresh();}})}>停止</button>}
                    </div>
                </article>;
            })}</div>
            {!loading && !shown.length && <p className="m-muted">{query || titleId ? '没有匹配的游戏模块，请清空筛选后重试。' : '暂无可用模块，请刷新目录。'}</p>}
        </div>
        <div className="m-module-editor" hidden={!isCurrent}>
            <ModuleUIHost sessions={ui.sessions} route={isCurrent && current?.mode === 'editor' ? {name:'module-editor',moduleId:current.id,sessionId:current.sessionId} : {name:'workbench'}} loading={ui.loading} loadError={ui.error} onChanged={async () => {ui.refresh(); await refresh();}} onBack={() => setCurrent(undefined)} browserSession={isCurrent && current && current.mode !== 'editor' ? moduleSessionKey(current) : ''} onBrowserClose={() => setCurrent(undefined)}/>
        </div>
        {selected && <MobileSheet title="选择要编辑的存档" busy={Boolean(busy)} onClose={() => {setSelected(undefined); setError('');}}>
            <h3>{selected.name}</h3><p className="m-small">模块仅能访问你选择的工作副本和自己的设置。首次打开会保留原始备份，请确认后继续。</p>
            {selected.permissions?.length ? <details className="m-module-permissions"><summary>查看模块说明的访问用途</summary><ul>{selected.permissions.map(p => <li key={p}>{p}</li>)}</ul></details> : null}
            {error && <p role="alert" className="m-error">{error}</p>}
            <button className="m-secondary" disabled={Boolean(busy)} onClick={() => void act(selected.id, async () => {const imported = await backend.importMobilePS5Document(); if (imported) await backups.refresh();})}><Icon name="plus" size={18}/>从文件导入主机备份</button>
            {picked.map(backup => <button className="m-module-backup" disabled={Boolean(busy)} key={backup.id} onClick={() => void act(selected.id, () => launch(selected, backup))}><Icon name="console" size={22}/><span><strong>{backup.titleName || backup.titleId}</strong><small>{backup.titleId} · {formatDateTime(backup.createdAt)}</small></span><Icon name="chevron-right" size={18}/></button>)}
            {!picked.length && workspaceMode(selected) !== 'none' && <><p className="m-muted">{backups.loading ? '正在读取备份…' : `没有匹配的可编辑存档。支持 ${selected.titleIds?.join('、') || 'PlayStation 存档'}。请先在设备页准备存档副本。`}</p><button className="m-primary" onClick={() => {setSelected(undefined); onDevices();}}>前往设备页</button></>}
            {workspaceMode(selected) !== 'required' && <button className="m-primary" disabled={Boolean(busy)} onClick={() => void act(selected.id, () => launch(selected))}>确认并打开模块</button>}
            {backups.error && <p className="m-error" role="alert">{backups.error}</p>}
        </MobileSheet>}
        {detailItem && <MobileSheet title="模块详情" onClose={() => setDetail(undefined)}><h3>{detailItem.name}</h3><p className="m-muted">{detailItem.description}</p><p className="m-small">作者：{detailItem.authors?.map(a => a.name).join('、') || '未提供'}<br/>支持：{detailItem.titleIds?.join('、') || detailItem.platforms.join(' / ')}</p>{detailItem.permissions?.map(p => <p className="m-small" key={p}>{p}</p>)}<p className="m-small">此模块已编译进应用，更新随应用版本提供。</p></MobileSheet>}
        <DesktopDialogHost/>
    </>;
}

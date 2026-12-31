import {uiText} from '../../i18n';
import {ProfileBadges} from '../../components/ProfileBadges';
import {useCallback, useEffect, useState} from 'react';
import {capabilityNames} from '../game-library/games';
import {backend} from '../../api';
import type {StoreModule,ModuleCommunity} from '../../types';
import type {LibraryPlatformFilter} from '../../game-modules';
import {cleanError, prettySize} from '../../lib/format';
import {ContentArtwork} from '../../components/ContentArtwork';
import {ModuleAuthors} from '../../components/ModuleAuthors';
import {Icon} from '../../components/Icon';
import {useModuleTransfer} from './ModuleTransferProvider';
import {ModuleCommunityDialog,ModuleRatingLabel,PublisherAvatar} from './ModuleCommunity';
import './module-store.css';
import StoreDownloadRoute from '../../components/StoreDownloadRoute.vue';
import {VueView} from '../../lib/vueView';

export function ModuleStorePanel({
    bridged,
    platform,
    titleId,
    moduleId,
    clearModule,
}: {
    bridged: boolean;
    platform: LibraryPlatformFilter;
    titleId?: string;
    moduleId?: string;
    clearModule?: () => void;
}) {
    const [target, setTarget] = useState(titleId);
    useEffect(() => setTarget(titleId), [titleId]);
    const [query, setQuery] = useState('');
    const [url, setURL] = useState('');
    const [configured, setConfigured] = useState(false);
    const [modules, setModules] = useState<StoreModule[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [details,setDetails] = useState<{id:string;tab:'overview'|'reviews'|'author'}>();
    const communityChanged = useCallback((id:string,data:ModuleCommunity)=>{
        setModules(rows=>rows.map(row=>({...row,...(row.id===id?{rating:data.rating}:{}),
            ...(data.publisher&&row.publisher?.id===data.publisher.id?{publisher:data.publisher}:{})})));
    },[]);
    const transfer = useModuleTransfer();
    const load = useCallback(async () => {
        if (!bridged) return;
        setLoading(true);
        setError('');
        try {
            const settings = await backend.moduleStoreSettings();
            setURL(settings.url);
            setConfigured(settings.configured);
            setModules(settings.configured ? await backend.availableModules() : []);
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            setLoading(false);
        }
    }, [bridged]);
    useEffect(() => {
        void load();
    }, [load]);
    useEffect(() => {
        if (transfer.status?.kind === 'module' && transfer.status.state === 'complete') void load();
    }, [transfer.status?.id, transfer.status?.state, load]);
    const install = async (item: StoreModule) => {
        setError('');
        try {
            await transfer.install(item.id, item.release.version);
        } catch (cause) {
            setError(cleanError(cause));
        }
    };
    const scoped = modules.filter(
        (item) =>
            (!moduleId || item.id === moduleId) &&
            (platform === 'all' || item.platforms.includes(platform) || (platform === 'pc' && item.pcEditorTitle)) &&
            (!target ||
                (item.pcEditorTitle && /^(GTA6|GTAVI)$/i.test(target)) ||
                item.titleIds?.some((id) => id.toUpperCase() === target.toUpperCase()) ||
                (!item.titleIds?.length &&
                    (item.workspaceMode === 'optional' || item.workspaceMode === 'required'))),
    );
    const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const visible = scoped.filter((item) => {
        if (!words.length) return true;
        const text = [item.name, item.id, item.pcEditorTitle && 'GTA6 GTA VI ASAV PC', item.description, item.category, item.publisher?.name,
            ...(item.authors ?? []).map((author) => author.name), ...(item.titleIds ?? [])]
            .filter(Boolean).join(' ').toLowerCase();
        return words.every((word) => text.includes(word));
    });
    return (
        <section className="module-store-panel">
            {moduleId && <div className="store-link-notice" role="status"><Icon name="download" size={19}/><div><strong>{uiText("官网选中的模块")}</strong><p>{modules.find(item=>item.id===moduleId)?.name || moduleId} {uiText("· 请在下方确认下载并安装。")}</p></div><button type="button" className="btn soft sm" onClick={clearModule}>{uiText("查看全部模块")}</button></div>}
            {details&&modules.find(item=>item.id===details.id)&&<ModuleCommunityDialog key={details.id}
                item={modules.find(item=>item.id===details.id)!} bridged={bridged} initialTab={details.tab}
                close={()=>setDetails(undefined)} onChange={communityChanged}/>}
            <header className="store-head">
                <div className="store-head-copy">
                    <h2>{uiText("发现编辑器")}</h2>
                    <p>{uiText("先看说明和评价，再安装。下载需要登录 xcsave，安装后在模块管理里启动、停用或锁定版本。")}</p>
                </div>
                <div className="store-tools">
                    <label className="store-search">
                        <Icon name="search" size={15}/>
                        <input
                            type="search"
                            value={query}
                            placeholder={uiText("搜索名称、作者或游戏 ID")}
                            aria-label={uiText("搜索模块")}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                    </label>
                    <button
                        type="button"
                        className="btn sm store-refresh"
                        disabled={!bridged || loading || !configured}
                        onClick={() => void load()}
                    >
                        <Icon name="refresh" size={14} />
                        {loading ? uiText("正在刷新") : uiText("刷新")}
                    </button>
                </div>
            </header>
            {(target || scoped.length > 0) && (
                <div className="store-filters">
                    <span>{words.length ? `${uiText("找到 ")}${visible.length}${uiText(" 个")}` : `${uiText("共 ")}${scoped.length}${uiText(" 个编辑器")}`}</span>
                    {target && (
                        <button type="button" className="store-chip" onClick={() => setTarget('')}>
                            {target} <Icon name="x" size={12} />
                        </button>
                    )}
                    {words.length > 0 && (
                        <button type="button" className="store-chip" onClick={() => setQuery('')}>
                            {uiText("清除搜索")}<Icon name="x" size={12} />
                        </button>
                    )}
                </div>
            )}
            {error && (
                <p className="module-store-error" role="alert">
                    {error}
                </p>
            )}
            {transfer.status?.kind === 'module' && transfer.status.state !== 'idle' && (
                <div className="studio-card module-download-status" role="status">
                    <strong>{transfer.status.message}</strong>
                    {transfer.busy && (
                        <>
                            <progress
                                max={transfer.status.bytesTotal || 1}
                                value={transfer.status.bytesDone}
                            />
                            <span>
                                {prettySize(transfer.status.bytesDone)} /{' '}
                                {prettySize(transfer.status.bytesTotal)}
                            </span>
                            <button className="btn sm" type="button" onClick={() => void transfer.cancel()}>
                                {uiText("取消")}</button>
                        </>
                    )}
                    {transfer.status.error && <p className="module-store-error">{transfer.status.error}</p>}
                </div>
            )}
            {!loading && visible.length === 0 && (
                <div className="studio-card module-store-empty">
                    <Icon name={words.length ? 'search' : 'box'} size={30} />
                    <h3>{words.length && scoped.length ? uiText("没有匹配的编辑器") : moduleId && configured ? uiText("这个模块暂时不可下载") : configured ? uiText("还没有上架的对应模块") : uiText("连接模块中心")}</h3>
                    <p>
                        {words.length && scoped.length
                            ? uiText("换一个名称、作者或游戏 ID 试试。")
                            : configured
                              ? moduleId ? uiText("模块可能已下架，或尚未提供适合当前系统的版本。可以刷新重试，或查看全部模块。") : uiText("管理员上架通过审核的安装包后，会出现在这里。")
                              : uiText("请在桌面端连接 xcsave 服务。")}
                    </p>
                </div>
            )}
            {bridged && <VueView component={StoreDownloadRoute} value={{disabled:transfer.busy || transfer.starting}}/>}
            <div className="store-grid">
                {visible.map((item) => {
                    const installed = Boolean(item.installedVersion);
                    const update = installed && Boolean(item.updateAvailable);
                    return (
                    <article className={'studio-card store-module-card' + (item.featured ? ' is-featured' : '')} key={item.id}>
                        <button type="button" className="store-card-media" aria-label={uiText("查看 ") + item.name + uiText(" 的详情")}
                            onClick={()=>setDetails({id:item.id,tab:'overview'})}>
                            <ContentArtwork className="store-module-cover" src={item.coverUrl} kind="editor" />
                            <span className="store-card-version">v{item.release.version}</span>
                            {installed && (
                                <span className={'store-card-state' + (update ? ' is-update' : '')}>
                                    <Icon name={update ? 'download' : 'check'} size={12}/>
                                    {update ? uiText("可更新") : uiText("已安装")}
                                </span>
                            )}
                        </button>
                        <div className="store-card-body">
                            <div className="store-card-title">
                                <h3>{item.name}</h3>
                                {item.featured ? <span className="store-flag is-featured">{uiText("推荐")}</span> : null}
                                {item.verified && <span className="store-flag">{uiText("认证开发者")}</span>}
                            </div>
                            <button type="button" className="store-rating-button" onClick={()=>setDetails({id:item.id,tab:'reviews'})}><ModuleRatingLabel rating={item.rating}/></button>
                            <p className="store-card-summary">{item.description || uiText('作者还没有填写介绍。')}</p>
                            <div className="store-card-tags">
                                {item.platforms.map((name) => <span key={name} className="is-platform">{name.toUpperCase()}</span>)}
                                {item.pcEditorTitle && <span className="is-platform">PC · ASAV</span>}
                                {item.category && <span>{item.category}</span>}
                                {(item.capabilities ?? []).slice(0, 3).map((c) => <span key={c}>{capabilityNames[c] || c}</span>)}
                                <span>{prettySize(item.release.size)}</span>
                            </div>
                            <ModuleAuthors authors={item.authors} language={item.language} />
                            {item.publisher && (
                                <button type="button" className="store-publisher" onClick={()=>setDetails({id:item.id,tab:'author'})}>
                                    <PublisherAvatar person={item.publisher}/><span><strong>{item.publisher.name}<ProfileBadges badges={item.publisher.badges}/></strong>
                                        <small>{uiText("发布者 ·")} {item.publisher.followers} {uiText("人关注")}</small></span><Icon name="chevron-right" size={13}/>
                                </button>
                            )}
                            {installed && (
                                <p className="module-installed-version">
                                    {uiText("已安装 v")} {item.installedVersion}{update ? `${uiText(" · 可更新到 v")}${item.release.version}` : ''}
                                </p>
                            )}
                            {item.compatibilityError && (
                                <p className="module-store-error">{item.compatibilityError}</p>
                            )}
                            <div className="store-module-actions"><button type="button" className="btn soft" onClick={()=>setDetails({id:item.id,tab:'overview'})}>{uiText("详情与评价")}</button><button
                                type="button"
                                className="btn primary"
                                disabled={
                                    !bridged ||
                                    transfer.busy ||
                                    Boolean(item.compatibilityError) ||
                                    Boolean(installed && !update)
                                }
                                onClick={() => void install(item)}
                            >
                                <Icon name={installed && !update ? 'check' : 'download'} size={15} />
                                {installed
                                    ? update
                                        ? uiText("更新编辑器")
                                        : uiText("已安装")
                                    : uiText("下载安装")}
                            </button>
                            </div>
                        </div>
                    </article>
                    );
                })}
            </div>
            <details className="module-store-config">
                <summary>{uiText("服务信息")}</summary>
                <label htmlFor="module-store-url">{uiText("模块服务地址")}</label>
                <div className="module-store-url-row">
                    <input
                        id="module-store-url"
                        className="form-input"
                        value={url}
                        readOnly
                        placeholder="xcsave"
                    />
                </div>
                <p>{uiText("可直接浏览模块和更新软件。下载或更新模块时需要登录 xcsave。")}</p>
                {!bridged && <p>{uiText("浏览器预览不连接本机服务，请在桌面端下载安装。")}</p>}
            </details>
        </section>
    );
}

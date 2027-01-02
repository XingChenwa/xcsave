import {pcSavesEnabled} from '../lib/platform';
import {uiText} from '../i18n';
import {ProfileBadges} from '../components/ProfileBadges';
import {Select} from '../components/Select';
import {useAccess} from './LoginPage';
import {AuthorPage, SaveDetails, preparePreview} from '../features/desktop/CommunityDetails';
import {trackTask} from '../features/desktop/tasks';
import {useEffect, useRef, useState} from 'react';
import {Events} from '@wailsio/runtime';
import type {Item} from '../../bindings/xcsave/modulehub/saveshare/models';
import type {SaveSource, SaveTarget} from '../../bindings/xcsavebeta/models';
import type {PS5Backup} from '../types';
import {backend} from '../api';
import {FeedbackDialog} from '../components/InboxButton';
import {Icon} from '../components/Icon';
import {ContentArtwork} from '../components/ContentArtwork';
import {UploadDialog} from '../components/UploadDialog';
import {usePS5ImportTarget} from '../hooks/usePS5ImportTarget';
import {OperationProgress} from '../components/OperationProgress';
import {cleanError, prettySize} from '../lib/format';
import {canConvertReplacement, differentReplacementName, replacementEncodingProblem, pcShareFiles, supportsPCShare} from '../lib/saveReplacement';

export type SaveSelection = {source: SaveSource; file: string; batch: boolean; folder: string; titleId?: string; account?: string; path?: string; hostId?:string};
export type SaveFlow =
    ({mode: 'publish'; previous?: Item} | {mode: 'local'; path: string; intent?: 'use' | 'bind' | 'replace' | 'ps5'} | {mode: 'use'; item: Item; intent?: 'ps5' | 'pc'}) & {selection?: SaveSelection; targetHostId?:string};
const labels: Record<string, string> = {get pending() { return uiText("待公开"); }, get approved() { return uiText("已公开"); }, get rejected() { return uiText("已下架"); }};
type BrowseProps = {
    selectionOnly?: boolean;
    initialPC?: boolean;
    selectedSave?: string;
    clearSelectedSave?: () => void;
    mine?: boolean;
    titleId?: string;
    onAddGame?: (titleId: string, name: string) => void;
    bridged: boolean;
    revision: number;
    open: (flow: SaveFlow) => void;
};
export function SaveCommunity({
    selectionOnly=false,
    mine = false,
    initialPC = false,
    selectedSave,
    clearSelectedSave,
    titleId,
    onAddGame,
    bridged,
    revision,
    open: startFlow,
}: BrowseProps) {
    const {requireLogin, userId} = useAccess();
    const open = async (flow: SaveFlow) => {
        if (
            flow.mode !== 'local' &&
            !(await requireLogin(flow.mode === 'use' ? uiText("下载并使用社区存档") : uiText("分享存档")))
        )
            return;
        setDetails(undefined);
        startFlow(flow);
    };
    const [items, setItems] = useState<Item[]>([]);
    const [query, setQuery] = useState('');
    const [refresh, reload] = useState(0);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [remove, setRemove] = useState('');
    const [report, setReport] = useState('');
    const [author, setAuthor] = useState(''),
        [details, setDetails] = useState<Item>(),
        [authorItems, setAuthorItems] = useState<Item[]>([]);
    const [game, setGame] = useState(initialPC ? 'pc:GTA6' : ''),
        [regionFilter, setRegionFilter] = useState(''),
        [version, setVersion] = useState(''),
        [feed, setFeed] = useState('all');
    const [favorites, setFavorites] = useState(false);
    const [reacting, setReacting] = useState(false);
    const [page,setPage]=useState(1),[total,setTotal]=useState(0);
    const [facets,setFacets]=useState<{games:Record<string,{title:string;count:number}>;regions:string[];versions:string[]}>({games:{},regions:[],versions:[]});
    const filters=new URLSearchParams({q:query,titleId:game==='pc:GTA6'?'':game||titleId||'',pc:game==='pc:GTA6'?'1':'',region:regionFilter,version,feed,favorite:favorites?'1':'',sort:feed==='popular'?'popular':feed==='downloads'?'downloaded':'recent',id:selectedSave||''}).toString();
    useEffect(()=>setPage(1),[filters,mine]);

    const selectedOpened = useRef(false);
    useEffect(() => {
        if (!selectedSave || loading || selectedOpened.current) return;
        const item = items.find(row => row.id === selectedSave);
        if (item) { selectedOpened.current = true; setDetails(item); }
    }, [selectedSave, loading, items]);
    async function react(item: Item, kind: 'liked' | 'favorite') {
        if (reacting || !(await requireLogin(kind === 'liked' ? uiText("给存档点赞") : uiText("收藏存档")))) return;
        setReacting(true);
        setError('');
        const value = !item[kind];
        try {
            await backend.saveReaction(item.id, kind, value);
            setItems((prev) =>
                prev.map((row) =>
                    row.id !== item.id
                        ? row
                        : {
                              ...row,
                              [kind]: value,
                              likes:
                                  kind === 'liked'
                                      ? Math.max(0, (row.likes || 0) + (value ? 1 : -1))
                                      : row.likes,
                          },
                ),
            );
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setReacting(false);
        }
    }
    useEffect(() => {
        if (!bridged || (mine && !userId)) return;
        let closed = false;
        setLoading(true);
        setError('');
        backend
            .sharedSavesPage(mine,page,filters)
            .then((rows) => {
                if (!closed) {setItems(rows.items || []);setTotal(rows.total || 0);setFacets({games:Object.fromEntries(Object.entries(rows.games||{}).map(([id,v])=>[id,{title:v?.title||id,count:v?.count||0}])),regions:rows.regions||[],versions:rows.versions||[]});if(rows.total>0&&page>Math.ceil(rows.total/10))setPage(Math.ceil(rows.total/10));}
            })
            .catch((err) => {
                if (!closed) setError(cleanError(err));
            })
            .finally(() => {
                if (!closed) setLoading(false);
            });
        return () => {
            closed = true;
        };
    }, [mine, revision, refresh, bridged, userId,page,filters]);
    useEffect(() => {
        if (userId) return;
        setFavorites(false);
        setFeed((prev) => (prev === 'downloads' || prev === 'follow' ? 'all' : prev));
        setAuthor('');
        setAuthorItems([]);
        setDetails(undefined);
        setReport('');
        setItems([]);
    }, [userId]);
    useEffect(() => {
        const update = () => reload((n) => n + 1);
        window.addEventListener('xc:downloaded', update);
        return () => window.removeEventListener('xc:downloaded', update);
    }, []);
    async function del(id: string) {
        setLoading(true);
        try {
            await backend.deleteSharedSave(id);
            setRemove('');
            reload((n) => n + 1);
        } catch (e) {
            setError(cleanError(e));
            setLoading(false);
        }
    }
    const group = new Map(Object.entries(facets.games));
    const pc = game === 'pc:GTA6' || /^(GTA6|GTAVI)$/i.test(titleId || '');
    const scoped = items.filter(i => pc ? supportsPCShare(i) :
        (!game || i.titleId === game) && (!titleId || i.titleId?.toUpperCase() === titleId.toUpperCase()));
    const shown = scoped.filter(
        (i) =>
            (!favorites || mine || i.favorite) &&
            (feed !== 'follow' || i.following) &&
            (feed !== 'downloads' || !!i.downloaded) &&
            (!version || i.gameVersion === version) &&
            (!regionFilter || regionFilter === i.region) &&
            [i.title, i.titleId, i.progress, ...(i.progresses || []), i.description, i.tags, i.author, i.region, i.gameVersion]
                .join(' ')
                .toLowerCase()
                .includes(query.toLowerCase().trim()),
    );
    if (feed === 'downloads') shown.sort((a, b) => (b.downloaded || 0) - (a.downloaded || 0));
    if (feed === 'popular') shown.sort((a, b) => (b.downloads || 0) - (a.downloads || 0));
    return (
        <section className={mine || titleId ? 'share-list' : 'studio-page share-list'}>
            {selectedSave && <div className="store-link-notice" role="status"><span>{loading ? uiText("正在读取官网选中的存档…") : items.some(row => row.id === selectedSave) ? uiText("官网选中的存档。确认后再下载和选择替换目标。") : error ? uiText("读取失败，请重试。") : uiText("这份存档可能已下架或尚未公开。")}</span><button className="button ghost" onClick={clearSelectedSave}>{uiText("查看全部存档")}</button></div>}
            {author && (
                <AuthorPage
                    id={author}
                    publicItems={items}
                    close={() => setAuthor('')}
                    refresh={() => reload((n) => n + 1)}
                    onSelect={(i, all) => {
                        setAuthorItems(all);
                        setAuthor('');
                        setDetails(i);
                    }}
                />
            )}
            {details && (
                <SaveDetails
                    item={details}
                    items={authorItems.length ? authorItems : items}
                    refresh={() => reload((n) => n + 1)}
                    close={() => setDetails(undefined)}
                    open={(item, intent) => {
                        void open({mode: 'use', item, intent});
                    }}
                />
            )}
            <div className="share-tools">
                <h2>
                    {mine ? uiText("我的分享") : uiText("社区存档")} <small>{total}</small>
                </h2>
                {mine && (
                    <button className="btn sm" disabled={!bridged} onClick={() => setAuthor('me')}>
                        {uiText("我的公开主页")}</button>
                )}
                {!mine && (
                    <button
                        className="btn sm"
                        aria-pressed={favorites}
                        onClick={async () => {
                            if (await requireLogin(uiText("查看收藏的存档"))) setFavorites((v) => !v);
                        }}
                    >
                        <Icon name="star" size={15} />
                        {uiText("我的收藏")}</button>
                )}
                <label className="save-find">
                    <Icon name="search" size={16} />
                    <input
                        type="search"
                        aria-label={uiText("搜索分享")}
                        placeholder={uiText("游戏名、ID、作者或标签")}
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                    />
                </label>
                <button
                    className="btn sm"
                    onClick={() => reload((n) => n + 1)}
                    disabled={loading || !bridged}
                    title={uiText("刷新")}
                >
                    <Icon name="refresh" size={16} />
                </button>
                {!selectionOnly&&<button className="btn primary" disabled={!bridged} onClick={() => open({mode: 'publish'})}>
                    <Icon name="upload" size={16} />
                    {uiText("分享存档")}</button>}
            </div>
            {pc && <p className="page-guide">
                <Icon name="monitor" size={15}/>
                <span>{uiText("支持整份 PC 剧情存档，也可选择单个槽位。导入后可预览并全部替换。")}</span>
            </p>}
            {selectionOnly&&<p className="page-guide"><Icon name="shield" size={15}/><span>{uiText("选择后核对来源文件和自己的目标 PSN 账号，替换工作副本后再确认传回。")}</span></p>}
            {!selectionOnly && !mine && !pc && (
                <p className="page-guide">
                    <Icon name="info" size={15}/>
                    <span>
                        <strong>{uiText("下载后可本地使用，也可以配对后导入自己的 PS5。")}</strong>
                        {uiText("目标 PSN 账号可以不填，由你自行判断是不是自己的存档。同一游戏的不同地区 ID 可以互相导入，例如把 PPSA38500 用到 PPSA01547。导入后可直接传回。")}</span>
                </p>
            )}
            {error && (
                <p role="alert" className="share-error">
                    {error}
                </p>
            )}
            {!mine && (
                <div className="xc-share-filters">
                    <div className="xc-tabs">
                        {[
                            ['all', uiText("最新")],
                            ['popular', uiText("热门")],
                            ['follow', uiText("关注")],
                            ['downloads', uiText("下载记录")],
                        ].map(([v, l]) => (
                            <button
                                key={v}
                                aria-pressed={feed === v}
                                onClick={async () => {
                                    if (
                                        (v === 'follow' || v === 'downloads') &&
                                        !(await requireLogin(uiText("查看") + l))
                                    )
                                        return;
                                    setFeed(v);
                                }}
                            >
                                {l}
                            </button>
                        ))}
                    </div>
                    {!titleId && (
                        <Select label={uiText("按游戏筛选")} value={game}
                            onChange={id => { setGame(id); setRegionFilter(''); setVersion(''); }}
                            options={[
                                {value: '', label: uiText("全部 PS5 游戏 · ") + group.size},
                                ...(pcSavesEnabled ? [{value: 'pc:GTA6', label: uiText("PC 可用 · GTA VI"), icon:'monitor' as const}] : []),
                                ...[...group].map(([value, item]) => ({
                                    value, label: item.title, detail: value, meta: item.count + uiText(" 份"),
                                })),
                            ]}/>
                    )}
                    <Select label={uiText("地区")} value={regionFilter} onChange={setRegionFilter}
                        options={[
                            {value: '', label: uiText("全部地区")},
                            ...facets.regions.map(v => ({value: v, label: v})),
                        ]}/>
                    <Select label={uiText("游戏版本")} value={version} onChange={setVersion}
                        options={[
                            {value: '', label: uiText("全部版本")},
                            ...facets.versions.map(v => ({value: v, label: v})),
                        ]}/>
                </div>
            )}
            {report && <FeedbackDialog saveID={report} close={() => setReport('')} />}
            <div className="share-rows">
                {loading && <div className="share-empty">{uiText("正在读取存档…")}</div>}
                {!loading && !shown.length && !error && (
                    <div className="share-empty">
                        <Icon name={query ? 'search' : 'layers'} size={32} />
                        <strong>
                            {query
                                ? uiText("没有匹配的存档")
                                : favorites
                                  ? uiText("还没有收藏的存档")
                                  : mine
                                    ? uiText("你还没有分享存档")
                                    : uiText("还没有公开的存档")}
                        </strong>
                        {!query && !favorites && (
                            <span>
                                {pc ? uiText("这里会显示可导入 PC 的 GTA VI 剧情分享。") : mine
                                    ? uiText("选择存档 ZIP 或文件夹，填写说明后即可分享。提交成功后直接公开。")
                                    : uiText("登录后可以浏览。下载后可本地使用，也可以配对后导入自己的 PS5 并直接传回。")}
                            </span>
                        )}
                    </div>
                )}
                {!loading &&
                    shown.map((i) => (
                        <article key={i.id} className="share-row">
                            <ContentArtwork
                                className="save-symbol"
                                src={i.cover}
                                titleId={i.titleId}
                                title={i.title || i.titleId}
                            />
                            <div className="save-copy">
                                <strong>
                                    {i.title} <code>{i.titleId}</code>
                                </strong>
                                {i.progress && <p className="save-progress">{uiText("进度")} {i.progress}</p>}
                                <p>{i.description}</p>
                                {mine && i.review && <p className="review-note">{uiText("下架原因")} {i.review}</p>}
                                <small>
                                    {i.authorId ? (
                                        <button className="xc-author" onClick={() => setAuthor(i.authorId!)}>
                                            {i.author || uiText("用户 ") + i.authorId}<ProfileBadges badges={i.authorBadges}/>
                                        </button>
                                    ) : (
                                        i.author
                                    )}
                                    　{[i.gameVersion, i.region, i.tags].filter(Boolean).join(' · ')}
                                </small>
                                <div>
                                    <small>
                                        {i.downloads || 0} {uiText("次下载　·")} {new Date(i.created * 1000).toLocaleDateString()}　·　
                                        {prettySize(i.size)}
                                        　·　{i.slots || 1} {uiText("个槽位 ·")} {i.files?.length} {uiText("个文件")}</small>
                                </div>
                                {!mine && (
                                    <div className="social-actions">
                                        <button
                                            type="button"
                                            onClick={() => {
                                                setAuthorItems([]);
                                                setDetails(i);
                                            }}
                                        >
                                            {uiText("查看详情")} {i.preview ? uiText(" · 有预览") : ''}
                                        </button>
                                        <button
                                            type="button"
                                            aria-pressed={!!i.liked}
                                            disabled={reacting}
                                            onClick={() => void react(i, 'liked')}
                                        >
                                            <Icon name="heart" size={15} />{uiText("赞")} {i.likes || 0}
                                        </button>
                                        <button
                                            type="button"
                                            aria-pressed={!!i.favorite}
                                            disabled={reacting}
                                            onClick={() => void react(i, 'favorite')}
                                        >
                                            <Icon name="star" size={15} />
                                            {i.favorite ? uiText("已收藏") : uiText("收藏")}
                                        </button>
                                        {!pc && onAddGame && i.titleId && (
                                            <button
                                                type="button"
                                                onClick={() => onAddGame(i.titleId, i.title)}
                                            >
                                                <Icon name="plus" size={15} />
                                                {uiText("加入游戏库")}</button>
                                        )}
                                        <button
                                            type="button"
                                            onClick={async () => {
                                                if (await requireLogin(uiText("反馈存档问题"))) setReport(i.id);
                                            }}
                                        >
                                            <Icon name="flag" size={14} />
                                            {uiText("举报")}</button>
                                    </div>
                                )}
                            </div>
                            {mine ? (
                                <>
                                    <span className="studio-pill">{labels[i.status]}</span>
                                    {i.status === 'approved' && (
                                        <button
                                            className="btn sm"
                                            onClick={() => open({mode: 'publish', previous: i})}
                                        >
                                            {uiText("提交更新")}</button>
                                    )}
                                    {remove === i.id ? (
                                        <>
                                            <button className="btn sm" onClick={() => setRemove('')}>
                                                {uiText("取消")}</button>
                                            <button className="btn sm" onClick={() => void del(i.id)}>
                                                {uiText("确认删除")}</button>
                                        </>
                                    ) : (
                                        <button className="btn sm" onClick={() => setRemove(i.id)}>
                                            {uiText("删除")}</button>
                                    )}
                                </>
                            ) : (
                                <div className="social-actions">
                                    {pcSavesEnabled && supportsPCShare(i) && <button className="btn sm" onClick={() => open({mode: 'use', item: i, intent: 'pc'})}>
                                        <Icon name="monitor" size={15}/>
                                        {uiText("在 PC 使用")}</button>}
                                    <button className="btn sm" onClick={() => open({mode: 'use', item: i})}>
                                        <Icon name="download" size={15} />
                                        {uiText(selectionOnly?"选择这份存档":"下载使用")}</button>
                                    {!selectionOnly && i.titleId !== 'GTA6' && <button className="btn sm" onClick={() => open({mode: 'use', item: i, intent: 'ps5'})}>
                                        <Icon name="upload" size={15} />
                                        {uiText("导入到自己的 PS5")}</button>}
                                </div>
                            )}
                        </article>
                    ))}
            </div>
            <nav className="share-pagination" aria-label={uiText('存档分页')}>
                <button className="btn" disabled={loading||page<=1} onClick={()=>setPage(p=>p-1)}>{uiText('上一页')}</button>
                <span role="status">{page} / {Math.max(1,Math.ceil(total/10))} · {uiText('每页 10 个存档')} · {total}</span>
                <button className="btn" disabled={loading||page*10>=total} onClick={()=>setPage(p=>p+1)}>{uiText('下一页')}</button>
            </nav>
        </section>
    );
}

export type ReplacementSummary = {sourceTitle:string;sourceFile:string;progress:string;targetFile:string;accountSuffix:string};

type FlowProps = {
    onReplacementReady?: (summary:ReplacementSummary)=>void;
 targetDir?: string;
 targetTitleId?: string;
    flow: SaveFlow;
    backups: PS5Backup[];
    close: () => void;
    published: (item?: Item) => void;
    workspace: (dir: string) => void;
    connectPS5?: (selection: SaveSelection) => void;
    onPC?: (source: SaveSource) => void;
};
function backupChoice(b: PS5Backup) {
    return {
        value: b.downloadDir,
        label: b.titleName || b.titleId,
        meta: b.timestamp,
        detail: [b.ownerName || b.owner, b.titleId].filter(Boolean).join(' · '),
    };
}

export function SaveDialog({flow, backups, close, published, workspace, connectPS5, onPC, targetDir, targetTitleId, onReplacementReady}: FlowProps) {
    const publish = flow.mode === 'publish';
    const community = flow.mode === 'use';
    const pc = community && (flow.intent === 'pc' || flow.item.titleId === 'GTA6');
    const bind = !targetDir && ((flow.mode === 'local' && (flow.intent === 'bind' || flow.intent === 'ps5' || !!flow.selection))
        || (flow.mode === 'use' && flow.intent === 'ps5'));
    const replace = (flow.mode === 'local' && flow.intent === 'replace') || (!!targetDir&&flow.mode==='use');
    const adopt = !publish && !bind && !replace;
    const importTarget=usePS5ImportTarget(Boolean(bind&&!flow.selection&&connectPS5),flow.targetHostId);
    const options = backups.filter(
        (b) => !b.localOnly && (b.hasImported || b.hasWorkspace) && (!targetDir||b.downloadDir===targetDir),
    );
    const [dir, setDir] = useState(targetDir || (replace || (bind && flow.selection) ? (flow.mode === 'local' ? flow.path : '') : ''));
    const [library, setLibrary] = useState<{id: string; dir: string; targets: SaveTarget[]; path: string}>();
    const [source, setSource] = useState<SaveSource | undefined>(flow.selection?.source);
    const [targets, setTargets] = useState<SaveTarget[]>([]);
    const [target, setTarget] = useState('');
    const [file, setFile] = useState(flow.selection?.file || '');
    const [desc, setDesc] = useState('');
    const [tags, setTags] = useState('');
    const [region, setRegion] = useState('');
    const [preview, setPreview] = useState('');
    const previous = flow.mode === 'publish' ? flow.previous : undefined;
    const [gameVersion, setGameVersion] = useState('');
    const [workspaceID, setWorkspaceID] = useState('');
    const [error, setError] = useState('');
    const [targetError, setTargetError] = useState('');
    const [busy, setBusy] = useState('');
    const [download, setDownload] = useState<{done: number; total: number} | null>(null);
    const downloadStarted = useRef(0);
    const [confirm, setConfirm] = useState(false);
    const [saved, setSaved] = useState('');
    const [done, setDone] = useState('');
    const modal = useRef<HTMLDialogElement>(null);
    const draft = useRef(flow.selection?.source.id || '');
    const handoff = useRef(false);
    const lock = useRef(false);
    const [batch, setBatch] = useState(flow.selection?.batch || false);
    const [slotFolder, setSlotFolder] = useState(flow.selection?.folder || '');
    const [convertFormat, setConvertFormat] = useState(false);
    const [identity, setIdentity] = useState<{account:string;source:string;hostName:string;userName:string;localOnly:boolean} | null>(null);
    const [psnAccount, setPsnAccount] = useState(flow.selection?.account || '');
    const [returnOpen, setReturnOpen] = useState(false);
    const [regions, setRegions] = useState<{titleId: string; name: string; region: string}[]>([]);
    const [targetTitle, setTargetTitle] = useState(flow.selection?.titleId || '');
    const psnFilled = psnAccount.trim() !== '';
    const psnValid = /^[0-9a-f]{16}$/i.test(psnAccount.trim()) && psnAccount.trim() !== '0000000000000000';
    const psnReady = !psnFilled || psnValid;
    const sameGame = (left?: string, right?: string) =>
        !left || !right || left === right || (regions.some((row) => row.titleId === left) && regions.some((row) => row.titleId === right));
    const slotNames = Array.from(new Set<string>(source?.files?.map((s: string) => s.split('/')[0]) || []));
    const unrooted = (source?.slots || 1) === 1;
    const group = !unrooted || (source?.files?.length || 0) > 1;
    const targetContainer = target.split('/').slice(0,2).join('/');
    const candidates = (source?.files || [])
        .filter((n) => !batch || !slotFolder || n.startsWith(slotFolder + '/'))
        .map((name) => {
            const hit = targets.filter(
                (t) =>
                    sameGame(t.titleId, source?.titleId) &&
                    (unrooted
                        ? t.file.toLowerCase() === name.toLowerCase() && (!batch || t.path.startsWith(targetContainer + '/'))
                        : t.path.split('/').slice(1).join('/').toLowerCase() === name.toLowerCase()),
            );
            return {name, target: hit.length === 1 ? hit[0] : undefined};
        });
    const missing = new Set(candidates.filter((row) => !row.target).map((row) => row.name.split('/')[0]));
    const matches = candidates.map((row) =>
        batch && ((unrooted && missing.size > 0) || missing.has(row.name.split('/')[0])) ? {...row, target: undefined} : row,
    );
    const matched = matches.flatMap((row) => (row.target ? [row.target] : []));
    useEffect(() => {
        const hit = matches.find((m) => m.name === file)?.target;
        if (hit) setTarget(hit.path);
    }, [file, source, targets]);
    const dest = targets.find((t) => t.path === target);
    const conversionAvailable = batch
        ? matches.some(row => canConvertReplacement(source, row.name, row.target, sameGame(source?.titleId, row.target?.titleId)))
        : canConvertReplacement(source, file, dest, sameGame(source?.titleId, dest?.titleId));
    const converting = convertFormat && conversionAvailable;
    const encodingProblem = batch
        ? matches.map(row => replacementEncodingProblem(source, row.name, row.target, converting)).find(Boolean) || ''
        : replacementEncodingProblem(source, file, dest, converting);
    const differentName = !!dest && differentReplacementName(file, dest.file);
    const mismatch = !!(dest && source?.titleId && !sameGame(dest.titleId, source.titleId));
    useEffect(() => {
        setConvertFormat(false);
        setConfirm(false);
    }, [source?.id, file, target, batch, slotFolder]);
    function useSource(next: SaveSource) {
        if (next.platform === 'pc' && !publish) { usePC(next); return; }
        draft.current = next.id;
        setSource(next);
        setBatch(false);
        setSlotFolder('');
        setFile(next.files?.[0] || '');
        setSaved('');
        setConfirm(false);
    }
    function usePC(next: SaveSource) {
        draft.current = next.id;
        if (!onPC || !pcShareFiles(next).length) throw Error(uiText("这份分享没有可用于 PC 的 GTA VI 剧情存档"));
        handoff.current = true;
        onPC(next);
    }
    async function run(message: string, action: () => Promise<void>) {
        if (lock.current) return;
        lock.current = true;
        setBusy(message);
        setError('');
        try {
            if ([uiText("正在下载并校验…"), uiText("正在提交…"), uiText("正在备份并替换…"), uiText("正在转换、校验并替换…"), uiText("正在保存…")].includes(message))
                await trackTask(message.replace('正在', '').replace('…', '') + uiText(" · 存档"), action);
            else await action();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy('');
            lock.current = false;
        }
    }
    async function pickLibrary(dir: string) {
        setSource(undefined);
        setFile('');
        setLibrary(undefined);
        if (!dir) return;
        await run(uiText("正在查找存档槽位…"), async () => {
            const m = await backend.ps5RawWorkspace(dir);
            const files = (await backend.saveTargets(m.id)) || [];
            const all = new Map<string, SaveTarget>();
            for (const t of files) {
                const folder = t.path.split('/').slice(0, 2).join('/');
                if (!all.has(folder)) all.set(folder, {...t, path: folder});
            }
            const choices = Array.from(all.values());
            if (!choices.length) throw Error(uiText("没有可用的存档槽位"));
            setLibrary({id: m.id, dir, targets: choices, path: m.workspaceDir});
        });
    }
    function choose(folder: boolean, path?: string, fromLibrary = false) {
        void run(uiText("正在读取存档…"), async () => {
            const selection = path || (await backend.pickSaveSource(folder));
            if (!selection) return;
            if (!fromLibrary) setLibrary(undefined);
            setSource(undefined);
            setFile('');
            useSource(await backend.inspectSaveSource(selection, !publish));
        });
    }
    useEffect(() => {
        const dialog = modal.current!;
        dialog.showModal();
        let active = true;
        const timer = window.setTimeout(() => {
            if (community && !flow.selection) {
                downloadStarted.current = Date.now();
                void run(uiText("正在下载并校验…"), async () => {
                    const downloaded = await backend.downloadSharedSave(flow.item.id, flow.item.digest);
                    if (!active) {
                        await backend.closeSaveSource(downloaded.id);
                        return;
                    }
                    window.dispatchEvent(new Event('xc:downloaded'));
                    if (pc) usePC(downloaded);
                    else useSource(downloaded);
                });
            }
        }, 0);
        return () => {
            active = false;
            window.clearTimeout(timer);
            dialog.close();
            if (draft.current && !handoff.current) void backend.closeSaveSource(draft.current);
        };
    }, [flow]);
    useEffect(() => {
        if (flow.mode !== 'use') return;
        const id = flow.item.id;
        return Events.On('share-download', (event) => {
            const payload = event.data as {id?: string; done?: number; total?: number} | {id?: string; done?: number; total?: number}[];
            const data = Array.isArray(payload) ? payload[0] : payload;
            if (!data || data.id !== id) return;
            setDownload({done: Number(data.done) || 0, total: Number(data.total) || 0});
        });
    }, [flow]);
    useEffect(() => {
        if (community || confirm || done || source) return;
        return Events.On('save-drop', (event) => {
            const files = event.data as string[];
            if (Array.isArray(files) && files.length === 1 && typeof files[0] === 'string')
                choose(false, files[0]);
            else setError(uiText("请一次拖入一个文件或目录"));
        });
    }, [community, confirm, done, source]);
    useEffect(() => {
        if (publish || community || source || targetDir || flow.mode !== 'local') return;
        let active = true;
        const timer = window.setTimeout(async () => {
            try {
                const m = await backend.ps5RawWorkspace(flow.path);
                if (!m.titles[0]) throw Error(uiText("没有可用的存档槽位"));
                const imported = await backend.inspectLibraryCollection(m.id, m.titles[0].titleId);
                if (!active) { void backend.closeSaveSource(imported.id); return; }
                useSource(imported);
                if (bind && !flow.selection) {
                    setBatch((imported.slots || 1) > 1 || (imported.files?.length || 0) > 1);
                    const owner = await backend.ps5ReplacementIdentity(m.id);
                    if (!active) return;
                    setPsnAccount(owner.account || '');
                    setTargetTitle(m.titles[0].titleId);
                }
            } catch (e) {
                if (active) setError(cleanError(e));
            }
        }, 0);
        return () => {
            active = false;
            window.clearTimeout(timer);
        };
    }, [flow, publish, community, bind, source]);
    useEffect(() => {
        if (!source?.titleId) return;
        let active = true;
        void backend.sameGameTitles(source.titleId).then((rows) => {
            if (!active) return;
            const list = (rows || []).map((row) => ({titleId: row.titleId, name: row.name, region: row.region}));
            setRegions(list);
            setTargetTitle((current) => {
                if (current) return current;
                const owned = new Set(backups.map((b) => b.titleId));
                if (source.titleId && owned.has(source.titleId)) return source.titleId;
                const preferred = list.find((row) => owned.has(row.titleId) && row.titleId !== source.titleId);
                return preferred?.titleId || source.titleId || '';
            });
        }).catch(() => {
            if (active) setTargetTitle((current) => current || source.titleId || '');
        });
        return () => { active = false; };
    }, [source?.titleId, backups]);
    useEffect(() => {
        if (publish || adopt || !dir) return;
        let active = true;
        setTargets([]);
        setTarget('');
        setTargetError('');
        setWorkspaceID('');
        setIdentity(null);
        setPsnAccount('');
        const timer = window.setTimeout(async () => {
            try {
                const m = await backend.ps5RawWorkspace(dir);
                if (m.localOnly) {
                    if (active) setDir('');
                    return;
                }
                const list = ((await backend.saveTargets(m.id)) || []).filter(t=>!targetTitleId||t.titleId===targetTitleId);
                const owner = await backend.ps5ReplacementIdentity(m.id);
                if (!active) return;
                const eligible = source?.titleId && regions.length ? list.filter((t) => sameGame(t.titleId, source.titleId)) : list;
                if (!eligible.length) throw Error(uiText("未找到可替换的游戏文件"));
                setTargets(eligible);
                setTarget(eligible[0].path);
                setWorkspaceID(m.id);
                setIdentity(owner);
                setPsnAccount(flow.selection?.account || owner.account);
            } catch (e) {
                if (active) setTargetError(cleanError(e));
            }
        }, 0);
        return () => {
            active = false;
            window.clearTimeout(timer);
        };
    }, [dir, flow, publish, adopt, source?.titleId, regions]);
    const finish = () => {
        if (!lock.current) close();
    };
    return (
        <><dialog
            className="save-dialog"
            ref={modal}
            onCancel={(e) => {
                e.preventDefault();
                finish();
            }}
        >
            <header>
                <h2>
                    {pc ? uiText("导入 PC 存档") : done
                        ? uiText("替换完成")
                        : publish
                          ? uiText("分享存档")
                          : confirm
                            ? adopt ? uiText("确认导入使用") : uiText("确认替换存档")
                            : community
                              ? uiText("使用社区存档")
                              : bind
                                ? uiText("导入到自己的 PS5")
                                : adopt
                                  ? uiText("导入使用")
                                  : uiText("导入替换")}
                </h2>
                <button className="btn sm" aria-label={uiText("关闭")} disabled={!!busy} onClick={finish}>
                    <Icon name="x" size={16} />
                </button>
            </header>
            {done ? (
                <>
                    <p>
                        {uiText("已替换工作副本中的")}<b>{batch ? uiText("匹配的存档文件") : dest?.file}</b>
                        {uiText("。原始备份和主机存档保持不变。")}</p>
                    <label>
                        {uiText("替换前的文件")}<code>{done}</code>
                    </label>
                    <footer>
                        {!targetDir&&<button className="btn" onClick={close}>
                            {uiText("完成")}</button>}
                        <button className="btn primary" onClick={() => {onReplacementReady?.({sourceTitle:source?.title||source?.titleId||'',sourceFile:batch?uiText('匹配的存档文件'):file,progress:source?.fileProgress?.[file]||source?.progress||'',targetFile:batch?uiText('匹配的存档文件'):dest?.file||'',accountSuffix:psnAccount.trim().slice(-4)});workspace(dir);}}>
                            {uiText(targetDir?"继续引导":"打开工作区")}</button>
                        {!targetDir&&<button className="btn primary" onClick={() => {modal.current?.close(); setReturnOpen(true);}}>
                            {uiText("传回目标 PS5")}</button>}
                    </footer>
                </>
            ) : (
                <>
                    {community && busy === uiText("正在下载并校验…") && (
                        <OperationProgress
                            label={uiText("正在下载并校验")}
                            state={{
                                phase: 'downloading',
                                startedAt: downloadStarted.current,
                                downloadedBytes: download?.done || 0,
                                downloadTotalBytes: download?.total || 0,
                            }}
                        />
                    )}
                    {!community && !confirm && !source && (
                        <div id="save-drop" data-file-drop-target className="save-drop">
                            <Icon name="upload" size={23} />
                            <strong>
                                {publish
                                    ? uiText("拖入 PS5 / PC 存档 ZIP 或文件夹，可含全部槽位")
                                    : uiText("拖入要使用的文件、ZIP 或文件夹")}
                            </strong>
                            <small>
                                {publish
                                    ? uiText("PS5 需包含 param.sfo；PC 支持 VODKA 版本包或整份存档目录，同一游戏合计最多 64 MB")
                                    : adopt
                                      ? uiText("可选择 PS5 已解密存档或整份 PC 存档。PC 存档会进入分步导入；PS5 账号可选填。")
                                      : uiText("支持整包、指定槽位和单个文件，保留本机账号和系统数据")}
                            </small>
                            <div>
                                <button disabled={!!busy} className="btn sm" onClick={() => choose(false)}>
                                    {publish ? uiText("选择 ZIP") : uiText("选择文件或 ZIP")}
                                </button>
                                <button disabled={!!busy} className="btn sm" onClick={() => choose(true)}>
                                    {uiText("选择文件夹")}</button>
                            </div>
                        </div>
                    )}
                    {publish && options.length > 0 && (
                        <div className="save-library-pick">
                            <label>
                                {uiText("或从存档库分享")}<Select label={uiText("从存档库分享")} disabled={!!busy} value={library?.dir || ''}
                                    onChange={next => void pickLibrary(next)}
                                    options={[{value: '', label: uiText("选择已解密备份")}, ...options.map(backupChoice)]}/>
                            </label>
                            {library && (
                                <label>
                                    {uiText("已保存的槽位")}<Select key={library.id} label={uiText("已保存的槽位")} disabled={!!busy}
                                        defaultValue="" search="搜索槽位或游戏 ID"
                                        onChange={value => {
                                            if (!value.startsWith('all:')) return choose(true, library.path + '/' + value, true);
                                            setSource(undefined);
                                            void run(uiText("正在检查同游戏槽位…"), async () => {
                                                useSource(await backend.inspectLibraryCollection(library.id, value.slice(4)));
                                            });
                                        }}
                                        options={[
                                            {disabled: true, value: '', label: uiText("选择槽位")},
                                            ...Array.from(new Set(library.targets.map(t => t.titleId))).flatMap(id => {
                                                const count = library.targets.filter(t => t.titleId === id).length;
                                                return count > 1 ? [{
                                                    value: 'all:' + id, label: uiText("全部 ") + count + uiText(" 个槽位"), detail: id, icon: 'layers' as const,
                                                }] : [];
                                            }),
                                            ...library.targets.map(t => ({
                                                value: t.path,
                                                label: t.progress || t.file,
                                                detail: t.progress ? t.file : t.path.split('/')[0],
                                                keywords: [t.titleId, t.progress, t.file].filter(Boolean).join(' '),
                                            })),
                                        ]}/>
                                </label>
                            )}
                        </div>
                    )}
                    {pc && <p>{uiText("选择本机槽位并确认后才会写入存档。")}</p>}
                    {source && (
                        <section className="source-info">
                            {!community && !confirm && (
                                <button
                                    className="btn sm"
                                    style={{alignSelf: 'flex-end'}}
                                    disabled={!!busy}
                                    onClick={() => {
                                        setLibrary(undefined);
                                        setSource(undefined);
                                        setFile('');
                                        setError('');
                                    }}
                                >
                                    {uiText("重新选择")}</button>
                            )}
                            <strong>
                                {source.title || uiText('单个本地文件')}　{source.titleId} · {prettySize(source.size)}
                            </strong>
                            {source.progress && <small>{uiText("游戏进度")} {source.progress}</small>}
                            {publish && source.platform === 'pc' ? (
                                <small>{uiText("将分享整份 PC 存档中的全部剧情槽位，保留游戏内容，不包含启动器配置、浏览器数据或账号文件。")}<br/>{source.files?.join('、')}
                                    {!!source.excludedSlots&&<><br/>{uiText('已排除非剧情槽位：')} {source.excludedSlots}</>}</small>
                            ) : publish ? (
                                <small>
                                    {uiText("将上传")} {source.slots || 1} {uiText("个槽位、")} {source.files?.length}{' '}
                                    {uiText("个游戏文件，以及只保留标题、ID 和游戏进度的 param.sfo")}<br />
                                    {source.files?.join('、')}
                                </small>
                            ) : adopt ? (
                                <small>{uiText("将导入全部槽位和游戏文件，并写入目标游戏 ID。填写了 PSN 账号时一并写入。")}</small>
                            ) : (
                                <>
                                    {group && (
                                        <div className="multi-toggle">
                                            <button
                                                className={!batch ? 'btn sm primary' : 'btn sm'}
                                                disabled={confirm || !!busy}
                                                onClick={() => {
                                                    setBatch(false);
                                                    setSlotFolder('');
                                                }}
                                            >
                                                {uiText("单个文件")}</button>
                                            {!unrooted && <button
                                                className={batch && slotFolder ? 'btn sm primary' : 'btn sm'}
                                                disabled={confirm || !!busy}
                                                onClick={() => {
                                                    setBatch(true);
                                                    setSlotFolder(file.split('/')[0] || slotNames[0]);
                                                }}
                                            >
                                                {uiText("指定槽位")}</button>}
                                            <button
                                                className={batch && !slotFolder ? 'btn sm primary' : 'btn sm'}
                                                disabled={confirm || !!busy}
                                                onClick={() => {
                                                    setBatch(true);
                                                    setSlotFolder('');
                                                }}
                                            >
                                                {uiText("整包替换 ·")} {unrooted ? `${source.files?.length || 0}${uiText(" 个文件")}` : `${source.slots}${uiText(" 个槽位")}`}
                                            </button>
                                        </div>
                                    )}
                                    {batch && slotFolder && (
                                        <label>
                                            {uiText("来源槽位")}<Select label={uiText("来源槽位")} value={slotFolder} disabled={confirm || !!busy} onChange={setSlotFolder}
                                                options={slotNames.map(n => ({value: n, label: n, detail: source.fileProgress?.[(source.files || []).find(f => f.startsWith(n + '/')) || ''] || uiText('未提供游戏进度')}))}/>
                                        </label>
                                    )}
                                    {!batch && (
                                        <label>
                                            {uiText("来源文件")}<Select label={uiText("来源文件")} disabled={confirm || !!busy} value={file} onChange={setFile}
                                                options={(source.files ?? []).map(n => ({value: n, label: n, detail: source.fileProgress?.[n] || uiText('未提供游戏进度'), meta: source.encodings?.[n]}))}/>
                                            <small>{uiText('游戏进度')} {source.fileProgress?.[file] || uiText('未提供游戏进度')}</small>
                                        </label>
                                    )}
                                </>
                            )}
                            {pcSavesEnabled && onPC && !publish && !confirm && !!pcShareFiles(source).length && (
                                <button className="btn sm" disabled={!!busy} onClick={() => usePC(source)}>
                                    <Icon name="monitor" size={15}/>{uiText("在 PC 使用")}</button>
                            )}
                            {community && !confirm && (
                                <button
                                    className="btn sm"
                                    disabled={!!busy}
                                    onClick={() =>
                                        void run(uiText("正在保存…"), async () =>
                                            setSaved(await backend.exportSaveSource(source.id)),
                                        )
                                    }
                                >
                                    {uiText("另存 ZIP")}</button>
                            )}
                            {saved && <code>{saved}</code>}
                        </section>
                    )}
                    {pc ? null : publish ? (
                        <>
                            {previous && (
                                <p>
                                    {uiText("更新《")} {previous.title}》 · {previous.titleId}
                                    {uiText("。提交成功后直接公开，旧版仍可使用。")}</p>
                            )}
                            {previous && source && source.titleId !== previous.titleId && (
                                <p role="alert">{uiText("请选用原分享对应的游戏存档。")}</p>
                            )}
                            <label className="desktop-file-picker">
                                {uiText("存档预览图（选填，公开前请检查个人信息）")}<span className="desktop-file-control"><Icon name="image" size={15}/>{uiText("选择预览图")}<input
                                    aria-label={uiText("选择存档预览图")}
                                    disabled={!!busy}
                                    type="file"
                                    accept="image/jpeg,image/png,image/webp"
                                    onChange={(e) => {
                                        const file = e.target.files?.[0];
                                        if (file)
                                            void run(uiText("正在处理预览图…"), async () => {
                                                setPreview('');
                                                setPreview(await preparePreview(file));
                                            });
                                    }}
                                /></span><small>{uiText("JPG、PNG 或 WebP")}</small>
                            </label>
                            {preview && (
                                <div>
                                    <img
                                        alt={uiText("预览")}
                                        className="xc-preview"
                                        src={'data:image/jpeg;base64,' + preview}
                                    />
                                    <button
                                        className="btn sm"
                                        disabled={!!busy}
                                        onClick={() => setPreview('')}
                                    >
                                        {uiText("移除图片")}</button>
                                </div>
                            )}
                            <label>
                                {uiText("存档说明")}<textarea
                                    value={desc}
                                    maxLength={600}
                                    disabled={!!busy}
                                    onChange={(e) => setDesc(e.target.value)}
                                    placeholder={uiText("例如通关进度、游戏版本和使用条件")}
                                    rows={4}
                                />
                            </label>
                            <div className="save-metadata">
                                <label>
                                    {uiText("标签")}<input
                                        placeholder={uiText("如 全收集、二周目")}
                                        maxLength={60}
                                        value={tags}
                                        disabled={!!busy}
                                        onChange={(e) => setTags(e.target.value)}
                                    />
                                </label>
                                <label>
                                    {uiText("游戏版本")}<input
                                        placeholder={uiText("选填")}
                                        maxLength={20}
                                        value={gameVersion}
                                        disabled={!!busy}
                                        onChange={(e) => setGameVersion(e.target.value)}
                                    />
                                </label>
                                <label>
                                    {uiText("地区")}<input
                                        placeholder={uiText("如 港服、日服、美服")}
                                        maxLength={24}
                                        value={region}
                                        disabled={!!busy}
                                        onChange={(e) => setRegion(e.target.value)}
                                    />
                                </label>
                            </div>
                            <small>{uiText("提交成功后即可公开下载。请确认游戏数据和说明中没有私人信息。")}</small>
                        </>
                    ) : adopt ? (
                        <>
                            {source && !source.titleId && <p className="share-error">{uiText("单文件没有游戏 ID，请选择含 param.sfo 的完整存档。")}</p>}
                            {source?.titleId && regions.length > 1 && (
                                <label>
                                    {uiText("目标游戏 ID")}<Select label={uiText("目标游戏 ID")} value={targetTitle} disabled={confirm || !!busy} onChange={setTargetTitle}
                                        options={regions.map((row) => ({
                                            value: row.titleId,
                                            label: row.titleId,
                                            detail: [row.name, row.region].filter(Boolean).join(' · '),
                                        }))}/>
                                </label>
                            )}
                            {source?.titleId && (
                                <section className="source-info">
                                    <strong>{uiText("导入后即可使用，不必选择备份")}</strong>
                                    <label>{uiText("目标 PSN 账号 ID（选填，16 位 Hex）")}<input aria-label={uiText("目标 PSN 账号 ID")} value={psnAccount} spellCheck={false} autoComplete="off"
                                            maxLength={16} disabled={!!busy || confirm}
                                            placeholder={uiText("可不填，例如 0123456789abcdef")}
                                            onChange={event => setPsnAccount(event.target.value)}/>
                                    </label>
                                    <small>{uiText("可以不填，由你自行判断这份存档是不是你的。填写时请用自己的 16 位十六进制账号，不能填写昵称或 8 位本地用户 ID。")} {source.titleId !== targetTitle && targetTitle ? `${uiText(" 将把 ")}${source.titleId}${uiText(" 改到 ")}${targetTitle}。` : ''}
                                        {uiText("同一游戏的不同地区版本可以直接导入。")}</small>
                                    {psnFilled && !psnValid && <p className="share-error">{uiText("请填写 16 位十六进制 PSN 账号 ID，或留空。")}</p>}
                                </section>
                            )}
                            {confirm && (
                                <p>
                                    {uiText("将导入这份存档，写入目标游戏")} {targetTitle || source?.titleId}{psnFilled ? `${uiText(" 和 PSN 账号 ")}${psnAccount.trim()}` : ''}{uiText("。\r\n                                    导入后可直接打开使用。")}</p>
                            )}
                        </>
                    ) : (
                        <>
                            {replace && options.length > 0 && !dir && (
                                <label>
                                    {uiText("目标备份")}<Select label={uiText("目标备份")} value={dir} disabled={confirm || !!busy} onChange={setDir}
                                        options={[{value:'',label:uiText("选择自己的 PS5 备份")}, ...options.map(backupChoice)]}/>
                                </label>
                            )}
                            {batch && unrooted && targets.length > 0 && <label>{uiText("目标存档容器")}<Select label={uiText("目标存档容器")} value={targetContainer} disabled={confirm || !!busy}
                                    onChange={container => setTarget(targets.find(t => t.path.startsWith(container + '/'))?.path || '')}
                                    options={Array.from(new Set(targets.filter(t => sameGame(t.titleId, source?.titleId))
                                        .map(t => t.path.split('/').slice(0,2).join('/')))).map(value => ({value,label:value.split('/')[1],detail:value.split('/')[0]}))}/>
                            </label>}
                            {bind && source?.titleId && regions.length > 1 && (
                                <label>
                                    {uiText("目标游戏 ID")}<Select label={uiText("目标游戏 ID")} value={targetTitle} disabled={confirm || !!busy} onChange={setTargetTitle}
                                        options={regions.map((row) => ({
                                            value: row.titleId,
                                            label: row.titleId,
                                            detail: [row.name, row.region].filter(Boolean).join(' · '),
                                        }))}/>
                                </label>
                            )}
                            {bind && source && connectPS5 && !confirm && !flow.selection && <div className="save-connect-target" role="status">
                                <strong>{importTarget.console?`${importTarget.console.name||'PS5'} · ${uiText(importTarget.state==='paired'?'已配对':'尚未配对')}`:uiText(importTarget.state==='checking'?'正在检查已选 PS5…':'选择要传回的 PS5')}</strong>
                                <p>{uiText(importTarget.state==='paired'?'这台 PS5 已配对。下一步直接选择目标用户，再核对存档并传回。':importTarget.state==='unpaired'?'这台 PS5 尚未配对。完成配对后会继续选择目标用户，无需先备份当前存档。':'已选择主机不代表已选定目标用户。下一步会保留你的主机选择，并继续确认目标用户。')}</p>
                                {importTarget.error&&<small>{uiText('暂未确认主机连接，可继续到设备页检查或重新选择。')}</small>}
                                <button type="button" className="btn ghost sm" disabled={!!busy||importTarget.state==='checking'} onClick={importTarget.refresh}>{uiText('重新检查主机')}</button>
                            </div>}
                            {bind && !flow.selection && (
                                <section className="source-info">
                                    <label>{uiText("目标 PSN 账号 ID（选填，16 位 Hex）")}<input aria-label={uiText("目标 PSN 账号 ID")} value={psnAccount} spellCheck={false} autoComplete="off"
                                            maxLength={16} disabled={!!busy || confirm}
                                            placeholder={uiText("可不填，例如 0123456789abcdef")}
                                            onChange={event => setPsnAccount(event.target.value)}/>
                                    </label>
                                    <small>{uiText("可以不填，由你自行判断这份存档是不是你的。填写时请用自己的 16 位十六进制账号。连接已配对的 PS5 后，会读取所选用户的账号用于传回。")}</small>
                                    {psnFilled && !psnValid && <p className="share-error">{uiText("请填写 16 位十六进制 PSN 账号 ID，或留空。")}</p>}
                                </section>
                            )}
                            {bind && !flow.selection ? null : !dir ? (
                                <p>{uiText("请选择要写入的工作副本。")}</p>
                            ) : targetError ? (
                                <p className="share-error">{targetError}</p>
                            ) : !dest ? (
                                <p>{uiText("正在读取工作副本…")}</p>
                            ) : batch ? (
                                <section className="multi-summary" aria-label={uiText("槽位匹配预览")} tabIndex={0}>
                                    <strong>
                                        {uiText("同名匹配")} {matched.length} / {matches.length} {uiText("个文件")}</strong>
                                    <p>
                                        {uiText("只替换游戏\r\n                                        ID、槽位和文件名都匹配的内容。缺少文件的槽位会整个跳过，主机账号信息保留。")}</p>
                                    {matches.map((row) => (
                                        <div key={row.name}>
                                            <span>{row.name}</span>
                                            <b>{row.target ? '→ ' + row.target.file : uiText("跳过")}</b>
                                        </div>
                                    ))}
                                </section>
                            ) : (
                                <label>
                                    {uiText("替换目标 ·")} {dest.titleId}
                                    <Select label={uiText("替换目标")} value={target} disabled={confirm || !!busy} onChange={setTarget}
                                        options={targets.map(t => ({
                                            value: t.path, label: t.file, meta: prettySize(t.size), detail: [t.path.split('/')[0], t.encoding].filter(Boolean).join(' · '),
                                        }))}/>
                                    <code>
                                        {dir} / {dest.path}
                                    </code>
                                </label>
                            )}
                            {identity && <section className="source-info">
                                <strong>{uiText("目标用户：")} {identity.userName || uiText('所选 PS5 用户')} · {identity.hostName || 'PS5'}</strong>
                                <label>{uiText("目标 PSN 账号 ID（16 位 Hex）")}<input aria-label={uiText("目标 PSN 账号 ID")} value={psnAccount} spellCheck={false} autoComplete="off"
                                        maxLength={16} disabled={!!busy || confirm} readOnly={!!identity.account && identity.source !== '本次确认的目标账号'}
                                        placeholder={uiText("例如 0123456789abcdef")}
                                        onChange={event => setPsnAccount(event.target.value)}/>
                                </label>
                                <small>{identity.source === '本次确认的目标账号' ? uiText("上次填写的目标账号，可在这里核对和修改。") : identity.account ? `${uiText("已从")}${identity.source}${uiText("识别。")}` : uiText("无法自动识别，请填写这位目标用户的 PSN 账号 ID。")}
                                    {uiText("使用你自己的目标账号，不能填写分享者的账号、昵称或 8 位本地用户 ID。游戏文件使用导入内容，目标账号和系统数据使用自己的备份。")}</small>
                            </section>}
                            {!batch && mismatch && <p className="share-error">{uiText("游戏 ID 不一致，无法替换。")}</p>}
                            {conversionAvailable && <section className="source-info save-conversion">
                                <label className="save-conversion-toggle">
                                    <input type="checkbox" checked={converting} disabled={confirm || !!busy}
                                        onChange={event => setConvertFormat(event.target.checked)}/>
                                    <span>{uiText("按目标存档格式转换（GTA VI）")}</span>
                                </label>
                                <small>{uiText("在本机使用目标槽的原始模板，校验后重建封装、槽位标识及容量。")} {batch ? uiText("仅转换受支持的剧情文件，其余文件仍按原校验。") : `${uiText("目标格式：")}${dest?.conversionFormat}。`}
                                    {uiText("转换失败不会写入，不需要额外安装模块或运行环境。")}</small>
                            </section>}
                            {encodingProblem && <p className="share-error" role="alert">{encodingProblem}</p>}
                            {!batch && !encodingProblem && !converting && differentName && <p role="note" className="settings-hint">
                                {uiText("来源")} {file} {uiText("与目标")} {dest?.file} {uiText("文件名不同。文件覆盖不会调整游戏内部的槽位标识；手动槽与自动槽之间的转换，请由支持该游戏的模块处理。")}</p>}
                            {confirm && batch && (
                                <p>
                                    {converting ? uiText("将先按各目标槽的原始模板转换并校验，再备份和替换以上 ") : uiText("将先备份再替换以上 ")}{matched.length}{' '}
                                    {uiText("个匹配文件，可能包含玩家配置和自动存档。请确认游戏版本兼容。")}</p>
                            )}
                            {confirm && !batch && (
                                <p>
                                    {uiText("将用")}<b>{file}</b>{converting ? `${uiText(" 转换为目标 ")}${dest?.conversionFormat}${uiText(" 后")}` : ''} {uiText("覆盖工作副本中的")}<b>{dest?.file}</b>
                                    {uiText("，并单独保留替换前的文件。")} {!source?.titleId
                                        ? uiText("单文件无法核对游戏 ID，请确认来源和格式。")
                                        : uiText("请确认存档版本与目标游戏兼容。")}
                                </p>
                            )}
                        </>
                    )}
                    {error && (
                        <p className="share-error" role="alert">
                            {error}
                        </p>
                    )}
                    <footer>
                        <small role="status">{busy}</small>
                        <button
                            className="btn"
                            disabled={!!busy}
                            onClick={() => (confirm ? setConfirm(false) : finish())}
                        >
                            {confirm ? uiText("返回") : uiText("取消")}
                        </button>
                        {pc ? null : publish ? (
                            <button
                                className="btn primary"
                                disabled={
                                    !!busy ||
                                    !source ||
                                    !desc.trim() ||
                                    (!!previous && previous.titleId !== source.titleId)
                                }
                                onClick={() =>
                                    void run(uiText("正在提交…"), async () => {
                                        const submitted = await backend.submitSave(
                                            source!.id,
                                            desc,
                                            tags.trim(),
                                            gameVersion.trim(),
                                            region.trim(),
                                            previous?.id || '',
                                            preview,
                                        );
                                        published(submitted);
                                    })
                                }
                            >
                                {uiText("提交分享")}</button>
                        ) : adopt ? (
                            <button
                                className="btn primary"
                                disabled={!!busy || !source?.titleId || !psnReady || !(targetTitle || source.titleId)}
                                onClick={() =>
                                    confirm
                                        ? void run(uiText("正在导入使用…"), async () => {
                                              const adopted = await backend.adoptSaveSource(source!.id, targetTitle || source!.titleId, psnAccount.trim());
                                              workspace(adopted.downloadDir);
                                          })
                                        : setConfirm(true)
                                }
                            >
                                {confirm ? uiText("导入使用") : uiText("下一步")}
                            </button>
                        ) : bind && !flow.selection ? (
                            <button className="btn primary" disabled={!!busy||!connectPS5||!source?.titleId||!psnReady||importTarget.state==='checking'} onClick={()=>void run(uiText('正在准备导入到 PS5…'),async()=>{
                                const adopted=await backend.adoptSaveSource(source!.id,targetTitle||source!.titleId,psnAccount.trim());
                                handoff.current=true;
                                connectPS5?.({source:source!,file,batch:true,folder:'',titleId:targetTitle||source!.titleId,account:psnAccount.trim(),path:adopted.downloadDir,hostId:importTarget.console?.hostId});
                            })}><Icon name="console" size={16}/>{uiText(importTarget.state==='checking'?'正在检查已选 PS5…':importTarget.state==='paired'?'选择目标用户':importTarget.state==='unpaired'?'配对并选择目标用户':'选择目标 PS5')}</button>
                        ) : (
                            <button
                                className="btn primary"
                                disabled={
                                    !!busy ||
                                    !file ||
                                    !source ||
                                    !dest ||
                                    !psnValid ||
                                    !!encodingProblem ||
                                    (batch ? !matched.length : mismatch)
                                }
                                onClick={() =>
                                    confirm
                                        ? void run(converting ? uiText("正在转换、校验并替换…") : uiText("正在备份并替换…"), async () => {
                                              await backend.setPS5ReplacementAccount(workspaceID, psnAccount.trim());
                                              setDone(
                                                  batch
                                                      ? await backend.replaceSaveBatch(
                                                            workspaceID,
                                                            source!.id,
                                                            slotFolder,
                                                            matched,
                                                            converting,
                                                        )
                                                      : await backend.replaceSaveFile(
                                                            workspaceID,
                                                            target,
                                                            dest!.digest,
                                                            source!.id,
                                                            file,
                                                            converting,
                                                        ),
                                              );
                                          })
                                        : setConfirm(true)
                                }
                            >
                                {confirm ? converting ? uiText("转换、备份并替换") : uiText("备份并替换") : uiText("下一步")}
                            </button>
                        )}
                    </footer>
                </>
            )}
        </dialog>
        <UploadDialog open={returnOpen} packPath={dir} onClose={() => {setReturnOpen(false); modal.current?.showModal();}}/>
        </>
    );
}

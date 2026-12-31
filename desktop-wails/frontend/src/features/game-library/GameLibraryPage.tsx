import {pcSavesEnabled} from '../../lib/platform';
import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {useState} from 'react';
import type {ExternalModuleInfo} from '../../types';
import {gameMenu} from '../desktop/Tools';
import {PLATFORMS, platformShortLabel} from '../../game-modules';
import {Icon} from '../../components/Icon';
import {ModuleStorePanel} from '../module-store/ModuleStorePanel';
import {GameDetails, type GameActions} from './GameDetails';
import {ToolList} from './ToolList';
import {LibraryArtwork} from './LibraryArtwork';
import {AddGame} from './AddGame';
import {editionKey, gameMatches, hasEditor, type LibraryGame} from './games';
import './collection.css';

type Props = GameActions & {
    view?: 'installed' | 'store';
    storeModule?: string;
    onClearStoreModule?: () => void;
    selected?: string;
    catalog: ExternalModuleInfo[];
    loading: boolean;
    catalogError: string;
    platform: string;
    onPlatformChange: (platform: string) => void;
    onOpenDocs: () => void;
    onRefresh: () => void;
};
const filters = () => [
    ['all', uiText("全部游戏")],
    ['recent', uiText("最近使用")],
    ['star', uiText("收藏")],
    ['saved', uiText("有存档")],
    ['edit', uiText("可编辑")],
    ['tools', uiText("独立工具")],
];
export function GameLibraryPage(props: Props) {
    const {
        library,
        platform,
        onPlatformChange,
        selected,
        catalog,
        loading,
        bridged,
        catalogError,
        onRefresh,
        onOpenDocs,
        onOpenDevices,
        onSelectGame,
    } = props;
    const {games, prefs} = library;
    const [query, setQuery] = useState('');
    const [filter, setFilter] = useState('all');
    const [add, setAdd] = useState(false);
    const [managed, setManaged] = useState(false);
    const store = props.view === 'store';
    const grid = prefs.mode === 'grid';
    const platforms = [
        ...new Set([
            ...PLATFORMS.map((p) => p.id),
            ...library.profiles.map((p) => p.platform),
            ...catalog.flatMap((m) => m.platforms),
            ...games.map((g) => g.current.platform),
        ]),
    ];
    const inPlatform = (p: string) => platform === 'all' || platform === p;
    const used = (g: LibraryGame) =>
        Math.max(...g.editions.map((e) => Math.max(e.lastUsed, prefs.recent[e.key] || 0)));
    const starred = (g: LibraryGame) => g.editions.some((e) => prefs.stars.includes(e.key));
    const items = games.filter(
        (g) =>
            inPlatform(g.current.platform) &&
            gameMatches(g, query) &&
            (filter === 'star'
                ? starred(g)
                : filter === 'saved'
                  ? g.editions.some((e) => e.backups.length > 0)
                  : filter === 'edit'
                    ? g.editions.some(hasEditor)
                    : filter === 'recent'
                      ? used(g) > 0
                      : true),
    );
    if (filter === 'recent') items.sort((a, b) => used(b) - used(a));
    const focus = items.find((g) => g.editions.some((e) => e.key === selected));
    const current = focus || (grid ? undefined : items[0]);
    const tools = catalog.filter(
        (m) =>
            (platform === 'all' || m.platforms.includes(platform) || (platform === 'pc' && m.pcEditorTitle)) &&
            (store || !m.titleIds?.length) &&
            [m.name, m.id, m.language, ...(m.authors || []).map((a) => a.name)]
                .join(' ')
                .toLowerCase()
                .includes(query.toLowerCase().trim()),
    );
    const toolView = store ? managed : filter === 'tools';
    const reset = () => {
        setQuery('');
        setFilter('all');
        onPlatformChange('all');
    };
    const viewGame = (key: string) => {
        library.touch(key);
        onSelectGame(key);
    };
    const toolSection = (
        <div className="gl-standalone">
            <div className="gl-heading">
                <h3>{store ? uiText("已安装模块") : uiText("独立工具")}</h3>
                <small>{tools.filter((m) => m.compatible).length} {uiText("个可用")}</small>
            </div>
            {tools.length ? (
                <ToolList tools={tools} actions={props} />
            ) : (
                <div className="gl-hint">{uiText("没有符合条件的模块")}</div>
            )}
        </div>
    );
    const platformSelect = (
        <Select className="gl-select" label={uiText("平台筛选")} value={platform} onChange={onPlatformChange}
            options={[
                {value: 'all', label: uiText("全部平台")},
                ...platforms.map(p => ({value: p, label: platformShortLabel(p)})),
            ]}/>
    );
    const search = (
        <label className="gl-search">
            <Icon name="search" size={15} />
            <input
                type="search"
                value={query}
                aria-label={toolView ? uiText("搜索模块") : uiText("搜索游戏")}
                placeholder={toolView ? uiText("搜索模块、作者") : uiText("搜索游戏或 ID")}
                onChange={(e) => setQuery(e.target.value)}
            />
        </label>
    );
    const refresh = (
        <button
            type="button"
            className="btn sm"
            disabled={loading || !bridged}
            title={uiText("刷新")}
            aria-label={uiText("刷新")}
            onClick={() => {
                library.refresh();
                onRefresh();
            }}
        >
            <Icon name="refresh" size={15} />
        </button>
    );
    if (store)
        return (
            <div className="studio-page gl-store">
                <div className="gl-heading">
                    <h2>{uiText("模块商店")}</h2>
                    <button className="btn sm" onClick={onOpenDocs}>
                        <Icon name="code" size={15} />
                        {uiText("开发者指南")}</button>
                </div>
                <div className="gl-toolbar">
                    <div className="gl-segments">
                        <button aria-pressed={!managed} onClick={() => setManaged(false)}>
                            {uiText("发现与下载")}</button>
                        <button aria-pressed={managed} onClick={() => setManaged(true)}>
                            {uiText("已安装 ·")} {catalog.length}
                        </button>
                    </div>
                    {platformSelect}
                    {managed && search}
                    {managed && refresh}
                </div>
                {catalogError && (
                    <div className="gl-error" role="alert">
                        {catalogError}
                    </div>
                )}
                {managed ? (
                    toolSection
                ) : (
                    <ModuleStorePanel bridged={bridged} platform={platform} titleId={selected} moduleId={props.storeModule} clearModule={props.onClearStoreModule} />
                )}
            </div>
        );
    return (
        <div className="gl-library">
            <div className="gl-toolbar">
                <div className="gl-segments gl-main-tabs">
                    {filters().map(([id, label]) => (
                        <button
                            key={id}
                            type="button"
                            aria-pressed={filter === id}
                            onClick={() => {
                                setFilter(id);
                                setQuery('');
                                if (grid) onSelectGame('');
                            }}
                        >
                            {id === 'star' && <Icon name="star" size={14} />}
                            {label}
                            {id === 'all' && <span>{games.length}</span>}
                        </button>
                    ))}
                </div>
                <div className="gl-toolbar-end">
                    {platformSelect}
                    {!toolView && (
                        <div className="gl-segments" role="group" aria-label={uiText("显示方式")}>
                            {(['list', 'grid'] as const).map((mode) => (
                                <button
                                    type="button"
                                    key={mode}
                                    aria-label={mode === 'list' ? uiText("列表视图") : uiText("封面视图")}
                                    title={mode === 'list' ? uiText("列表视图") : uiText("封面视图")}
                                    aria-pressed={prefs.mode === mode}
                                    onClick={() => {
                                        library.switchMode(mode);
                                        if (mode === 'grid') onSelectGame('');
                                    }}
                                >
                                    <Icon name={mode} size={16} />
                                </button>
                            ))}
                        </div>
                    )}
                    {refresh}
                    {pcSavesEnabled && platform === 'pc' && (items.length > 0 || query || filter !== 'all') && <button type="button" className="btn sm" onClick={props.onPC}>
                        <Icon name="monitor" size={15}/>{uiText("PC 存档")}</button>}
                    <button type="button" className="btn sm primary" onClick={() => setAdd(true)}>
                        <Icon name="plus" size={15} />
                        {uiText("添加游戏")}</button>
                </div>
            </div>
            {catalogError && (
                <div className="gl-error" role="alert">
                    {catalogError}
                </div>
            )}
            {library.offline && (
                <div className="gl-offline" role="status">
                    {uiText("游戏目录暂时不可用，正在显示本地数据。")}</div>
            )}
            {add && (
                <AddGame
                    library={library}
                    platforms={platforms}
                    onClose={() => setAdd(false)}
                    onAdd={(item) => {
                        setAdd(false);
                        library.add(item);
                        setFilter('all');
                        setQuery('');
                        onSelectGame(editionKey(item.platform, item.titleId));
                    }}
                />
            )}
            {toolView ? (
                <div className="gl-full">
                    {search}
                    {toolSection}
                </div>
            ) : (
                <div className={'gl-body' + (grid ? ' is-grid' : '')} key={prefs.mode}>
                    {(!grid || !current) && (
                        <section className="gl-browser" aria-label={uiText("我的游戏")}>
                            <div className="gl-listhead">
                                {search}
                                <small>{items.length} {uiText("款")}</small>
                            </div>
                            <div className="gl-scroll">
                                {items.map((g, index) => {
                                    const row = g.current;
                                    const total = g.editions.reduce(
                                        (count, e) => count + e.backups.length,
                                        0,
                                    );
                                    return (
                                        <button
                                            key={g.id}
                                            type="button"
                                            className="gl-item"
                                            data-game-menu
                                            onContextMenu={(e) =>
                                                gameMenu(
                                                    e,
                                                    () => viewGame(row.key),
                                                    () => library.favorite(row),
                                                    prefs.stars.includes(row.key),
                                                )
                                            }
                                            aria-current={g.id === current?.id ? 'true' : undefined}
                                            style={{animationDelay: Math.min(index, 8) * 22 + 'ms'}}
                                            title={row.name + ' · ' + row.titleId}
                                            onClick={() => viewGame(row.key)}
                                        >
                                            <LibraryArtwork game={row} />
                                            <span className="gl-copy">
                                                <strong>{row.name}</strong>
                                                <small>
                                                    {platformShortLabel(row.platform)} ·{' '}
                                                    {total
                                                        ? total + uiText(" 份备份")
                                                        : row.onDevice
                                                          ? uiText("主机存档")
                                                          : uiText("暂无备份")}
                                                    {g.editions.length > 1
                                                        ? ' · ' + g.editions.length + uiText(" 个版本")
                                                        : ''}
                                                </small>
                                            </span>
                                            {starred(g) && (
                                                <i className="gl-favorite">
                                                    <Icon name="star" size={14} />
                                                </i>
                                            )}
                                        </button>
                                    );
                                })}
                                {!items.length && (
                                    <div className="gl-none">
                                        {!games.length ? uiText("游戏库为空") : uiText("未找到游戏")}
                                        {(games.length > 0 || query || platform !== 'all') && (
                                            <button className="gl-link" onClick={reset}>
                                                {uiText("清除筛选")}</button>
                                        )}
                                    </div>
                                )}
                            </div>
                        </section>
                    )}
                    {current ? (
                        <GameDetails
                            key={current.id}
                            game={current}
                            selected={selected}
                            actions={props}
                            back={grid ? () => onSelectGame('') : undefined}
                        />
                    ) : (
                        !items.length && (
                            <section className="gl-empty">
                                {pcSavesEnabled && platform === 'pc' && !query && filter === 'all' ? (
                                    <>
                                        <div className="gl-welcome">
                                            <Icon name="monitor" size={36}/>
                                            <h2>GTA VI</h2>
                                            <p>{uiText("本地存档备份、替换与模块副本")}</p>
                                            <button className="btn primary" onClick={props.onPC}>{uiText("PC 存档")}</button>
                                        </div>
                                        {tools.length > 0 && toolSection}
                                    </>
                                ) : games.length === 0 && !query && filter === 'all' ? (
                                    <>
                                        <div className="gl-welcome">
                                            <Icon name="gamepad" size={40} />
                                            <h2>{loading ? uiText("正在读取游戏…") : uiText("添加第一款游戏")}</h2>
                                            <p>{uiText("读取 PS5 存档或手动添加游戏。没有编辑器也能管理备份。")}</p>
                                            <button className="btn primary" onClick={onOpenDevices}>
                                                <Icon name="download" size={16} />{uiText("从 PS5 下载")}</button>
                                        </div>
                                        {tools.length > 0 && toolSection}
                                    </>
                                ) : (
                                    <div className="gl-welcome">
                                        <Icon name="search" size={30} />
                                        <h3>{uiText("没有符合条件的游戏")}</h3>
                                        <button className="gl-link" onClick={reset}>
                                            {uiText("查看全部游戏")}</button>
                                    </div>
                                )}
                            </section>
                        )
                    )}
                </div>
            )}
        </div>
    );
}

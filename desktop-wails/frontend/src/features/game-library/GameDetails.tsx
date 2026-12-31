import {pcSavesEnabled} from '../../lib/platform';
import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {History} from '../desktop/History';
import {useState} from 'react';
import {Icon} from '../../components/Icon';
import {SaveCommunity, type SaveFlow} from '../../pages/SaveCommunity';
import type {PS5Backup} from '../../types';
import {formatDateTime, prettySize} from '../../lib/format';
import {platformShortLabel} from '../../game-modules';
import {defaultEditor, editionKey, readable, type LibraryGame} from './games';
import {ToolList, type ToolActions} from './ToolList';
import type {GameLibrary} from './useGameLibrary';
import {LibraryArtwork} from './LibraryArtwork';

export type GameActions = ToolActions & {
    onPC: () => void;
    library: GameLibrary;
    onOpenBackup: (backup: PS5Backup) => void;
    onOpenDevices: () => void;
    onSaveFlow: (flow: SaveFlow) => void;
    onStore: (titleId?: string) => void;
    onSelectGame: (key: string) => void;
    revision: number;
    onRefresh?: () => void;
    busyOpen: boolean;
};

export function GameDetails({
    game,
    actions,
    selected,
    back,
}: {
    game: LibraryGame;
    actions: GameActions;
    selected?: string;
    back?: () => void;
}) {
    const [history, showHistory] = useState<PS5Backup>();
    const [tab, changeTab] = useState('overview');
    const {library, bridged, onOpenDevices, onOpenBackup, onSaveFlow} = actions;
    const {prefs} = library;
    const row = game.editions.find((r) => r.key === selected) || game.current;
    const {backups, modules, platform, titleId} = row;
    const active = defaultEditor(row, prefs.defaults[row.key]);
    const star = prefs.stars.includes(row.key);
    const pinned = prefs.added.some((p) => editionKey(p.platform, p.titleId) === row.key);
    const ps5 = platform === 'ps5';
    const pc = pcSavesEnabled && platform === 'pc' && /^(GTA6|GTAVI)$/i.test(titleId);
    const first = backups.find(readable);
    const tabs = [
        ['overview', uiText("概览")],
        ['saves', uiText("我的存档")],
        ['tools', uiText("编辑器与工具")],
        ...(ps5 || pc ? [['community', uiText("社区存档")]] : []),
    ];
    function launch() {
        if (!active) return;
        library.touch(row.key);
        if (active.kind === 'builtin') actions.onOpenWorkspace(active.id);
        else actions.onLaunchExternalModule(active.id, titleId);
    }
    return (
        <section className="gl-detail" key={row.key} aria-label={row.name + uiText(" 游戏详情")}>
            {history && (
                <History
                    backup={history}
                    close={() => showHistory(undefined)}
                    refresh={() => actions.onRefresh?.()}
                />
            )}
            <div className="gl-hero">
                <LibraryArtwork game={row} banner />
                <div className="gl-hero-top">
                    {back && (
                        <button onClick={back}>
                            <Icon name="arrow-left" size={16} />
                            {uiText("全部游戏")}</button>
                    )}
                    <span>{platformShortLabel(platform)}</span>
                    {game.editions.length > 1 ? (
                        <Select label={uiText("选择地区版本")} value={row.key}
                            onChange={key => { changeTab('overview'); actions.onSelectGame(key); }}
                            options={game.editions.map(item => ({
                                value: item.key, label: [item.titleId, item.region].filter(Boolean).join(' '),
                            }))}/>
                    ) : (
                        <code>
                            {titleId} {row.region}
                        </code>
                    )}
                    <button
                        className="gl-star"
                        type="button"
                        aria-label={star ? uiText("取消收藏") : uiText("收藏游戏")}
                        title={star ? uiText("取消收藏") : uiText("收藏游戏")}
                        aria-pressed={star}
                        onClick={() => library.favorite(row)}
                    >
                        <Icon name="star" size={18} />
                    </button>
                </div>
                <h1 title={row.name}>{row.name}</h1>
                <div className="gl-meta">
                    {backups.length} {uiText("份备份")}<span>·</span>
                    {modules.filter((m) => m.compatible).length} {uiText("个可用模块")} {row.onDevice && (
                        <>
                            <span>·</span>{uiText("主机已识别")}</>
                    )}
                </div>
                <div className="gl-hero-actions">
                    {pc && <button className="btn primary" onClick={actions.onPC}>
                        <Icon name="monitor" size={16}/>{uiText("PC 存档")}</button>}
                    {active &&
                    (first ||
                        active.running ||
                        !ps5 ||
                        active.workspaceMode === 'none' ||
                        active.workspaceMode === 'optional') ? (
                        <button
                            className="btn primary"
                            title={active.name}
                            onClick={launch}
                            disabled={!bridged || active.status === 'starting' || actions.busyOpen}
                        >
                            <Icon name="pencil" size={16} />
                            {active.running
                                ? active.workspaceId
                                    ? uiText("选择存档编辑")
                                    : uiText("返回编辑器")
                                : first && active.workspaceMode !== 'none'
                                  ? uiText("选择存档编辑")
                                  : uiText("启动编辑器")}
                        </button>
                    ) : first ? (
                        <button
                            className="btn primary"
                            disabled={!bridged || actions.busyOpen}
                            onClick={() => {
                                library.touch(row.key);
                                onOpenBackup(first);
                            }}
                        >
                            <Icon name="folder-open" size={16} />
                            {uiText("打开最近备份")}</button>
                    ) : null}
                    {ps5 && (
                        <button
                            className={'btn ' + (!first && !active?.running ? 'primary' : '')}
                            onClick={onOpenDevices}
                        >
                            <Icon name="download" size={16} />{uiText("从 PS5 下载")}</button>
                    )}
                    {!active && (
                        <button className="btn" onClick={() => actions.onStore(row.key)}>
                            <Icon name="box" size={16} />
                            {uiText("查找编辑器")}</button>
                    )}
                </div>
            </div>
            <div className="gl-tabs" role="group" aria-label={uiText("游戏详情视图")}>
                {tabs.map(([id, title]) => (
                    <button key={id} aria-pressed={id === tab} onClick={() => changeTab(id)}>
                        {title}
                    </button>
                ))}
            </div>
            <div key={tab} className="gl-tab-body">
                {tab === 'overview' && row.description && <p className="gl-blurb">{row.description}</p>}
                {(tab === 'overview' || tab === 'saves') && (
                    <section>
                        <div className="gl-heading">
                            <h3>{tab === 'overview' ? uiText("最近备份") : uiText("我的存档")}</h3>
                            {tab === 'overview' && backups.length > 3 && (
                                <button className="gl-link" onClick={() => changeTab('saves')}>
                                    {uiText("查看全部")} {backups.length} {uiText("份")}<Icon name="chevron-right" size={14} />
                                </button>
                            )}
                        </div>
                        {backups.length > 0 ? (
                            <div className="gl-saves">
                                {(tab === 'overview' ? backups.slice(0, 3) : backups).map((b, i) => (
                                    <div
                                        data-quick-menu
                                        className="gl-backup"
                                        key={b.id || b.downloadDir || i}
                                    >
                                        <span className="gl-tool-icon">
                                            <Icon name="folder" size={20} />
                                        </span>
                                        <div className="gl-copy">
                                            <strong>
                                                {formatDateTime(b.createdAt)}
                                                {b.hasWorkspace && (
                                                    <em>
                                                        {b.timestamp?.includes('-copy-')
                                                            ? uiText("恢复副本")
                                                            : uiText("有副本")}
                                                    </em>
                                                )}
                                            </strong>
                                            <small>
                                                {[
                                                    b.ownerName || b.owner,
                                                    b.hostName,
                                                    b.slotCount ? b.slotCount + uiText(" 个槽位") : '',
                                                    b.slots?.map(slot => slot.progress).filter(Boolean).slice(0, 2).join('、'),
                                                    prettySize(b.size),
                                                ]
                                                    .filter(Boolean)
                                                    .join(' · ')}
                                            </small>
                                            {!readable(b) && <small>{uiText("仅有原始备份，请重新下载导入")}</small>}
                                        </div>
                                        {readable(b) && (
                                            <div className="gl-tool-buttons">
                                                <button
                                                    className="gl-link"
                                                    disabled={!bridged || actions.busyOpen}
                                                    onClick={() => showHistory(b)}
                                                >
                                                    {uiText("版本历史")}</button>
                                                <button
                                                    className="gl-link"
                                                    disabled={!bridged || actions.busyOpen}
                                                    onClick={() =>
                                                        onSaveFlow({
                                                            mode: 'local',
                                                            path: b.workspacePath || b.downloadDir,
                                                            intent: 'use',
                                                        })
                                                    }
                                                >
                                                    {uiText("导入使用")}</button>
                                                <button
                                                    className="gl-link"
                                                    disabled={!bridged || actions.busyOpen}
                                                    onClick={() =>
                                                        onSaveFlow({
                                                            mode: 'local',
                                                            path: b.workspacePath || b.downloadDir,
                                                            intent: 'ps5',
                                                        })
                                                    }
                                                >
                                                    {uiText("导入到自己的 PS5")}</button>
                                                <button
                                                    className="btn sm"
                                                    disabled={!bridged || actions.busyOpen}
                                                    onClick={() => {
                                                        library.touch(row.key);
                                                        onOpenBackup(b);
                                                    }}
                                                >
                                                    {b.hasWorkspace ? uiText("继续处理") : uiText("打开")}
                                                    <Icon name="chevron-right" size={14} />
                                                </button>
                                            </div>
                                        )}
                                    </div>
                                ))}
                            </div>
                        ) : pc ? (
                            <div className="gl-hint">
                                <button className="gl-link" onClick={actions.onPC}>{uiText("查看 PC 槽位和备份")}</button>
                            </div>
                        ) : (
                            <div className="gl-hint">
                                <Icon name="folder-open" size={20} />
                                {ps5
                                    ? uiText("暂无备份。从 PS5 下载后可打开副本或替换文件。")
                                    : uiText("当前平台尚未接入设备备份，可使用已安装的独立工具。")}
                            </div>
                        )}
                    </section>
                )}
                {(tab === 'overview' || tab === 'tools') && (
                    <section>
                        <div className="gl-heading">
                            <h3>{uiText("编辑器与工具")}</h3>
                            <button className="gl-link" onClick={() => actions.onStore(row.key)}>
                                {uiText("模块商店")}<Icon name="chevron-right" size={14} />
                            </button>
                        </div>
                        {modules.length ? (
                            <ToolList
                                tools={modules}
                                actions={actions}
                                titleId={titleId}
                                preferred={active?.id}
                                choose={(id) => library.setDefault(row.key, id)}
                            />
                        ) : (
                            <div className="gl-hint">
                                <Icon name="box" size={20} />
                                {ps5
                                    ? uiText("尚未安装匹配的编辑器。仍可管理备份、替换文件或传回主机。")
                                    : uiText("尚未安装匹配的模块。")}
                            </div>
                        )}
                    </section>
                )}
                {tab === 'community' && (ps5 || pc) && (
                    <SaveCommunity
                        titleId={titleId}
                        bridged={bridged}
                        open={onSaveFlow}
                        revision={actions.revision}
                    />
                )}
                {tab === 'overview' && pinned && (
                    <button
                        type="button"
                        className="gl-link gl-unpin"
                        onClick={() => library.remove(row.key)}
                    >
                        {uiText("移除手动添加与收藏记录（保留存档和模块）")}</button>
                )}
            </div>
        </section>
    );
}

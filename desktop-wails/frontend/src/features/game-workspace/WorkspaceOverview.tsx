import {uiText} from '../../i18n';
import type {OpenResult, PS5Backup} from '../../types';
import type {RecentSave} from '../../hooks/useRecentSaves';
import {moduleFormats, type ModuleDef} from '../../game-modules';
import {ContentArtwork} from '../../components/ContentArtwork';
import type {WorkspaceTab} from '../../lib/routes';
import {fileLeaf, formatDateTime, prettySize, relativeTime} from '../../lib/format';
import {Icon, sectionIcon, type IconName} from '../../components/Icon';

function shortDateTime(timestamp: number): string {
    if (!timestamp) return formatDateTime(timestamp);
    const date = new Date(timestamp);
    if (Number.isNaN(date.getTime())) return formatDateTime(timestamp);
    const pad = (value: number) => String(value).padStart(2, '0');
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

const statItems: Array<{key: 'backups' | 'recent' | 'categories' | 'slots'; label: string; icon: IconName}> = [
    {key: 'backups', get label() { return uiText("本机备份"); }, icon: 'folder'},
    {key: 'recent', get label() { return uiText("最近打开"); }, icon: 'clock'},
    {key: 'categories', get label() { return uiText("编辑分类"); }, icon: 'grid'},
    {key: 'slots', get label() { return uiText("存档槽"); }, icon: 'layers'},
];

/**
 * v0.4 compact workspace overview: 4-up stat strip, 3-column cards
 * (backups / recent / tools) and the full-width category strip.
 */
export function WorkspaceOverview({
    module,
    opened,
    recent,
    backups,
    backupsLoading,
    backupsError,
    canOpen,
    busyOpen,
    exporting,
    onOpen,
    onOpenRecent,
    onOpenBackup,
    onContinue,
    onOpenSection,
    onExport,
    onTabChange,
    onOpenDocs,
}: {
    module: ModuleDef;
    opened: OpenResult | null;
    recent: RecentSave[];
    backups: PS5Backup[];
    backupsLoading: boolean;
    backupsError: string;
    canOpen: boolean;
    busyOpen: boolean;
    exporting: boolean;
    onOpen: () => void;
    onOpenRecent: (entry: RecentSave) => void;
    onOpenBackup: (backup: PS5Backup) => void;
    onContinue: () => void;
    onOpenSection: (sectionId: string) => void;
    onExport: () => void;
    onTabChange: (tab: WorkspaceTab) => void;
    onOpenDocs: () => void;
}) {
    const groups = opened?.groups || [];
    const sections = opened?.sections || [];
    const formats = moduleFormats(module);
    const categories = opened ? sections.length : module.categoryCount;
    const backupRows = backups.slice(0, 3);
    const baseChips = groups.length > 0
        ? groups.slice(0, 8).map((group) => ({
            id: group.id,
            label: group.zh,
            count: group.sections.length,
            target: group.sections[0],
        }))
        : sections.slice(0, 8).map((section) => ({
            id: section.id,
            label: section.zh,
            count: undefined as number | undefined,
            target: section.id,
        }));
    const values = {
        backups: backups.length,
        recent: recent.length,
        categories,
        slots: opened ? opened.slots.length : 0,
    };

    return (
        <>
            <div className="ws-stats" aria-label={uiText("工作区统计")}>
                {statItems.map((item) => (
                    <div className="studio-card ws-stat" key={item.key}>
                        <span className="ws-stat-icon" aria-hidden="true">
                            <Icon name={item.icon} size={16}/>
                        </span>
                        <div>
                            <strong>{values[item.key]}</strong>
                            <span>{item.label}</span>
                        </div>
                    </div>
                ))}
            </div>

            <div className="ws-grid">
                <section className="studio-card ws-card ws-backup-card">
                    <div className="studio-section-head">
                        <h2>{uiText("下载的存档备份")}</h2>
                        <button type="button" className="studio-text-link" onClick={() => onTabChange('saves')}>
                            {uiText("全部存档")}<Icon name="arrow-right" size={14}/>
                        </button>
                    </div>
                    <p className="ws-card-hint">{uiText("每次下载是一个完整备份，打开后载入全部槽位。")}</p>
                    {backupsError ? (
                        <div className="studio-empty-inline ws-empty is-compact">
                            <p>{uiText("读取备份失败")}</p>
                            <span>{backupsError}</span>
                        </div>
                    ) : backupsLoading && backups.length === 0 ? (
                        <div className="ws-skeleton" aria-label={uiText("正在读取备份")}>
                            <span/><span/><span/>
                        </div>
                    ) : backupRows.length === 0 ? (
                        <div className="studio-empty-inline ws-empty is-compact">
                            <span className="studio-state-icon"><Icon name="inbox" size={19}/></span>
                            <p>{uiText("还没有下载的存档备份")}</p>
                            <span>{uiText("在设备页配对 PS5 并下载后，备份会出现在这里。")}</span>
                        </div>
                    ) : (
                        <div className="ws-backup-list">
                            {backupRows.map((backup) => {
                                const slotCount = backup.slotCount || backup.slots.length;
                                const meta = [
                                    slotCount > 0 ? `${slotCount}${uiText(" 个存档槽")}` : `${backup.images}${uiText(" 个镜像文件")}`,
                                    backup.size > 0 ? prettySize(backup.size) : '',
                                ].filter(Boolean).join(' · ');
                                return (
                                    <button
                                        type="button"
                                        key={backup.id}
                                        className="ws-backup-row"
                                        title={backup.hasImported ? (backup.importedPath || backup.downloadDir) : uiText("尚未生成可编辑导入包")}
                                        disabled={!canOpen || !backup.hasImported}
                                        onClick={() => onOpenBackup(backup)}
                                    >
                                        <ContentArtwork className="ws-thumb" src={module.cover} moduleId={module.id}/>
                                        <span className="ws-row-copy">
                                            <strong>{backup.titleName || module.name}</strong>
                                            <small>{meta}</small>
                                        </span>
                                        <span className="ws-row-time">{shortDateTime(backup.createdAt)}</span>
                                        <Icon name="chevron-right" size={14}/>
                                    </button>
                                );
                            })}
                        </div>
                    )}
                    <button
                        type="button"
                        className="ws-card-foot-link"
                        onClick={() => onTabChange('saves')}
                    >
                        {backups.length > 0 ? `${uiText("打开存档库查看全部 ")}${backups.length}${uiText(" 个备份")}` : uiText("打开存档页")}
                        <Icon name="arrow-right" size={13}/>
                    </button>
                </section>

                <section className="studio-card ws-card ws-recent-card">
                    <div className="studio-section-head">
                        <h2>{uiText("最近打开")}</h2>
                        <button type="button" className="studio-text-link" onClick={() => onTabChange('saves')}>
                            {uiText("全部存档")}<Icon name="arrow-right" size={14}/>
                        </button>
                    </div>
                    {recent.length === 0 ? (
                        <div className="studio-empty-inline ws-empty">
                            <span className="studio-state-icon"><Icon name="inbox" size={20}/></span>
                            <p>{uiText("还没有存档记录")}</p>
                            <span>{uiText("打开一个")} {module.shortName} {uiText("存档后，最近记录会出现在这里。")}</span>
                            <button type="button" className="btn primary sm" disabled={!canOpen} onClick={onOpen}>
                                {uiText("打开存档")}</button>
                        </div>
                    ) : (
                        <div className="ws-recent-list">
                            {recent.slice(0, 4).map((entry) => (
                                <button
                                    type="button"
                                    key={entry.path}
                                    className="ws-recent-row"
                                    disabled={!canOpen}
                                    title={entry.path}
                                    onClick={() => onOpenRecent(entry)}
                                >
                                    <ContentArtwork className="ws-thumb" src={module.cover} moduleId={module.id}/>
                                    <span className="ws-row-copy">
                                        <strong>{entry.primaryLabel || entry.name}</strong>
                                        <small>{[fileLeaf(entry.path), `${entry.slotCount}${uiText(" 个存档槽")}`].join(' · ')}</small>
                                    </span>
                                    <span className="ws-row-time">{relativeTime(entry.openedAt)}</span>
                                    <Icon name="chevron-right" size={14}/>
                                </button>
                            ))}
                        </div>
                    )}
                </section>

                <section className="studio-card ws-card ws-tools-card">
                    <div className="studio-section-head">
                        <h2>{uiText("工作区快捷操作")}</h2>
                    </div>
                    <div className="ws-actions-list">
                        <button type="button" className="ws-action-row" disabled={!canOpen} onClick={onOpen}>
                            <span className="ws-action-icon"><Icon name="folder-open" size={15}/></span>
                            <span>
                                <strong>{busyOpen ? uiText("正在读取…") : uiText("打开存档")}</strong>
                                <small>{formats ? `${uiText("支持 ")}${formats}` : uiText("支持常见存档文件")}</small>
                            </span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button type="button" className="ws-action-row" disabled={!opened} onClick={onContinue}>
                            <span className="ws-action-icon"><Icon name="pencil" size={15}/></span>
                            <span>
                                <strong>{uiText("继续编辑")}</strong>
                                <small>{uiText("返回当前槽位编辑器")}</small>
                            </span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button type="button" className="ws-action-row" onClick={() => onTabChange('sections')}>
                            <span className="ws-action-icon"><Icon name="grid" size={15}/></span>
                            <span>
                                <strong>{uiText("编辑分类")}</strong>
                                <small>{uiText("浏览全部分类与分组")}</small>
                            </span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button
                            type="button"
                            className="ws-action-row"
                            disabled={!opened || exporting}
                            onClick={onExport}
                        >
                            <span className="ws-action-icon"><Icon name="download" size={15}/></span>
                            <span>
                                <strong>{exporting ? uiText("导出中…") : uiText("导出当前槽位")}</strong>
                                <small>{uiText("写出编辑后的文件")}</small>
                            </span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                    </div>
                    <button
                        type="button"
                        className="ws-tools-note"
                        onClick={onOpenDocs}
                    >
                        {uiText("安装与接入指南 · 查看模块安装与工作区操作说明")}</button>
                </section>
            </div>

            <section className="studio-card ws-cat-card">
                <div className="ws-cat-head">
                    <div className="ws-cat-title">
                        <h2>{uiText("编辑分类")}</h2>
                        <span className="studio-pill">{categories} {uiText("个分类")}</span>
                    </div>
                    <span className="ws-cat-hint">{uiText("进入编辑器后可按分类搜索、编辑并统一保存；当前显示常用分组。")}</span>
                    <button
                        type="button"
                        className="studio-text-link"
                        disabled={!opened}
                        onClick={() => onOpenSection(opened?.sections[0]?.id || sections[0]?.id || 'home')}
                    >
                        {uiText("打开编辑器")}<Icon name="arrow-right" size={14}/>
                    </button>
                </div>
                {opened && baseChips.length > 0 ? (
                    <div className="ws-cat-chips">
                        {baseChips.map((chip) => (
                            <button
                                type="button"
                                key={chip.id}
                                className="ws-cat-chip"
                                disabled={!chip.target}
                                onClick={() => chip.target && onOpenSection(chip.target)}
                            >
                                {groups.length === 0 && (
                                    <Icon name={sectionIcon(sections.find((item) => item.id === chip.id)?.icon || 'home')} size={14}/>
                                )}
                                <span>{chip.label}</span>
                                {chip.count !== undefined && <em>{chip.count}</em>}
                            </button>
                        ))}
                        <button
                            type="button"
                            className="ws-cat-more"
                            onClick={() => onTabChange('sections')}
                        >
                            {uiText("查看全部")} {categories} {uiText("个")}<Icon name="arrow-right" size={13}/>
                        </button>
                    </div>
                ) : (
                    <div className="ws-cat-locked">
                        <Icon name="layers" size={18}/>
                        <span>{uiText("打开存档后显示")} {module.categoryCount} {uiText("个编辑分类")}</span>
                        <button type="button" className="btn primary sm" disabled={!canOpen} onClick={onOpen}>
                            {uiText("打开存档")}</button>
                    </div>
                )}
            </section>
        </>
    );
}

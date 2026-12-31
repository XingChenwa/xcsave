import {uiText} from '../i18n';
import type {OpenResult, PS5Backup, SlotDef} from '../types';
import type {RecentSave} from '../hooks/useRecentSaves';
import {usePS5Backups} from '../hooks/usePS5Backups';
import {ContentArtwork} from '../components/ContentArtwork';
import {WORKSPACE_TABS, type WorkspaceTab} from '../lib/routes';
import {moduleFormats, type ModuleDef} from '../game-modules';
import {prettySize, relativeTime} from '../lib/format';
import {slotDisplayNameForModule, slotProgressText, slotRawName} from '../lib/slots';
import {Icon, sectionIcon} from '../components/Icon';
import {PS5BackupList} from '../components/PS5BackupList';
import {WorkspaceOverview} from '../features/game-workspace/WorkspaceOverview';
import '../features/game-workspace/workspace.css';

export function GameWorkspacePage({
    module,
    tab,
    onTabChange,
    opened,
    activeSlot,
    recent,
    bridged,
    busyOpen,
    exporting,
    pendingCount,
    onOpen,
    onOpenRecent,
    onOpenBackup,
    onContinue,
    onOpenSection,
    onExport,
    onOpenLibrary,
    onOpenDocs,
}: {
    module: ModuleDef;
    tab: WorkspaceTab;
    onTabChange: (tab: WorkspaceTab) => void;
    opened: OpenResult | null;
    activeSlot?: SlotDef;
    recent: RecentSave[];
    bridged: boolean;
    busyOpen: boolean;
    exporting: boolean;
    pendingCount: number;
    onOpen: () => void;
    onOpenRecent: (entry: RecentSave) => void;
    onOpenBackup: (backup: PS5Backup) => void;
    onContinue: () => void;
    onOpenSection: (sectionId: string) => void;
    onExport: () => void;
    onOpenLibrary: () => void;
    onOpenDocs: () => void;
}) {
    const canOpen = bridged && !busyOpen;
    const formats = moduleFormats(module);
    const sections = opened?.sections || [];
    const groups = opened?.groups || [];
    const openedRecent = opened ? recent.find((entry) => entry.path === opened.path) : undefined;
    const {
        backups,
        settings: backupSettings,
        loading: backupsLoading,
        error: backupsError,
        refresh: refreshBackups,
    } = usePS5Backups();

    return (
        <div className="studio-page workspace-page">
            <header className="ws-header">
                <div className="ws-header-copy">
                    <div className="ws-title-row">
                        <ContentArtwork className="ws-logo" src={module.cover} moduleId={module.id} kind="editor"/>
                        <h1>{module.name}</h1>
                        <span className={`studio-pill ws-status-pill${opened ? ' is-blue' : ''}`}>
                            {opened ? `${uiText("已载入 ")}${opened.slots.length}${uiText(" 个槽位")}` : uiText("等待打开存档")}
                        </span>
                    </div>
                    <p className="ws-sub">
                        {module.subtitle}
                        {opened
                            ? ` · ${openedRecent ? `${relativeTime(openedRecent.openedAt)}${uiText("打开")}` : uiText("当前会话")}`
                            : uiText(" · 先打开存档开始编辑")}
                    </p>
                </div>
                <div className="ws-header-actions">
                    {opened ? (
                        <button type="button" className="btn" onClick={onContinue}>
                            <Icon name="pencil" size={15}/>
                            {uiText("继续编辑")}</button>
                    ) : (
                        <button type="button" className="btn" disabled title={uiText("导入存档将在后续版本启用")}>
                            <Icon name="upload" size={15}/>
                            {uiText("导入存档")}</button>
                    )}
                    <button type="button" className="btn primary" disabled={!canOpen} onClick={onOpen}>
                        <Icon name="folder-open" size={16}/>
                        {busyOpen ? uiText("正在读取…") : uiText("打开存档")}
                    </button>
                </div>
            </header>

            <div className="ws-tabs-row">
                <div className="ws-tabs" role="tablist" aria-label={`${module.shortName}${uiText(" 工作区")}`}>
                    {WORKSPACE_TABS.map((item) => (
                        <button
                            type="button"
                            role="tab"
                            key={item.id}
                            aria-selected={tab === item.id}
                            className={tab === item.id ? 'is-active' : ''}
                            onClick={() => onTabChange(item.id)}
                        >
                            {item.label}
                        </button>
                    ))}
                </div>
                <span className="ws-tabs-hint">
                    {uiText("修改保存在内存工作副本 ·")} {pendingCount} {uiText("个未保存更改")}</span>
            </div>

            {tab === 'overview' && (
                <WorkspaceOverview
                    module={module}
                    opened={opened}
                    recent={recent}
                    backups={backups}
                    backupsLoading={backupsLoading}
                    backupsError={backupsError}
                    canOpen={canOpen}
                    busyOpen={busyOpen}
                    exporting={exporting}
                    onOpen={onOpen}
                    onOpenRecent={onOpenRecent}
                    onOpenBackup={onOpenBackup}
                    onContinue={onContinue}
                    onOpenSection={onOpenSection}
                    onExport={onExport}
                    onTabChange={onTabChange}
                    onOpenDocs={onOpenDocs}
                />
            )}

            {tab === 'saves' && (
                <>
                    <section className="studio-card workspace-tab-card workspace-backup-card">
                        <div className="studio-section-head">
                            <h2>{uiText("下载的存档备份")}</h2>
                            <div className="workspace-backup-head">
                                <span className="studio-pill">{backups.length} {uiText("个备份")}</span>
                                <button
                                    type="button"
                                    className="studio-text-link"
                                    disabled={backupsLoading}
                                    onClick={() => void refreshBackups()}
                                >
                                    <Icon name="refresh" size={14}/>
                                    {backupsLoading ? uiText("正在刷新…") : uiText("刷新")}
                                </button>
                            </div>
                        </div>
                        <p className="workspace-backup-hint">
                            {uiText("每次下载是一个完整备份；下方列出备份中的全部槽位，打开后会载入包含所有槽位的导入包。")} {backupSettings && (
                                <span title={backupSettings.backupRoot}>{uiText("存档目录：")} {backupSettings.backupRoot}</span>
                            )}
                        </p>
                        <PS5BackupList
                            backups={backups}
                            loading={backupsLoading}
                            error={backupsError}
                            bridged={bridged}
                            busyOpen={busyOpen}
                            emptyRoot={backupSettings?.backupRoot}
                            onOpenBackup={onOpenBackup}
                            onRefresh={() => void refreshBackups()}
                        />
                    </section>
                    <section className="studio-card workspace-tab-card">
                        <div className="studio-section-head">
                            <h2>{uiText("当前打开的存档")}</h2>
                            <span className="studio-pill">{opened ? `${opened.slots.length}${uiText(" 个槽位")}` : uiText("未打开存档")}</span>
                        </div>
                        {opened ? (
                            <>
                                <div className="workspace-file-line">
                                    <Icon name="file" size={16}/>
                                    <span>{opened.path}</span>
                                </div>
                                <div className="workspace-save-list">
                                    {opened.slots.map((item) => {
                                        const name = slotDisplayNameForModule(module, item) || item.file;
                                        const raw = slotRawName(item);
                                        return (
                                            <button
                                                type="button"
                                                key={item.file}
                                                className={`workspace-save-row ${item.file === activeSlot?.file ? 'is-current' : ''}`}
                                                onClick={onContinue}
                                            >
                                                <ContentArtwork src={module.cover} moduleId={module.id}/>
                                                <span>
                                                    <strong>{name}</strong>
                                                    <small>
                                                        {[
                                                            raw && raw !== name ? raw : '',
                                                            typeof item.size === 'number' ? prettySize(item.size) : '',
                                                            slotProgressText(item.progress),
                                                        ].filter(Boolean).join(' · ')}
                                                    </small>
                                                </span>
                                                {item.file === activeSlot?.file && <span className="studio-pill is-blue">{uiText("当前")}</span>}
                                            </button>
                                        );
                                    })}
                                </div>
                            </>
                        ) : (
                            <div className="studio-empty-inline">
                                <span className="studio-state-icon"><Icon name="folder-open" size={21}/></span>
                                <p>{uiText("还没有打开的存档")}</p>
                                <span>{uiText("打开")} {formats ? ` ${formats} ` : ''}{uiText("文件后，可以在这里查看槽位。")}</span>
                                <button type="button" className="btn primary sm" disabled={!canOpen} onClick={onOpen}>
                                    {uiText("打开存档")}</button>
                            </div>
                        )}
                    </section>
                </>
            )}

            {tab === 'sections' && (
                <section className="studio-card workspace-tab-card">
                    <div className="studio-section-head">
                        <h2>{uiText("编辑分类")}</h2>
                        <span className="studio-pill">{opened ? `${sections.length}${uiText(" 个分类")}` : uiText("等待存档")}</span>
                    </div>
                    {opened ? (
                        <div className="workspace-group-list">
                            {groups.map((group) => (
                                <div key={group.id}>
                                    <strong>{group.zh}</strong>
                                    <div>
                                        {group.sections.map((id) => {
                                            const section = sections.find((item) => item.id === id);
                                            if (!section) return null;
                                            return (
                                                <button
                                                    type="button"
                                                    key={id}
                                                    onClick={() => onOpenSection(id)}
                                                    title={section.en}
                                                >
                                                    <Icon name={sectionIcon(section.icon)} size={15}/>
                                                    {section.zh}
                                                </button>
                                            );
                                        })}
                                    </div>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div className="studio-empty-inline">
                            <span className="studio-state-icon"><Icon name="layers" size={21}/></span>
                            <p>{uiText("打开存档后查看分类")}</p>
                            <span>{module.shortName} {uiText("的")} {module.categoryCount} {uiText("个编辑分类会按组显示在这里。")}</span>
                            <button type="button" className="btn primary sm" disabled={!canOpen} onClick={onOpen}>
                                {uiText("打开存档")}</button>
                        </div>
                    )}
                </section>
            )}

            {tab === 'tools' && (
                <section className="studio-card workspace-tab-card">
                    <div className="studio-section-head"><h2>{uiText("工具")}</h2></div>
                    <div className="workspace-tools">
                        <button type="button" className="workspace-tool" disabled={!canOpen} onClick={onOpen}>
                            <span><Icon name="folder-open" size={18}/></span>
                            <span><strong>{uiText("打开存档")}</strong><small>{uiText("打开")} {formats ? ` ${formats} ` : ''}{uiText("存档文件。")}</small></span>
                            <Icon name="chevron-right" size={15}/>
                        </button>
                        <button type="button" className="workspace-tool" disabled={!opened || exporting} onClick={onExport}>
                            <span><Icon name="download" size={18}/></span>
                            <span><strong>{exporting ? uiText("导出中…") : uiText("导出当前槽位")}</strong><small>{uiText("保持槽位原文件名并写出编辑后的文件。")}</small></span>
                            <Icon name="chevron-right" size={15}/>
                        </button>
                        <button type="button" className="workspace-tool" onClick={onOpenLibrary}>
                            <span><Icon name="gamepad" size={18}/></span>
                            <span><strong>{uiText("游戏库")}</strong><small>{uiText("返回模块列表，切换游戏或平台区。")}</small></span>
                            <Icon name="chevron-right" size={15}/>
                        </button>
                        <button type="button" className="workspace-tool" onClick={onOpenDocs}>
                            <span><Icon name="code" size={18}/></span>
                            <span><strong>{uiText("安装与接入指南")}</strong><small>{uiText("查看模块安装、工作区操作和开发接入说明。")}</small></span>
                            <Icon name="chevron-right" size={15}/>
                        </button>
                    </div>
                </section>
            )}
        </div>
    );
}

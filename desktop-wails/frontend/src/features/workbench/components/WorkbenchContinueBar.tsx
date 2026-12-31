import {uiText} from '../../../i18n';
import type {ReactNode} from 'react';
import type {OpenResult, PS5Backup, SlotDef} from '../../../types';
import type {RecentSave} from '../../../hooks/useRecentSaves';
import {moduleFormats, type ModuleDef} from '../../../game-modules';
import {fileLeaf, relativeTime} from '../../../lib/format';
import {
    slotDisplayNameForModule,
    slotIsAutosave,
    slotLabelForModule,
    slotProgressText,
    slotRawName,
} from '../../../lib/slots';
import {Icon} from '../../../components/Icon';
import {useContext} from 'react';
import {ArtworkCatalogContext} from '../../../components/ContentArtwork';

export function WorkbenchContinueBar({
    hasLocalEditor,
    latestBackup,
    onOpenBackup,
    onOpenDevices,
    module,
    opened,
    activeSlot,
    latest,
    openedRecent,
    canOpen,
    busyOpen,
    onOpen,
    onOpenRecent,
    onContinue,
    onOpenWorkspace,
    onOpenLibrary,
    onOpenSaves,
}: {
    hasLocalEditor: boolean;
    latestBackup?: PS5Backup;
    onOpenBackup: (backup: PS5Backup) => void;
    onOpenDevices: () => void;
    module: ModuleDef;
    opened: OpenResult | null;
    activeSlot?: SlotDef;
    latest?: RecentSave;
    openedRecent?: RecentSave;
    canOpen: boolean;
    busyOpen: boolean;
    onOpen: () => void;
    onOpenRecent: (entry: RecentSave) => void;
    onContinue: () => void;
    onOpenWorkspace: () => void;
    onOpenLibrary: () => void;
    onOpenSaves: () => void;
}) {
    const cover = useContext(ArtworkCatalogContext).find((item) =>
        hasLocalEditor
            ? item.id === module.id
            : item.titleIds?.some((id) => id.toUpperCase() === latestBackup?.titleId?.toUpperCase()),
    )?.coverDataUrl;
    let title: string;
    let meta: string;
    let actions: ReactNode;
    const formats = moduleFormats(module);

    if (opened) {
        const raw = slotRawName(activeSlot);
        const slotLabel =
            slotDisplayNameForModule(module, activeSlot) ||
            slotLabelForModule(module, raw) ||
            fileLeaf(opened.path);
        const progress = slotProgressText(activeSlot?.progress);
        const autosave = slotIsAutosave(module, raw);
        title = activeSlot?.saveTitle || (autosave ? slotLabel : '') || progress || slotLabel || opened.name;
        meta = [
            title !== slotLabel ? slotLabel : '',
            raw && raw !== slotLabel && raw !== title ? raw : '',
            `${opened.slots.length}${uiText(" 个存档槽")}`,
            progress || `${opened.sections.length}${uiText(" 个编辑分类")}`,
            openedRecent ? relativeTime(openedRecent.openedAt) : uiText("当前会话"),
        ]
            .filter(Boolean)
            .join(' · ');
        actions = (
            <>
                <button type="button" className="btn wb-on-dark" onClick={onOpenWorkspace}>
                    {uiText("查看工作区")}</button>
                <button type="button" className="btn primary" onClick={onContinue}>
                    <Icon name="arrow-right" size={15} />
                    {uiText("继续编辑")}</button>
            </>
        );
    } else if (!hasLocalEditor && latestBackup) {
        title = latestBackup.titleName || uiText('继续处理最近的存档');
        meta = [latestBackup.ownerName || latestBackup.owner, latestBackup.timestamp, uiText("原始备份已保留")]
            .filter(Boolean)
            .join(' · ');
        actions = (
            <>
                <button type="button" className="btn wb-on-dark" onClick={onOpenSaves}>
                    {uiText("查看存档库")}</button>
                <button type="button" className="btn primary" onClick={() => onOpenBackup(latestBackup)}>
                    <Icon name="arrow-right" size={15} />
                    {uiText("继续处理")}</button>
            </>
        );
    } else if (latest && hasLocalEditor) {
        title = latest.primaryLabel || latest.name;
        meta = [
            fileLeaf(latest.path),
            `${latest.slotCount}${uiText(" 个存档槽")}`,
            `${latest.sectionCount}${uiText(" 个编辑分类")}`,
            relativeTime(latest.openedAt),
        ].join(' · ');
        actions = (
            <>
                <button type="button" className="btn wb-on-dark" onClick={onOpenSaves}>
                    {uiText("查看存档库")}</button>
                <button
                    type="button"
                    className="btn primary"
                    disabled={!canOpen}
                    onClick={() => onOpenRecent(latest)}
                >
                    <Icon name="arrow-right" size={15} />
                    {uiText("打开最近存档")}</button>
            </>
        );
    } else if (!hasLocalEditor) {
        title = uiText('还没有可继续的存档');
        meta = uiText('连接 PS5 后可以下载、解密和传回。');
        actions = (
            <>
                <button type="button" className="btn wb-on-dark" onClick={onOpenLibrary}>
                    {uiText("浏览编辑器")}</button>
                <button type="button" className="btn primary" onClick={onOpenDevices}>
                    <Icon name="console" size={15} />
                    {uiText("连接 PS5")}</button>
            </>
        );
    } else {
        title = uiText('还没有打开的存档');
        meta = formats
            ? `${uiText("可以打开 ")}${formats}${uiText(" 文件。导出时才会写回 ")}${module.shortName}。`
            : `${uiText("可以打开本地文件。导出时才会写回 ")}${module.shortName}。`;
        actions = (
            <>
                <button type="button" className="btn wb-on-dark" onClick={onOpenLibrary}>
                    <Icon name="gamepad" size={15} />
                    {uiText("浏览游戏库")}</button>
                <button
                    type="button"
                    className="btn primary"
                    disabled={!canOpen}
                    title={uiText("打开存档（Ctrl+O）")}
                    onClick={onOpen}
                >
                    <Icon name="folder-open" size={15} />
                    {busyOpen ? uiText("正在读取…") : uiText("打开存档")}
                </button>
            </>
        );
    }

    return (
        <section className="wb-continue" aria-label={uiText("继续编辑")}>
            {cover && (
                <img
                    className="wb-cover"
                    src={cover}
                    alt=""
                    onError={(e) => (e.currentTarget.hidden = true)}
                    onLoad={(e) => (e.currentTarget.hidden = false)}
                />
            )}
            <div className="wb-continue-copy">
                <span>
                    {opened
                        ? uiText("当前会话")
                        : hasLocalEditor && latest
                          ? uiText("上次编辑")
                          : latestBackup
                            ? uiText("上次备份")
                            : uiText("快速开始")}
                </span>
                <h2>{title}</h2>
                <p>{meta}</p>
            </div>
            <div className="wb-continue-actions">{actions}</div>
        </section>
    );
}

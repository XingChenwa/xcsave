import {pcSavesEnabled} from '../../lib/platform';
import type {ExternalModuleInfo, OpenResult, PS5Backup, SlotDef} from '../../types';
import type {RecentSave} from '../../hooks/useRecentSaves';
import type {usePS5Backups} from '../../hooks/usePS5Backups';
import type {usePS5Transfer} from '../../hooks/usePS5Transfer';
import {defaultModule, moduleById, moduleFormats, moduleShortName} from '../../game-modules';
import {supportsLocalEditor} from '../../game-modules/installed';
import {fileLeaf, relativeTime, prettySize} from '../../lib/format';
import {slotDisplayNameForModule, slotIsAutosave, slotLabelForModule, slotProgressText, slotRawName} from '../../lib/slots';
import {language, uiText as t} from '../../i18n';
import {themeText} from '../../theme/engine';

export type WorkbenchActions = {
    catalog: ExternalModuleInfo[];
    onLaunchModule: (id: string) => void;
    onOpenDocs: () => void;
    bridged: boolean;
    busyOpen: boolean;
    opened: OpenResult | null;
    activeSlot?: SlotDef;
    activeGameId: string;
    recent: RecentSave[];
    onOpen: () => void;
    onOpenGame: (id: string) => void;
    onOpenRecent: (entry: RecentSave) => void;
    onOpenBackup: (backup: PS5Backup) => void;
    onContinue: () => void;
    onOpenWorkspace: (id: string) => void;
    onOpenLibrary: () => void;
    onOpenSaves: () => void;
    onOpenDevices: () => void;
    onOpenStore: () => void;
    onOpenSettings: () => void;
    onOpenPC: () => void;
};
export type Model = WorkbenchActions & ReturnType<typeof usePS5Backups> & {
    status: ReturnType<typeof usePS5Transfer>['status'];
    icons: Record<string,string>;
    language: string;
    theme: string;
};
export function storage(bytes: number) {
    return bytes >= 1073741824 ? (bytes / 1073741824).toFixed(1) + ' GB' : prettySize(bytes);
}
export function units(n: number, label: string, singular: string) {
    return language === 'en' && n === 1 ? '1 ' + singular : n + ' ' + t(label);
}
const slots = (n:number) => units(n,'个存档槽','save slot');
const sections = (n:number) => units(n,'个编辑分类','category');

export function nextAction(m: Model) {
    const {opened, activeSlot, recent, activeGameId, bridged, busyOpen} = m;
    const module = moduleById(activeGameId) || defaultModule();
    const local = supportsLocalEditor(m.catalog);
    const latest = recent[0];
    const backup = m.backups.find(b => b.hasImported || b.hasWorkspace || b.workspacePath);
    const disabled = !bridged || busyOpen;
    if (opened) {
        const raw = slotRawName(activeSlot);
        const slot = slotDisplayNameForModule(module, activeSlot) || slotLabelForModule(module, raw) || fileLeaf(opened.path);
        const progress = slotProgressText(activeSlot?.progress);
        const title = activeSlot?.saveTitle || (slotIsAutosave(module, raw) ? slot : '') || progress || slot || opened.name;
        const last = recent.find(r => r.path === opened.path);
        return {
            label: t('当前会话'), title,
            detail: [title !== slot && slot, raw !== slot && raw !== title && raw,
                slots(opened.slots.length), progress !== title && progress || sections(opened.sections.length),
                last && relativeTime(last.openedAt)].filter(Boolean).join(' · '),
            primary: t('继续编辑'), run: m.onContinue, disabled: busyOpen,
            secondary: t('查看工作区'), more: () => m.onOpenWorkspace(module.id),
        };
    }
    if (latest && local) return {
        label: t('上次编辑'), title: latest.primaryLabel || latest.name,
        detail: [fileLeaf(latest.path), slots(latest.slotCount), sections(latest.sectionCount), relativeTime(latest.openedAt)].join(' · '),
        primary: t('打开最近存档'), run: () => m.onOpenRecent(latest), disabled,
        secondary: t('查看存档库'), more: m.onOpenSaves,
    };
    if (backup) return {
        label: t('上次备份'), title: backup.titleName || backup.titleId || t('继续处理最近的存档'),
        detail: [backup.titleId, backup.timestamp, t('原始备份已保留')].filter(Boolean).join(' · '),
        primary: t('继续处理'), run: () => m.onOpenBackup(backup), disabled,
        secondary: t('查看存档库'), more: m.onOpenSaves,
    };
    const formats = moduleFormats(module);
    return {
        label: t('快速开始'),
        title: themeText('workbench.emptyTitle', m.language, local ? t('还没有打开的存档') : t('从这里开始管理存档')),
        detail: themeText('workbench.emptyHint', m.language, local && formats
            ? t('可以打开 ') + formats + t(' 文件。导出时才会写回 ') + module.shortName + '。'
            : t('连接 PS5 下载备份，或选择电脑上的存档。')),
        primary: local ? t('打开存档') : t('连接 PS5'), run: local ? m.onOpen : m.onOpenDevices, disabled: local && disabled,
        secondary: local || !pcSavesEnabled ? t('浏览游戏库') : t('PC 存档'), more: local || !pcSavesEnabled ? m.onOpenLibrary : m.onOpenPC,
    };
}

function thumbnail(m: Model, gameId: string, titleId?: string) {
    const key = titleId?.trim().toUpperCase();
    const entry = m.catalog.find(x => x.id === gameId) ||
        (key && m.catalog.find(x => x.titleIds?.some(id => id.toUpperCase() === key)));
    return (key && m.icons[key]) || moduleById(gameId)?.cover || (entry && (entry.iconDataUrl || entry.coverDataUrl)) || '';
}
function shortDate(timestamp: number) {
    if (!timestamp) return '—';
    const d = new Date(timestamp < 1e10 ? timestamp * 1000 : timestamp);
    if (Number.isNaN(d.getTime())) return '—';
    const pad = (value: number) => String(value).padStart(2, '0');
    return pad(d.getMonth()+1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
}
const normalized = (path: string) => path.replace(/\\/g, '/').toLowerCase().replace(/\/+$/, '');
export function history(m: Model, recent: boolean) {
    const disabled = !m.bridged || m.busyOpen;
    if (recent) return m.recent.slice(0,4).map(r => {
        const path = normalized(r.path);
        const backup = m.backups.find(b => [b.downloadDir,b.importedPath,b.workspacePath].some(dir =>
            dir && (path === normalized(dir) || path.startsWith(normalized(dir) + '/'))));
        return {
            key: r.path, title: r.primaryLabel || r.name, detail: [r.editorName || moduleShortName(r.gameId),
                r.editorName ? r.name : slots(r.slotCount), r.editorName ? r.primaryProgress : fileLeaf(r.path)].filter(Boolean).join(' · '),
            image: thumbnail(m,r.gameId,backup?.titleId), info: r.format || '', date: relativeTime(r.openedAt),
            path: r.path, disabled, run: () => m.onOpenRecent(r),
        };
    });
    return m.backups.slice(0,4).map(b => {
        const count = b.slotCount || b.slots.length;
        const ready = b.hasImported || b.hasWorkspace || b.workspacePath;
        return {
            key: b.id, title: b.titleName || moduleById(b.gameId)?.name || b.titleId,
            detail: ['PS5', ready ? b.titleId : t('待导入'), count ? slots(count) : units(b.images,'个镜像文件','disk image'),
                ...b.slots.map(s => s.progress).filter(Boolean).slice(0,2)].filter(Boolean).join(' · '),
            image: thumbnail(m,b.gameId,b.titleId), info: b.size ? storage(b.size) : '—', date: shortDate(b.createdAt),
            path: b.importedPath || b.downloadDir, disabled: disabled || !ready, run: () => m.onOpenBackup(b),
        };
    });
}

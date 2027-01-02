import type {IconName} from '../../components/Icon';
import {language, uiText} from '../../i18n';
import type {VodkaLibraryState, VodkaOrigin} from '../vodka/types';
import type {
    PCSaveLauncherInfo,
    PCSaveLaunchersState,
    PCSaveSyncPreview,
    PCSaveSyncSlot,
} from './types';

/** Fallback display names for the built-in launchers. The backend list stays authoritative. */
export const LAUNCHER_NAMES: Record<string, string> = {
    vodka: 'VODKA / Vodka Continued',
    tequila: 'Tequila',
    larpcity: 'LarpCity',
    darner: 'Darner',
    cnf: 'CNF Launcher',
};

export const LAUNCHER_FALLBACK = 'VODKA';

const LAUNCHER_ICONS: Record<string, IconName> = {
    vodka: 'flask',
    tequila: 'sparkles',
    larpcity: 'globe',
    darner: 'shield',
    cnf: 'layers',
};

export type SyncSide = 'source' | 'target';
export type SyncPair = {source: string; target: string};

export type LauncherBadgeTone = 'warn' | 'ok' | 'muted';
export type LauncherBadge = {
    label: '运行中' | '无法写回' | '已检测' | '已配置' | '未找到';
    tone: LauncherBadgeTone;
    reason?: string;
};

export type SyncSlotTone = 'muted' | 'ok' | 'conflict';

export type SyncLauncherOption = {
    value: string;
    label: string;
    detail: string;
    icon: IconName;
    disabled: boolean;
};

export function launcherIcon(id: string): IconName {
    return LAUNCHER_ICONS[id] || 'gamepad';
}

export function selectedLauncherInfo(state?: PCSaveLaunchersState): PCSaveLauncherInfo | undefined {
    if (!state?.launchers?.length) return undefined;
    return state.launchers.find(row => row.id === state.selected)
        || state.launchers.find(row => row.selected);
}

export function configuredLaunchers(launchers: readonly PCSaveLauncherInfo[]): PCSaveLauncherInfo[] {
    return launchers.filter(row => !!row.folder);
}

/** Resolve a launcher id to the name shown in copy, without inventing missing data. */
export function launcherNameForId(id: string | undefined, launchers?: Pick<PCSaveLaunchersState, 'launchers'>, fallback = LAUNCHER_FALLBACK): string {
    if (!id) return fallback;
    return launchers?.launchers?.find(row => row.id === id)?.name || LAUNCHER_NAMES[id] || id;
}

/**
 * Name for the launcher currently loaded on the PC save page. Prefer the
 * library state, then the selected launcher card, and only then the legacy
 * VODKA fallback used by SSR/previews and older backends.
 */
export function libraryLauncherLabel(
    state?: Pick<VodkaLibraryState, 'launcher' | 'launcherName'>,
    launchers?: PCSaveLaunchersState,
): string {
    if (state?.launcherName) return state.launcherName;
    if (state?.launcher) return launcherNameForId(state.launcher, launchers);
    return selectedLauncherInfo(launchers)?.name || LAUNCHER_FALLBACK;
}

export function originLauncherLabel(
    origin: Pick<VodkaOrigin, 'launcher'> | undefined,
    launchers?: PCSaveLaunchersState,
    fallback = LAUNCHER_FALLBACK,
): string {
    return launcherNameForId(origin?.launcher, launchers, fallback);
}

/**
 * Status badges for a launcher card: `运行中` is orthogonal to whether the
 * folder was found, so both can be shown at once. A configured folder is
 * either auto-detected (`已检测`) or user-chosen (`已配置`). Hosts without
 * write-back support show `无法写回` with the backend reason as tooltip.
 */
export function launcherBadges(info: PCSaveLauncherInfo): LauncherBadge[] {
    const badges: LauncherBadge[] = [];
    if (info.running) badges.push({label: '运行中', tone: 'warn', reason: info.writeReason});
    else if (info.folder && !info.writable && info.writeReason) badges.push({label: '无法写回', tone: 'warn', reason: info.writeReason});
    if (info.folder) {
        badges.push({label: info.autoDetected ? '已检测' : '已配置', tone: 'ok'});
    } else {
        badges.push({label: '未找到', tone: 'muted'});
    }
    return badges;
}

/** Backend sets `conflict` for newer targets today and may also set it for identical targets. */
export function slotIsConflict(slot: Pick<PCSaveSyncSlot, 'conflict' | 'targetState'>): boolean {
    return Boolean(slot.conflict) || slot.targetState === 'newer';
}

/** Chinese label key for the target state; wrap in `uiText()` before rendering. */
export function syncSlotStateLabel(slot: Pick<PCSaveSyncSlot, 'conflict' | 'targetState'>): string {
    const base = slot.targetState === 'absent' ? '未保存'
        : slot.targetState === 'older' ? '目标较旧'
        : slot.targetState === 'newer' ? '目标较新'
        : slot.targetState === 'same' ? '相同内容'
        : slot.targetState || '未知状态';
    return slotIsConflict(slot) ? `${base} · 冲突` : base;
}

export function syncSlotTone(slot: Pick<PCSaveSyncSlot, 'conflict' | 'targetState'>): SyncSlotTone {
    if (slotIsConflict(slot)) return 'conflict';
    if (slot.targetState === 'older') return 'ok';
    return 'muted';
}

/**
 * Safe defaults: missing or older target slots; conflicts are never selected
 * by default, and identical target slots are skipped unless the user checks
 * them explicitly.
 */
export function syncSlotCanAutoSelect(slot: Pick<PCSaveSyncSlot, 'conflict' | 'targetState'>): boolean {
    return !slotIsConflict(slot) && (slot.targetState === 'absent' || slot.targetState === 'older');
}

export function defaultSyncSlotSelection(slots: readonly PCSaveSyncSlot[]): string[] {
    return slots.filter(syncSlotCanAutoSelect).map(slot => slot.slot);
}

/** Slots picked by 全选: the suggested set without conflicts or identical rows. */
export function suggestedSyncSlotSelection(slots: readonly PCSaveSyncSlot[]): string[] {
    return defaultSyncSlotSelection(slots);
}

export function toggleSyncSlotSelection(selected: readonly string[], slot: string, checked: boolean): string[] {
    const next = new Set(selected);
    if (checked) next.add(slot);
    else next.delete(slot);
    return Array.from(next);
}

export function selectedSyncSlotNames(slots: readonly PCSaveSyncSlot[], selected: readonly string[]): string[] {
    const chosen = new Set(selected);
    return slots.filter(slot => chosen.has(slot.slot)).map(slot => slot.slot);
}

export function syncSelectionSummary(
    slots: readonly PCSaveSyncSlot[],
    selected: readonly string[],
): {total: number; selected: number; conflicts: number} {
    const chosen = new Set(selected);
    const rows = slots.filter(slot => chosen.has(slot.slot));
    return {
        total: slots.length,
        selected: rows.length,
        conflicts: rows.filter(slotIsConflict).length,
    };
}

/**
 * Default pair: the currently selected launcher as source and the first other
 * launcher with a configured folder as target. An unconfigured selected
 * launcher stays selected as source so the dialog can explain what is missing.
 */
export function initialSyncPair(
    launchers: readonly PCSaveLauncherInfo[],
    selected: string,
): SyncPair {
    const source = launchers.some(row => row.id === selected)
        ? selected
        : (launchers.find(row => row.folder)?.id || launchers[0]?.id || '');
    const target = launchers.find(row => row.id !== source && row.folder)?.id || '';
    return {source, target};
}

/**
 * Update one side while keeping the pair valid. Selecting the launcher that
 * is currently on the other side swaps the pair (when it is configured) or
 * moves the other side to the first configured alternative.
 */
export function syncPairSelection(
    pair: SyncPair,
    launchers: readonly PCSaveLauncherInfo[],
    side: SyncSide,
    id: string,
): SyncPair {
    if (!id || !launchers.some(row => row.id === id)) return pair;
    const configured = (candidate: string) => !!launchers.find(row => row.id === candidate)?.folder;
    if (side === 'source') {
        if (id !== pair.target) return {source: id, target: pair.target};
        const fallback = configured(pair.source) && pair.source !== id
            ? pair.source
            : (launchers.find(row => row.id !== id && row.folder)?.id || '');
        return {source: id, target: fallback};
    }
    if (id !== pair.source) return {source: pair.source, target: id};
    const fallback = configured(pair.target) && pair.target !== id
        ? pair.target
        : (launchers.find(row => row.id !== id && row.folder)?.id || '');
    return {source: fallback, target: id};
}

export function swapSyncPair(pair: SyncPair): SyncPair {
    return {source: pair.target, target: pair.source};
}

/**
 * Options for the source/target pickers. Unconfigured launchers are always
 * disabled; the target list also disables the current source so the pair can
 * never point at the same launcher. Choosing the target in the source list
 * moves the target automatically (see `syncPairSelection`).
 */
export function syncLauncherOptions(
    launchers: readonly PCSaveLauncherInfo[],
    side: SyncSide,
    otherId: string,
): SyncLauncherOption[] {
    return launchers.map(info => ({
        value: info.id,
        label: info.name,
        detail: info.folder,
        icon: launcherIcon(info.id),
        disabled: !info.folder || (side === 'target' && info.id === otherId),
    }));
}

/** Preview-level blockers: game/launcher running, unsupported write-back, or a backend-reported error. */
export function syncPreviewBlocked(preview?: Pick<PCSaveSyncPreview, 'running' | 'runningReason' | 'error'>): boolean {
    return !!preview && (preview.running || !!preview.runningReason || !!preview.error);
}

/**
 * Human-readable write-block reason. The backend embeds the running process
 * name in one Chinese sentence; translate the fixed part for English while
 * keeping the process detail, and fall back to the dictionary for static
 * reasons (unsupported host, unreadable process list, ...).
 */
export function launcherBlockReasonLabel(reason?: string): string {
    if (!reason) return '';
    const running = /^请先关闭正在运行的启动器或游戏（(.+)）$/.exec(reason);
    if (running) {
        return language === 'en'
            ? `${uiText('请先关闭正在运行的启动器或游戏')} (${running[1]})`
            : reason;
    }
    return uiText(reason);
}

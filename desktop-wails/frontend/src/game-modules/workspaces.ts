import {pcSavesEnabled} from '../lib/platform';
import type {ExternalModuleInfo, PS5Backup} from '../types';

const key = (value: string) => value.trim().toUpperCase();

export function supportsPCSave(module: ExternalModuleInfo) {
    if (!pcSavesEnabled || module.kind !== 'external' || module.workspaceMode === 'none') return false;
    if (module.pcEditorTitle) return true;
    if (!module.platforms.includes('pc')) return false;
    return module.titleIds?.length
        ? module.titleIds.some(id => ['GTA6', 'GTAVI'].includes(key(id)))
        : module.workspaceMode === 'required' || module.workspaceMode === 'optional';
}

export function workspaceMode(module: ExternalModuleInfo) {
    if (module.workspaceMode) return module.workspaceMode;
    return module.platforms.includes('ps5') && module.titleIds?.length && module.ui !== 'none'
        ? 'required'
        : 'none';
}

export function needsBackupPicker(module: ExternalModuleInfo) {
    return module.kind === 'external' && !module.running && (supportsPCSave(module) || workspaceMode(module) !== 'none');
}

export function matchesTitle(module: ExternalModuleInfo, titleId: string) {
    if (
        module.kind !== 'external' ||
        !module.platforms.includes('ps5') ||
        !titleId ||
        workspaceMode(module) === 'none'
    )
        return false;
    if (!module.titleIds?.length) return Boolean(module.workspaceMode);
    return module.titleIds.some((id) => key(id) === key(titleId));
}

export function backupsForModule(module: ExternalModuleInfo, backups: PS5Backup[], titleId?: string) {
    return backups.filter(
        (b) =>
            (!titleId || key(b.titleId) === key(titleId)) &&
            (b.hasImported || b.hasWorkspace) &&
            matchesTitle(module, b.titleId),
    );
}

export function backupByPath(backups: PS5Backup[], path: string) {
    const normalize = (s: string) => s.replace(/\\/g, '/').toLowerCase();
    const target = normalize(path);
    return backups.find((b) =>
        [b.importedPath, b.workspacePath, b.downloadDir].some((p) => p && normalize(p) === target),
    );
}

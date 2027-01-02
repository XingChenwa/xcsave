import type {PS5Backup} from '../../types';

// A linked backup already carries the console/user identity. Native preview
// validates the retained linkage and pairing before offering an upload.
export function libraryPS5ReturnPlan(backup:PS5Backup) {
    const path=backup.workspacePath||backup.importedPath||backup.downloadDir;
    const linked=!backup.localOnly&&!!backup.hostId&&!!backup.owner&&!!path&&!!(backup.hasWorkspace||backup.hasImported);
    return {mode:linked?'return' as const:'import' as const,path};
}

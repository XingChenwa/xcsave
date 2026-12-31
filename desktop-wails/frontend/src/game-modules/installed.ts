import type {ExternalModuleInfo} from '../types';
import type {LibraryPlatformFilter} from './types';

/** Installed/runtime state always comes from the host, including diagnostics. */
export function installedForPlatform(catalog: ExternalModuleInfo[], platform: LibraryPlatformFilter): ExternalModuleInfo[] {
    return catalog.filter((module) => platform === 'all' || module.platforms.includes(platform) ||
        (platform === 'pc' && module.pcEditorTitle));
}

export function installedCount(catalog: ExternalModuleInfo[], platform: LibraryPlatformFilter = 'all'): number {
    return installedForPlatform(catalog, platform).filter((module) => module.compatible).length;
}

export function supportsLocalEditor(catalog: ExternalModuleInfo[]): boolean {
    return catalog.some((module) => module.kind === 'builtin' && module.compatible);
}

import {GENERATED_GAME_MODULES} from './generated/modules';
import {PLATFORMS, platformById} from './platforms';
import type {ModuleDef, PlatformId} from './types';
import type {ExternalModuleInfo} from '../types';

/**
 * Module registry used by the app shell. The list comes from
 * `modules/<id>/module.json` through `scripts/generate-game-modules.mjs`; do not
 * add game literals here. See the generated `generated/modules.ts`.
 */
export const GAME_MODULES: ModuleDef[] = GENERATED_GAME_MODULES;

/** First generated module; kept in sync with the module manifests. */
export const DEFAULT_GAME_ID = GAME_MODULES[0]?.id ?? '';

export function hasGameModules(): boolean {
    return GAME_MODULES.length > 0;
}

/** Generic guide for adding a new game module (host shell documentation). */
export const MODULE_DOCS_PATH = 'docs/game-modules/MODULE-INTEGRATION-GUIDE.zh-CN.md';

/**
 * Neutral placeholder used before any game module is integrated. The host no
 * longer ships a built-in module; pages must render empty states instead of
 * crashing when GAME_MODULES is empty.
 */
export const EMPTY_MODULE: ModuleDef = {
    id: '',
    name: '未安装游戏模块',
    shortName: '未安装模块',
    subtitle: '等待接入游戏模块',
    description: '当前宿主没有内置游戏模块。接入模块后，这里会显示对应的游戏与编辑器入口。',
    platforms: [],
    cover: '',
    hero: '',
    icon: '',
    categoryCount: 0,
    moduleDocs: MODULE_DOCS_PATH,
};

export function moduleById(id: string | null | undefined): ModuleDef | undefined {
    if (!id) return undefined;
    return GAME_MODULES.find((module) => module.id === id);
}

export function defaultModule(): ModuleDef {
    const first = GAME_MODULES[0];
    if (!first) {
        return EMPTY_MODULE;
    }
    return first;
}

/** Build-time metadata supplies editor presentation only; installation comes from the host. */
export function definitionForInstalled(entry: ExternalModuleInfo): ModuleDef {
    const presentation = moduleById(entry.id) || EMPTY_MODULE;
    return {
        ...presentation,
        authors: entry.authors,
        language: entry.language,
        id: entry.id,
        name: entry.name,
        shortName: entry.shortName || entry.name,
        subtitle: entry.subtitle || '',
        description: entry.description || '',
        platforms: entry.platforms.filter((platform): platform is PlatformId => PLATFORMS.some((item) => item.id === platform)),
        version: entry.version,
        categoryCount: entry.categoryCount,
        titleIds: entry.titleIds,
        saveExtensions: entry.saveExtensions,
        moduleDocs: entry.moduleDocs || MODULE_DOCS_PATH,
        cover: entry.coverDataUrl || entry.iconDataUrl || presentation.cover,
    };
}

export function modulesForPlatform(platform: PlatformId): ModuleDef[] {
    return GAME_MODULES.filter((module) => module.platforms.includes(platform));
}

export function moduleCountForPlatform(platform: PlatformId): number {
    return modulesForPlatform(platform).length;
}

export function moduleForPlatform(platform: PlatformId): ModuleDef | undefined {
    return modulesForPlatform(platform)[0];
}

export function platformLabelForModule(module: ModuleDef): string {
    return module.platforms
        .map((platform) => platformById(platform)?.shortLabel || platform.toUpperCase())
        .join(' / ');
}

export function platformIdsForModule(module: ModuleDef): PlatformId[] {
    return module.platforms;
}

export function moduleCover(moduleId?: string | null): string {
    return moduleById(moduleId)?.cover || '';
}

export function moduleShortName(moduleId?: string | null): string {
    return moduleById(moduleId)?.shortName || '通用存档';
}

/** Human-readable list of file extensions a module can open (for example "zip / sav"). */
export function moduleFormats(module?: ModuleDef | null, fallback = ''): string {
    const extensions = (module?.saveExtensions || []).filter(Boolean);
    if (extensions.length === 0) return fallback;
    return extensions.map((extension) => extension.replace(/^\./, '')).join(' / ');
}

export function countModulesForFilter(filter: 'all' | PlatformId): number {
    if (filter === 'all') return GAME_MODULES.length;
    return modulesForPlatform(filter).length;
}

export {PLATFORMS};

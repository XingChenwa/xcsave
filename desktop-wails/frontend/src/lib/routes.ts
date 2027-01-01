import {pcSavesEnabled} from './platform';
import {uiText} from '../i18n';
import type {LibraryPlatformFilter} from '../game-modules';

export type RailKey =
    'workbench' | 'library' | 'saves' | 'pc' | 'guided-save' | 'devices' | 'settings' | 'community' | 'account' | 'updates' | 'themes';

export type WorkspaceTab = 'overview' | 'saves' | 'sections' | 'tools';

export const WORKSPACE_TABS: Array<{id: WorkspaceTab; label: string}> = [
    {id: 'overview', get label() { return uiText("概览"); }},
    {id: 'saves', get label() { return uiText("存档"); }},
    {id: 'sections', get label() { return uiText("编辑分类"); }},
    {id: 'tools', get label() { return uiText("工具"); }},
];

export const DEFAULT_LIBRARY_PLATFORM: LibraryPlatformFilter = 'all';

/**
 * Typed, game-agnostic application routes.
 *
 * Primary sections live at the top level; game workspaces and editors are
 * nested under /games/:gameId so the navigation rail, breadcrumbs and hash
 * history stay consistent when more game modules are added.
 */
export type StudioRoute =
    | {name: 'workbench'}
    | {name: 'library'; platform?: LibraryPlatformFilter; view?: 'installed' | 'store'; game?: string; module?: string}
    | {name: 'workspace'; gameId: string; tab?: WorkspaceTab}
    | {name: 'editor'; gameId: string}
    | {name: 'module-editor'; moduleId: string; sessionId: string}
    | {name: 'saves'; host?: string; legacyHost?: string}
    | {name: 'pc'; module?: string}
    | {name: 'devices'; host?: string}
    | {name: 'guided-save'}
    | {name: 'settings'}
    | {name: 'themes'}
    | {name: 'community'; save?: string; pc?: boolean}
    | {name: 'account'}
    | {name: 'updates'};


const workspaceTabs: WorkspaceTab[] = ['overview', 'saves', 'sections', 'tools'];

function isPlatformFilter(value: string | null): value is LibraryPlatformFilter {
    return value !== null && /^[a-z][a-z0-9_-]{0,23}$/.test(value);
}

function isWorkspaceTab(value: string | null): value is WorkspaceTab {
    return value !== null && workspaceTabs.includes(value as WorkspaceTab);
}

export function railForRoute(route: StudioRoute): RailKey {
    if (route.name === 'workspace' || route.name === 'editor' || route.name === 'module-editor') return 'library';
    return route.name;
}

export function routeToHash(route: StudioRoute): string {
    switch (route.name) {
        case 'workbench':
            return '#/workbench';
        case 'library': {
            const params = new URLSearchParams();
            if (route.platform) params.set('platform', route.platform);
            if (route.game) params.set('game', route.game);
            if (route.view === 'store') params.set('view', 'store');
            if (route.view === 'store' && route.module) params.set('module', route.module);
            const query = params.toString();
            return `#/library${query ? `?${query}` : ''}`;
        }
        case 'workspace': {
            const params = new URLSearchParams();
            if (route.tab && route.tab !== 'overview') params.set('tab', route.tab);
            const query = params.toString();
            return `#/games/${encodeURIComponent(route.gameId)}${query ? `?${query}` : ''}`;
        }
        case 'editor':
            return `#/games/${encodeURIComponent(route.gameId)}/editor`;
        case 'module-editor':
            return `#/modules/${encodeURIComponent(route.moduleId)}/${encodeURIComponent(route.sessionId)}/editor`;
        case 'saves': {
            const params=new URLSearchParams();
            if(route.host)params.set('host',route.host);
            if(route.host&&route.legacyHost)params.set('legacyHost',route.legacyHost);
            return '#/saves'+(params.size?'?'+params.toString():'');
        }
        case 'pc':
            return !pcSavesEnabled ? '#/workbench' : '#/pc' + (route.module ? '?module=' + encodeURIComponent(route.module) : '');
        case 'devices':
            return '#/devices' + (route.host ? '?host=' + encodeURIComponent(route.host) : '');
        case 'community':
            return '#/community' + (route.save ? '?save=' + encodeURIComponent(route.save) : route.pc ? '?pc=1' : '');
        case 'guided-save':
        case 'account':
        case 'themes':
        case 'updates':
            return '#/' + route.name;
        case 'settings':
            return '#/settings';
    }
}

export function parseRouteHash(hash: string): StudioRoute {
    const raw = (hash || '').replace(/^#/, '');
    if (!raw) return {name: 'workbench'};
    const [pathPart, queryPart = ''] = raw.split('?');
    let segments: string[];
    try {
        segments = pathPart.split('/').filter(Boolean).map(decodeURIComponent);
    } catch {
        return {name: 'workbench'};
    }
    const params = new URLSearchParams(queryPart);
    const head = segments[0];
    if (!head || head === 'workbench') return {name: 'workbench'};
    if (head === 'library') {
        const platform = params.get('platform');
        return {
            name: 'library',
            platform: isPlatformFilter(platform) ? platform : DEFAULT_LIBRARY_PLATFORM,
            ...(params.get('game') ? {game: params.get('game')!} : {}),
            view: params.get('view') === 'store' ? 'store' : 'installed',
            ...(params.get('view') === 'store' && /^[a-z0-9][a-z0-9._-]{1,47}$/.test(params.get('module') || '') ? {module: params.get('module')!} : {}),
        };
    }
    if (head === 'games' && segments[1]) {
        const gameId = segments[1];
        if (segments[2] === 'editor') return {name: 'editor', gameId};
        if (segments.length === 2) {
            const tab = params.get('tab');
            return isWorkspaceTab(tab)
                ? {name: 'workspace', gameId, tab}
                : {name: 'workspace', gameId, tab: 'overview'};
        }
    }
    if (head === 'modules' && segments.length === 4 && segments[1] && segments[2] && segments[3] === 'editor')
        return {name: 'module-editor', moduleId: segments[1], sessionId: segments[2]};
    if (head === 'saves') return {
        name:'saves',
        ...(/^[a-z0-9._:-]{1,128}$/i.test(params.get('host')||'') ? {host:params.get('host')!} : {}),
        ...(/^[a-f0-9]{12}$/i.test(params.get('host')||'') && /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/.test(params.get('legacyHost')||'') ? {legacyHost:params.get('legacyHost')!} : {}),
    };
    if (head === 'pc' && !pcSavesEnabled) return {name: 'workbench'};
    if (head === 'pc') return {name: 'pc', ...(params.get('module') ? {module: params.get('module')!} : {})};
    if (head === 'devices') return {name: 'devices', ...(/^[a-f0-9]{12}$/i.test(params.get('host')||'') ? {host:params.get('host')!.toLowerCase()} : {})};
    if (head === 'community') return {name: head, ...(/^[a-f0-9]{48}$/.test(params.get('save') || '') ? {save: params.get('save')!} : pcSavesEnabled && params.get('pc') === '1' ? {pc:true} : {})};
    if (head === 'account' || head === 'updates' || head === 'themes') return {name: head};
    if (head === 'guided-save') return {name: 'guided-save'};
    if (head === 'settings') return {name: 'settings'};
    return {name: 'workbench'};
}

export function gameIdForRoute(route: StudioRoute): string | null {
    if (route.name === 'workspace' || route.name === 'editor') return route.gameId;
    return null;
}

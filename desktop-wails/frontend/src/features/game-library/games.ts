import {language, uiText} from '../../i18n';
import type {GameProfile} from '../../../bindings/xcsave/modulehub/models';
import type {PS5Backup, ExternalModuleInfo, PS5TransferStatus} from '../../types';
import type {RecentSave} from '../../hooks/useRecentSaves';

export type GameRef = Pick<GameProfile, 'platform' | 'titleId' | 'name'>;
export type Edition = GameRef & {
    key: string;
    cover: string;
    hero: string;
    alias: string;
    description: string;
    region: string;
    backups: PS5Backup[];
    modules: ExternalModuleInfo[];
    onDevice: boolean;
    lastUsed: number;
};
export type LibraryGame = {id: string; editions: Edition[]; current: Edition};
export type LibraryOptions = {
    catalog: ExternalModuleInfo[];
    backups?: PS5Backup[];
    added?: GameRef[];
    profiles?: GameProfile[];
    device?: PS5TransferStatus | null;
    recent?: RecentSave[];
};
export const editionKey = (platform: string, titleId: string) =>
    platform.trim().toLowerCase() + ':' + titleId.trim().toUpperCase();
export const readable = (b: PS5Backup) => b.hasImported || b.hasWorkspace || !!b.workspacePath;
export const asTime = (time: number) => (time < 1e10 ? time * 1000 : time);
export const hasEditor = (edition: Edition) => edition.modules.some((m) => m.compatible && isEditor(m));
export const isEditor = (m: ExternalModuleInfo) =>
    m.ui !== 'none' && (!m.capabilities?.length || m.capabilities.includes('edit'));
export const modeName = (m: ExternalModuleInfo) =>
    m.ui === 'editor'
        ? uiText("标准编辑器")
        : m.ui === 'form'
          ? uiText("内置表单")
          : m.ui === 'none'
            ? uiText("后台模块")
            : uiText("内嵌网页");
export const capabilityNames: Record<string, string> = {
    get edit() { return uiText("编辑"); },
    get inspect() { return uiText("解析"); },
    get files() { return uiText("文件管理"); },
    get convert() { return uiText("转换"); },
    get verify() { return uiText("校验"); },
    get utility() { return uiText("通用工具"); },
    get device() { return uiText("设备工具"); },
};
const normalized = (p: string) => p.toLowerCase().replace(/\\/g, '/');

// A title belongs to a platform. Only an explicit directory mapping groups regional editions.
// A module is a tool, never a game identity. Universal tools do not create phantom games.
export function buildLibrary({
    catalog,
    backups = [],
    added = [],
    profiles = [],
    device,
    recent = [],
}: LibraryOptions): LibraryGame[] {
    const directory = new Map(profiles.map((p) => [editionKey(p.platform, p.titleId), p]));
    const editions = new Map<string, Edition>();
    const names = new Map<string, string>();
    const attached = new Map<string, Set<string>>();
    const universal = new Map<string, ExternalModuleInfo[]>();
    function add(platform: string, titleId: string, name = '') {
        const key = editionKey(platform, titleId);
        let entry = editions.get(key);
        if (!entry) {
            const profile = directory.get(key);
            entry = {
                key,
                platform: platform.toLowerCase(),
                titleId: titleId.trim().toUpperCase(),
                name: profile?.name || '',
                cover: profile?.cover || '',
                hero: profile?.hero || '',
                description: profile?.description || '',
                alias: profile?.alias || '',
                region: profile?.region || '',
                backups: [],
                modules: [],
                onDevice: false,
                lastUsed: 0,
            };
            editions.set(key, entry);
        }
        if (name && name !== titleId && !entry.name) entry.name = name;
        return entry;
    }
    function attach(row: Edition, module: ExternalModuleInfo) {
        let ids = attached.get(row.key);
        if (!ids) {ids = new Set(); attached.set(row.key, ids);}
        if (!ids.has(module.id)) {ids.add(module.id); row.modules.push(module);}
    }
    const byPath = new Map(recent.map((r) => [normalized(r.path), r.openedAt]));
    for (const b of backups) {
        if (!b.titleId?.trim()) continue;
        const row = add(b.platform || 'ps5', b.titleId, b.titleName);
        row.backups.push(b);
        row.lastUsed = Math.max(
            row.lastUsed,
            ...[b.downloadDir, b.importedPath, b.workspacePath].map((path) =>
                path ? byPath.get(normalized(path)) || 0 : 0,
            ),
        );
    }
    for (const x of [
        ...(device?.detectedTitles || []),
        ...(device?.otherTitles || []),
        ...(device?.saves || []).map((s) => ({titleId: s.titleId, name: s.titleName})),
    ]) {
        if (x.titleId) add('ps5', x.titleId, x.name).onDevice = true;
    }
    for (const item of added) if (item.titleId?.trim()) add(item.platform, item.titleId, item.name);
    for (const m of catalog) {
        if (m.pcEditorTitle) attach(add('pc', 'GTA6', 'GTA VI'), m);
        for (const [id, name] of Object.entries(m.gameNames || {}))
            for (const p of m.platforms) names.set(editionKey(p, id), name);
        // Older multi-platform packages use a flat list of PlayStation IDs.
        for (const id of m.titleIds || []) {
            if (!id?.trim()) continue;
            const platforms = /^(GTA6|GTAVI)$/i.test(id) && m.platforms.includes('pc') ? ['pc']
                : /^(PPSA|CUSA)\d{5}$/i.test(id) && m.platforms.includes('ps5') ? ['ps5'] : m.platforms;
            for (const platform of platforms) attach(add(platform, id), m);
        }
        if (!m.titleIds?.length && m.kind === 'external' &&
            (m.workspaceMode === 'required' || m.workspaceMode === 'optional')) {
            for (const platform of new Set(m.platforms)) {
                const tools = universal.get(platform) || [];
                tools.push(m);
                universal.set(platform, tools);
            }
        }
    }
    const grouped = new Map<string, Edition[]>();
    for (const row of editions.values()) {
        const p = directory.get(row.key);
        for (const module of universal.get(row.platform) || []) attach(row, module);
        row.backups.sort((a, b) => asTime(b.createdAt) - asTime(a.createdAt));
        const own = row.modules.find(
            (m) => m.titleIds?.length && m.compatible && (m.coverDataUrl || m.heroDataUrl),
        );
        row.name ||= names.get(row.key) || row.titleId;
        row.cover ||= own?.coverDataUrl || '';
        row.hero ||= own?.heroDataUrl || '';
        const group = p?.seriesKey ? row.platform + ':group:' + p.seriesKey : row.key;
        if (!grouped.has(group)) grouped.set(group, []);
        grouped.get(group)!.push(row);
    }
    const rank = (row: Edition) => row.lastUsed || asTime(row.backups[0]?.createdAt || 0);
    return [...grouped.entries()]
        .map(([id, items]) => {
            items.sort((a, b) => rank(b) - rank(a) || a.key.localeCompare(b.key));
            return {id, editions: items, current: items[0]};
        })
        .sort(
            (a, b) =>
                rank(b.current) - rank(a.current) || a.current.name.localeCompare(b.current.name, language),
        );
}

export const defaultEditor = (edition: Edition, preferred?: string) => {
    const eligible = edition.modules.filter((m) => m.compatible && isEditor(m));
    return eligible.find((m) => m.id === preferred) || eligible.find((m) => m.ui === 'editor') || eligible[0];
};
export const gameMatches = (g: LibraryGame, query: string) =>
    g.editions.some((e) =>
        [e.name, e.alias, e.titleId, e.region, e.platform, ...e.modules.map((m) => m.name)]
            .join(' ')
            .toLowerCase()
            .includes(query.trim().toLowerCase()),
    );

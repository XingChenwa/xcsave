import {previewTheme, type Theme, type ThemeAssets} from './engine';
import {validateImages} from './images';

export type StoreItem = {
    sourceUrl?: string; key: string; id: string; name: string; author: string; version: string;
    description: string; tags: string[]; sha256: string; size: number; format: 'zip' | 'json';
    hasCover: boolean; downloads: number; updatedAt: string;
};
export type StoreTheme = {source: string; assets: ThemeAssets; theme: Theme};

export function compareVersion(a: string, b: string) {
    const left = a.split('.').map(Number), right = b.split('.').map(Number);
    return left[0] - right[0] || left[1] - right[1] || left[2] - right[2];
}

const validLine = (s: unknown, max: number) => typeof s === 'string' && s.trim().length > 0 &&
    Array.from(s).length <= max && !/[\x00-\x1f\u202a-\u202e\u2066-\u2069]/.test(s);
export function storeCatalog(raw: string, _locale?: string) {
    const rows = JSON.parse(raw)?.themes;
    if (!Array.isArray(rows)) throw new Error('themeIntegrity');
    const ids = new Set<string>(), keys = new Set<string>();
    const remote: StoreItem[] = [];
    for (const t of rows) {
        if (!t || t.status !== 'published' || !validLine(t.name, 48) || !validLine(t.author, 48) ||
            typeof t.key !== 'string' || !/^[a-zA-Z0-9_-]{1,128}$/.test(t.key) ||
            typeof t.id !== 'string' || !/^[a-z][a-z0-9._-]{0,63}$/.test(t.id) ||
            typeof t.version !== 'string' || !/^(?:0|[1-9]\d{0,4})(?:\.(?:0|[1-9]\d{0,4})){2}$/.test(t.version) ||
            typeof t.sha256 !== 'string' || !/^[0-9a-f]{64}$/i.test(t.sha256) ||
            !['json','zip'].includes(t.format) || !Number.isSafeInteger(t.size) || t.size <= 0 ||
            t.size > (t.format === 'zip' ? 14 * 1024 * 1024 : 65536) || ids.has(t.id) || keys.has(t.key)) continue;
        ids.add(t.id);
        keys.add(t.key);
        remote.push({
            sourceUrl:typeof t.sourceUrl==='string'?t.sourceUrl:'', key: t.key, id: t.id, name: t.name, author: t.author, version: t.version,
            sha256: t.sha256, size: t.size, format: t.format, hasCover: t.hasCover === true,
            downloads: Number.isSafeInteger(t.downloads) && t.downloads > 0 ? t.downloads : 0,
            updatedAt: typeof t.updatedAt === 'string' && Number.isFinite(Date.parse(t.updatedAt)) ? t.updatedAt : '',
            tags: Array.isArray(t.tags) ? t.tags.filter((tag:unknown) => validLine(tag, 40)).slice(0, 12) : [],
            description: typeof t.description === 'string' ? t.description.slice(0, 2000) : '',
        });
    }
    if (rows.length && !remote.length) throw new Error('themeIntegrity');
    return remote;
}

export async function listStoreThemes(locale?: string) {
    try {
        const {backend} = await import('../api');
        return {items: storeCatalog(await backend.themeStoreCatalog(), locale), online: true};
    } catch {
        return {items: [], online: false};
    }
}

export async function getStoreCover(item: StoreItem): Promise<string> {
    if (!item.hasCover) return '';
    const {backend} = await import('../api');
    return backend.themeStoreCover(item.key);
}

export async function loadStoreTheme(item: StoreItem): Promise<StoreTheme> {
    const {backend} = await import('../api');
    let pkg;
    try {
        pkg = JSON.parse(await backend.themeStorePackage(item.key, item.sha256, item.size, item.format));
    } catch (err) {
        const code = err instanceof Error ? err.message : String(err);
        throw new Error(['themeIntegrity','archive','image'].includes(code) ? code : 'themeNetwork');
    }
    if (typeof pkg?.source !== 'string') throw new Error('themeIntegrity');
    const {source, assets} = pkg;
    await validateImages(assets);
    const theme = previewTheme(source, assets);
    if (theme.id !== item.id || theme.version !== item.version || theme.author !== item.author || theme.name !== item.name)
        throw new Error('themeIntegrity');
    return {theme, assets, source};
}

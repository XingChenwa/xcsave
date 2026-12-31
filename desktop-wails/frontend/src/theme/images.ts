import {isVisualPath} from './visuals';

// Images travel separately from the small manifest. Only decoded, local raster
// images reach a preview or a stylesheet. Never interpret a filename as a URL.
export type ThemeAssets = Record<string, string>;
export type ImageRef = {key: string; paths: string[]};
const MiB = 1024 * 1024;
const MAX_FILE = 4 * MiB;
const MAX_TOTAL = 12 * MiB;
const MAX_IMAGES = 24;
const MAX_ARCHIVE = 14 * MiB;

function mime(path: string) {
    if (!isVisualPath(path)) throw new Error('image');
    const ext = path.slice(path.lastIndexOf('.') + 1).toLowerCase();
    return 'image/' + (ext === 'jpg' ? 'jpeg' : ext);
}

export function placeholders(ref: ImageRef): ThemeAssets {
    if (!/^[a-f0-9]{32}$/.test(ref?.key) || !Array.isArray(ref.paths) ||
        !ref.paths.length || ref.paths.length > MAX_IMAGES) throw new Error('image');
    const names = new Set<string>();
    for (const path of ref.paths) {
        if (typeof path !== 'string' || names.has(path.toLowerCase())) throw new Error('image');
        mime(path);
        names.add(path.toLowerCase());
    }
    return Object.fromEntries(ref.paths.map(path => [path, 'pending']));
}

function encodedFile(file: Blob): Promise<string> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result).split(',')[1]);
        reader.onerror = reader.onabort = () => reject(new Error('storage'));
        reader.readAsDataURL(file);
    });
}

function imageBytes(path: string, url: string) {
    const prefix = 'data:' + mime(path) + ';base64,';
    if (typeof url !== 'string' || !url.startsWith(prefix)) throw new Error('image');
    const body = url.slice(prefix.length);
    if (body.length > Math.ceil(MAX_FILE / 3) * 4) throw new Error('imageSize');
    if (!body || body.length % 4 || /[^A-Za-z0-9+/=]/.test(body)) throw new Error('image');
    let bytes: string;
    try { bytes = atob(body); } catch { throw new Error('image'); }
    if (bytes.length > MAX_FILE) throw new Error('imageSize');
    const kind = bytes.startsWith('\x89PNG\r\n\x1a\n') ? 'png'
        : bytes.startsWith('\xff\xd8\xff') ? 'jpeg'
        : bytes.startsWith('RIFF') && bytes.slice(8, 12) === 'WEBP' ? 'webp' : '';
    if ('image/' + kind !== mime(path)) throw new Error('image');
    return bytes.length;
}

export async function validateImages(assets: ThemeAssets): Promise<void> {
    if (!assets || typeof assets !== 'object' || Array.isArray(assets)) throw new Error('image');
    const paths = Object.keys(assets);
    if (paths.length > MAX_IMAGES) throw new Error('imageSize');
    const names = new Set<string>();
    let total = 0, pixels = 0;
    for (const path of paths) {
        if (names.has(path.toLowerCase())) throw new Error('image');
        names.add(path.toLowerCase());
        const url = assets[path];
        total += imageBytes(path, url);
        if (total > MAX_TOTAL) throw new Error('imageSize');
        const image = new Image();
        try {
            await new Promise<void>((resolve, reject) => {
                image.onload = () => resolve();
                image.onerror = () => reject(new Error('image'));
                image.src = url;
            });
            const area = image.naturalWidth * image.naturalHeight;
            pixels += area;
            if (!area || area > 16_000_000 || pixels > 40_000_000 ||
                Math.max(image.naturalWidth, image.naturalHeight) > 8192) throw new Error('resolution');
            await image.decode().catch(() => { throw new Error('image'); });
        } finally {
            image.onload = image.onerror = null;
            image.removeAttribute('src');
        }
    }
}

export async function addThemeImage(file: File, current: ThemeAssets) {
    if (file.size > MAX_FILE) throw new Error('imageSize');
    const ext = /\.(png|webp|jpe?g)$/i.exec(file.name)?.[0].toLowerCase();
    if (!ext) throw new Error('image');
    const clean = file.name.slice(0, -ext.length).replace(/[^\p{L}\p{N}._ -]/gu, '_').replace(/^[. ]+/, '');
    const base = Array.from(clean).slice(0, 100).join('') || 'picture';
    const names = new Set(Object.keys(current).map(name => name.toLowerCase()));
    let path = 'images/' + base + ext;
    for (let n = 2; names.has(path.toLowerCase()); n++) path = 'images/' + base + '-' + n + ext;
    const assets = {...current, [path]: 'data:' + mime(path) + ';base64,' + await encodedFile(file)};
    await validateImages(assets);
    return {path, assets};
}

function archiveError(err: unknown) {
    const code = err instanceof Error ? err.message : String(err);
    return new Error(code === 'size' ? 'imageSize' : ['image', 'storage'].includes(code) ? code : 'archive');
}

export async function readArchive(file: File): Promise<{source: string; assets: ThemeAssets}> {
    if (file.size > MAX_ARCHIVE) throw new Error('imageSize');
    const {backend} = await import('../api');
    let contents;
    try {
        contents = JSON.parse(await backend.readThemeArchive(await encodedFile(file)));
    } catch (err) { throw archiveError(err); }
    if (typeof contents?.source !== 'string') throw new Error('archive');
    await validateImages(contents.assets);
    return contents;
}

export async function saveArchive(id: string, raw: string, assets: ThemeAssets) {
    await validateImages(assets);
    const {backend} = await import('../api');
    try { return await backend.exportThemeArchive(id, raw, assets); }
    catch (err) { throw archiveError(err); }
}

// Keep the existing synchronous localStorage manifest list small. Every image
// revision gets a new key so that a failed update cannot overwrite the old set.
function imageStore<T>(mode: IDBTransactionMode, operation: (store: IDBObjectStore) => IDBRequest<T>) {
    return new Promise<T>((resolve, reject) => {
        const fail = () => reject(new Error('storage'));
        if (typeof indexedDB === 'undefined') return fail();
        const open = indexedDB.open('xcsave:theme-images', 1);
        open.onupgradeneeded = () => open.result.createObjectStore('images');
        open.onerror = open.onblocked = fail;
        open.onsuccess = () => {
            const db = open.result;
            try {
                const tx = db.transaction('images', mode);
                const request = operation(tx.objectStore('images'));
                tx.oncomplete = () => resolve(request.result);
                tx.onabort = tx.onerror = fail;
            } catch { fail(); }
            finally { db.close(); }
        };
    });
}

export async function storeImages(assets: ThemeAssets): Promise<ImageRef> {
    await validateImages(assets);
    const key = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('');
    await imageStore('readwrite', store => store.add(assets, key));
    return {key, paths: Object.keys(assets)};
}

export async function loadImages(ref: ImageRef): Promise<ThemeAssets> {
    const assets: ThemeAssets = await imageStore('readonly', store => store.get(ref.key));
    if (!assets || ref.paths.length !== Object.keys(assets).length ||
        ref.paths.some(name => !Object.prototype.hasOwnProperty.call(assets, name))) throw new Error('image');
    await validateImages(assets);
    return assets;
}

export async function deleteImages(ref?: ImageRef) {
    if (ref) await imageStore('readwrite', store => store.delete(ref.key));
}

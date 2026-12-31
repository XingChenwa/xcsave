import loadCore from './ui-core.wasm?init';
import {applyVisuals, parseVisuals, type Visuals} from './visuals';
import {deleteImages, loadImages, placeholders, readArchive, saveArchive, storeImages,
    type ImageRef, type ThemeAssets} from './images';
export {addThemeImage, type ThemeAssets} from './images';
export {visualLabel, visualSlots, type VisualSlot, type VisualStyle} from './visuals';
import './theme.css';

export const MAX_THEME_BYTES = 64 * 1024;
export const MAX_THEMES = 16;
const storageKey = 'xcsave:themes:v1';

type Palette = {accent: string; bg: string; panel: string; text: string};
export type Theme = {
    schema: 1;
    id: string;
    name: string;
    author: string;
    version: string;
    light: Palette;
    dark: Palette;
    radius: number;
    font: 'system' | 'serif' | 'mono';
    fontSize: number;
    text: Record<string, Record<string, string>>;
    visuals?: Visuals;
};

type Tokens = Record<string, string>;
type Compiled = {theme: Theme; common: Tokens; light: Tokens; dark: Tokens; images?: ImageRef};
type Snapshot = {installed: Theme[]; active: string; error?: string; trial?:string};
export type ThemeDraft = {source:string; assets:ThemeAssets};
let editorDraft: ThemeDraft | undefined;
let trial: {plugin:Compiled; urls:ThemeAssets} | undefined;
type Core = {
    memory: WebAssembly.Memory;
    buffer(): number;
    compile_theme(length: number): number;
};

const messages: Record<string, [string, string]> = {
    themeNetwork: ['主题暂时无法下载，请检查网络后重试。','Theme unavailable. Check your connection and try again.'],
    themeIntegrity: ['主题包与商店记录不符，请刷新主题商店。','This download does not match its listing. Refresh the theme store.'],
    size: ['主题 JSON 不能超过 64 KiB。', 'Theme JSON must be 64 KiB or smaller.'],
    archive: ['请导入含 theme.json 和 images 图片目录的主题 ZIP。', 'Choose a theme ZIP containing theme.json and the images folder.'],
    image: ['请检查图片是否完整，并使用 PNG、JPG 或 WebP 格式。', 'Check the image file and use PNG, JPG or WebP.'],
    imageSize: ['最多 24 张图，每张不超过 4 MiB，合计不超过 12 MiB。', 'Use up to 24 images, 4 MiB each and 12 MiB total.'],
    resolution: ['图片长边上限 8192 像素，单张上限 1600 万像素，总计上限 4000 万像素。', 'Limit images to 8192 pixels per side, 16 MP each and 40 MP total.'],
    reference: ['主题引用了缺失的图片，请检查 images/ 下的文件名。', 'A referenced image is missing. Check the paths under images/.'],
    visual: ['请检查 visuals 中的区域名、图片设置和样式值。', 'Check the region names, image settings and style values in visuals.'],
    format: ['请检查 JSON 格式、字段名称和必填项。', 'Check the JSON syntax, field names and required fields.'],
    schema: ['仅支持 schema 为 1 的主题。', 'Only schema version 1 is supported.'],
    id: ['主题 ID 须以小写字母开头，最多 64 位，仅含小写字母、数字、点、短横线或下划线。', 'Use up to 64 lowercase letters, digits, dots, dashes or underscores. Start with a letter.'],
    version: ['版本号请使用 1.0.0 这样的三段数字。', 'Use a numeric version such as 1.0.0.'],
    text: ['请检查文案长度，并移除空白项、控制字符和尖括号。', 'Check label lengths. Remove empty labels, control characters and angle brackets.'],
    key: ['部分文案键不支持自定义，请参照示例。', 'Unsupported label key. Check the example theme.'],
    locale: ['文案语言仅支持 zh-CN 和 en。', 'Text supports zh-CN and en only.'],
    color: ['颜色须为六位十六进制值，例如 #1769DC。', 'Use six-digit hex colors such as #1769DC.'],
    contrast: ['请提高文字与背景的对比度，浅色模式用深色文字，深色模式用浅色文字。', 'Increase text contrast. Use dark text in light mode and light text in dark mode.'],
    metrics: ['圆角范围为 0–20，字号范围为 12–16。', 'Radius must be 0–20 and font size 12–16.'],
    font: ['字体仅支持 system、serif 或 mono。', 'Use system, serif or mono for the font.'],
    missing: ['未找到该主题。', 'Theme not found.'],
    limit: ['最多可安装 16 个主题，请先移除一个。', 'Remove a theme before installing more than 16.'],
    storage: ['无法访问本机主题设置，请检查存储空间和权限。', 'Cannot access local theme settings. Check storage space and permissions.'],
    invalid: ['已忽略损坏的本机主题，请重新导入。', 'Invalid saved themes were skipped. Import them again.'],
    core: ['主题引擎未能加载，已保留默认外观。', 'The theme engine could not load. The default appearance is still available.'],
};

export function themeError(error: unknown, locale: string): string {
    const code = error instanceof Error ? error.message : String(error);
    const pair = Object.prototype.hasOwnProperty.call(messages, code) ? messages[code] : messages.format;
    return pair[locale === 'en' ? 1 : 0];
}

let core: Core | undefined;
let startup: Promise<void> | undefined;
let plugins = new Map<string, Compiled>();
let currentImages: ThemeAssets = {};
let imageURLs: ThemeAssets = {};
let generation = 0;
let snapshot: Snapshot = {active: '', installed: []};
const listeners = new Set<() => void>();
const applied = new Set<string>();
const encoder = new TextEncoder();
const decoder = new TextDecoder();

function compile(raw: string, assets: ThemeAssets = {}): Compiled {
    if (!core) throw new Error('core');
    if (raw.length > MAX_THEME_BYTES) throw new Error('size');
    let bytes = encoder.encode(raw);
    if (bytes.length > MAX_THEME_BYTES) throw new Error('size');
    let input;
    try { input = JSON.parse(raw); } catch { throw new Error('format'); }
    // The Rust core owns the palette and text schema. Image locations are
    // checked in the renderer against the files in this particular package.
    let visuals: Visuals | undefined;
    if (input && Object.prototype.hasOwnProperty.call(input, 'visuals')) {
        visuals = parseVisuals(input.visuals, assets);
        delete input.visuals;
        bytes = encoder.encode(JSON.stringify(input));
        if (bytes.length > MAX_THEME_BYTES) throw new Error('size');
    }
    const address = core.buffer();
    new Uint8Array(core.memory.buffer, address, bytes.length).set(bytes);
    const length = core.compile_theme(bytes.length);
    // Compilation can grow Wasm memory, detaching the previous ArrayBuffer.
    const result = core.buffer();
    const json = decoder.decode(new Uint8Array(core.memory.buffer, result, length));
    const value: Compiled | {error: string} = JSON.parse(json);
    if ('error' in value) throw new Error(value.error);
    if (visuals) value.theme.visuals = visuals;
    if (encoder.encode(JSON.stringify(value.theme)).length > MAX_THEME_BYTES) throw new Error('size');
    return value;
}

function currentPlugin() {
    return trial?.plugin ?? plugins.get(snapshot.active);
}

function applyAppearance() {
    const root = document.documentElement;
    const plugin = currentPlugin();
    const dark = root.dataset.theme === 'dark';
    applyVisuals(plugin?.theme.visuals, trial?.urls ?? imageURLs, dark, dark ? plugin?.theme.dark : plugin?.theme.light);
    if (!plugin) {
        for (const name of applied) root.style.removeProperty(name);
        applied.clear();
        delete root.dataset.themePlugin;
        return;
    }
    root.dataset.themePlugin = plugin.theme.id;
    const colors = root.dataset.theme === 'dark' ? plugin.dark : plugin.light;
    // All names and values originate from Rust's fixed token set.
    for (const [name, value] of Object.entries({...plugin.common, ...colors})) {
        root.style.setProperty(name, value);
        applied.add(name);
    }
}

function objectURLs(assets: ThemeAssets) {
    const urls: ThemeAssets = {};
    for (const [path, url] of Object.entries(assets)) {
        const data = atob(url.slice(url.indexOf(',') + 1));
        const bytes = new Uint8Array(data.length);
        for (let i = 0; i < data.length; i++) bytes[i] = data.charCodeAt(i);
        urls[path] = URL.createObjectURL(new Blob([bytes], {type: url.slice(5, url.indexOf(';'))}));
    }
    return urls;
}

function publish(next: Map<string, Compiled>, active: string, error?: string, assets: ThemeAssets = {}) {
    const installed = Array.from(next.values(), item => item.theme);
    const previous = plugins.get(snapshot.active)?.images?.key;
    const changed = previous !== next.get(active)?.images?.key;
    if (snapshot.active === active && snapshot.error === error &&
        !changed && installed.every(theme => plugins.get(theme.id)?.images?.key === next.get(theme.id)?.images?.key) &&
        JSON.stringify(snapshot.installed) === JSON.stringify(installed)) return;
    const oldURLs = imageURLs;
    if (changed) {
        currentImages = assets;
        imageURLs = objectURLs(assets);
    }
    plugins = next;
    snapshot = {active, installed, error};
    applyAppearance();
    if (changed) Object.values(oldURLs).forEach(url => URL.revokeObjectURL(url));
    listeners.forEach(listener => listener());
}

async function restore() {
    const ticket = ++generation;
    let raw: string | null;
    try {
        raw = localStorage.getItem(storageKey);
    } catch {
        publish(new Map(), '', 'storage');
        return;
    }
    const next = new Map<string, Compiled>();
    if (!raw) return publish(next, '');
    let saved;
    try {
        if (raw.length > (MAX_THEMES + 2) * MAX_THEME_BYTES) throw new Error('size');
        saved = JSON.parse(raw);
        if (!Array.isArray(saved?.installed) || saved.installed.length > MAX_THEMES ||
            typeof saved.active !== 'string') throw new Error('format');
    } catch {
        publish(next, '', 'invalid');
        return;
    }
    let error: string | undefined;
    // Never persist or reuse compiled CSS. Revalidate even after a restart.
    for (const manifest of saved.installed) {
        try {
            const ref = saved.images && Object.prototype.hasOwnProperty.call(saved.images, manifest.id)
                ? saved.images[manifest.id] as ImageRef : undefined;
            const plugin = compile(JSON.stringify(manifest), ref ? placeholders(ref) : {});
            if (ref) plugin.images = ref;
            if (next.has(plugin.theme.id)) throw new Error('duplicate');
            next.set(plugin.theme.id, plugin);
        } catch {
            error = 'invalid';
        }
    }
    // Retired presets used a reserved @ prefix. Keep all imported packages
    // and quietly use the default appearance for that legacy preference.
    const selected = saved.active.startsWith('@') ? '' : saved.active;
    const active = next.has(selected) ? selected : '';
    const ref = next.get(active)?.images;
    try {
        const assets = ref ? await loadImages(ref) : {};
        if (ticket === generation) publish(next, active, selected === active ? error : 'invalid', assets);
    } catch {
        if (ticket === generation) publish(next, '', 'invalid');
    }
}

async function start() {
    try {
        const instance = await loadCore();
        core = instance.exports as unknown as Core;
    } catch {
        publish(new Map(), '', 'core');
        return;
    }
    await restore();
    new MutationObserver(applyAppearance).observe(document.documentElement, {attributeFilter: ['data-theme']});
    window.addEventListener('storage', event => {
        if (event.key === storageKey || event.key === null) restore();
    });
}

export function initThemes(): Promise<void> {
    return startup ??= start();
}

export function watchThemes(listener: () => void): () => void {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
}

export function getThemes(): Snapshot {
    return snapshot;
}

export function previewTheme(raw: string, assets?: ThemeAssets): Theme {
    return compile(raw, assets).theme;
}

// Give edited copies a new ID to preserve the original.
export function copyDraft({source, assets}: ThemeDraft, language: string): ThemeDraft {
    const raw = JSON.parse(source);
    const suffix = language === 'en' ? ' (copy)' : ' · 副本';
    raw.name = Array.from(String(raw.name).trim()).slice(0,48-suffix.length).join('') + suffix;
    raw.id = 'local.' + Array.from(crypto.getRandomValues(new Uint8Array(10)), n=>n.toString(16).padStart(2,'0')).join('');
    raw.version = '1.0.0';
    const pretty = JSON.stringify(raw, null, 2);
    return {source:encoder.encode(pretty).length <= MAX_THEME_BYTES ? pretty : JSON.stringify(raw), assets:{...assets}};
}
export function queueThemeDraft(draft: ThemeDraft) {
    editorDraft = draft;
}
export function takeThemeDraft() {
    const draft = editorDraft;
    editorDraft = undefined;
    return draft;
}

// Trial state lives only in memory. Installed themes and their stored images
// remain untouched, even if the window closes during a trial.
export function startThemeTrial(draft: ThemeDraft) {
    const plugin = compile(draft.source, draft.assets);
    const urls = objectURLs(draft.assets);
    if (trial) Object.values(trial.urls).forEach(url => URL.revokeObjectURL(url));
    trial = {plugin, urls};
    queueThemeDraft(draft);
    snapshot = {...snapshot, trial:plugin.theme.name};
    applyAppearance();
    listeners.forEach(listener => listener());
}
export function stopThemeTrial() {
    if (!trial) return;
    const urls = trial.urls;
    trial = undefined;
    snapshot = {...snapshot, trial:undefined};
    applyAppearance();
    Object.values(urls).forEach(url => URL.revokeObjectURL(url));
    listeners.forEach(listener => listener());
}

export async function readThemeFile(file: File) {
    if (/\.zip$/i.test(file.name)) return readArchive(file);
    if (file.size > MAX_THEME_BYTES) throw new Error('size');
    return {source: await file.text(), assets: {} as ThemeAssets};
}

export async function exportThemeFile(raw: string, assets: ThemeAssets) {
    const id = previewTheme(raw, assets).id;
    return saveArchive(id, raw, {...assets});
}

export async function getThemeAssets(id: string) {
    if (id === snapshot.active) return {...currentImages};
    const ref = plugins.get(id)?.images;
    return ref ? loadImages(ref) : {};
}

function commit(next: Map<string, Compiled>, active: string, assets?: ThemeAssets) {
    if (!core) throw new Error('core');
    const installed = Array.from(next.values(), item => item.theme);
    const images = Object.fromEntries(Array.from(next).filter(([, item]) => item.images).map(([id, item]) => [id, item.images]));
    try {
        localStorage.setItem(storageKey, JSON.stringify({active, installed, images}));
    } catch {
        throw new Error('storage');
    }
    publish(next, active, undefined, assets);
}

export function installTheme(raw: string, images: ThemeAssets = {}): Promise<void> {
    const assets = {...images};
    const plugin = compile(raw, assets);
    const id = plugin.theme.id;
    if (!plugins.has(id) && plugins.size >= MAX_THEMES) throw new Error('limit');
    const ticket = ++generation;
    const previous = plugins.get(id)?.images;
    const finish = (ref?: ImageRef) => {
        if (ticket !== generation) throw new Error('storage');
        plugin.images = ref;
        commit(new Map(plugins).set(id, plugin), id, assets);
        return deleteImages(previous).catch(() => {});
    };
    if (!Object.keys(assets).length) return finish();
    return storeImages(assets).then(async ref => {
        try { await finish(ref); }
        catch (error) {
            await deleteImages(ref).catch(() => {});
            throw error;
        }
    });
}

export function activateTheme(id: string): Promise<void> {
    if (id && !plugins.has(id)) throw new Error('missing');
    const ticket = ++generation;
    if (id === snapshot.active && !snapshot.error) return Promise.resolve();
    const ref = plugins.get(id)?.images;
    if (ref) return loadImages(ref).then(assets => {
        if (ticket === generation) commit(plugins, id, assets);
    });
    commit(plugins, id);
    return Promise.resolve();
}

export function removeTheme(id: string): Promise<void> {
    const next = new Map(plugins);
    if (!next.delete(id)) throw new Error('missing');
    ++generation;
    const ref = plugins.get(id)?.images;
    commit(next, snapshot.active === id ? '' : snapshot.active);
    return deleteImages(ref);
}

export function themeText(key: string, locale: string, fallback: string): string {
    const override = currentPlugin()?.theme.text[locale]?.[key];
    return typeof override === 'string' ? override : fallback;
}

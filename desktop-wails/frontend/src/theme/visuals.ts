// Only these selectors and properties can be painted by a theme. In particular,
// theme files cannot target dialogs, change hit testing, or supply CSS or URLs.
const surfaces = {
    background: ['工作区背景', 'Workspace', '.app-body'],
    sidebar: ['侧栏', 'Sidebar', '.app-sidebar.nav-rail'],
    topbar: ['顶栏', 'Top bar', '.studio-topbar.nav-titlebar'],
    logo: ['品牌图标', 'Brand icon', '.nav-rail .side-brand .brand-visual'],
    hero: ['工作台横幅', 'Dashboard banner', '.desk .landscape'],
    card: ['通用卡片', 'Cards', '.app-content :is(.studio-card,.desk-card)'],
    button: ['通用按钮', 'Buttons', '.app-content button.btn:not(.danger)'],
    active: ['选中导航', 'Active navigation', '.nav-rail .side-nav .side-item.is-active'],
    search: ['搜索框', 'Search box', '.studio-topbar .studio-search'],
    primary: ['主要按钮', 'Primary buttons', '.app-content button.btn.primary:not(.danger)'],
    'workbench.device': ['主机与存储', 'Console and storage', '.desk .desk-card.device'],
    'workbench.history': ['最近存档', 'Recent saves', '.desk .desk-card.history'],
    'workbench.quick': ['快捷操作', 'Quick actions', '.desk .desk-card.quick'],
    'workbench.editors': ['我的编辑器', 'My editors', '.desk .desk-card.editors'],
} as const;
const icons = {
    'nav.workbench': ['工作台', 'Dashboard'],
    'nav.library': ['游戏库', 'Game library'],
    'nav.saves': ['存档库', 'Saves'],
    'nav.pc': ['PC 存档', 'PC saves'],
    'nav.community': ['存档分享', 'Community'],
    'nav.devices': ['设备', 'Devices'],
    'nav.store': ['模块商店', 'Module store'],
    'nav.themes': ['主题商店', 'Theme store'],
    'nav.modules': ['模块管理', 'Modules'],
    'nav.developer': ['开发者接入', 'Developer'],
    'nav.updates': ['软件更新', 'Updates'],
    'nav.settings': ['设置', 'Settings'],
} as const;

export type VisualSlot = keyof typeof surfaces | keyof typeof icons;
export const visualSlots: readonly VisualSlot[] = Object.freeze(Object.keys({...surfaces, ...icons}) as VisualSlot[]);
export function visualLabel(slot: VisualSlot, locale: string): string {
    const en = locale === 'en';
    if (isIcon(slot)) return en ? icons[slot][1] + ' icon' : icons[slot][0] + '图标';
    return surfaces[slot][en ? 1 : 0];
}
function isIcon(slot: VisualSlot): slot is keyof typeof icons {
    return Object.prototype.hasOwnProperty.call(icons, slot);
}

export type VisualLayer = {
    image?: string;
    darkImage?: string;
    fit?: 'cover' | 'contain' | 'stretch' | 'tile' | 'original';
    opacity?: number;
    x?: number;
    y?: number;
    scale?: number;
};
export type VisualStyle = VisualLayer & {
    color?: string;
    darkColor?: string;
    text?: string;
    darkText?: string;
    border?: string;
    darkBorder?: string;
    radius?: number;
    shadow?: 'none' | 'soft' | 'raised';
    fillOpacity?: number;
    blur?: number;
    brightness?: number;
    contrast?: number;
    saturation?: number;
    layout?: 'classic' | 'wide';
    align?: 'left' | 'right';
    layers?: VisualLayer[];
};
export type Visuals = Partial<Record<VisualSlot, VisualStyle>>;
type Properties = Record<string, string>;

const shadows = {
    none: 'none',
    soft: '0 3px 14px rgba(9,26,57,.10)',
    raised: '0 10px 26px rgba(9,26,57,.21)',
};
const fits = {cover: 'cover', contain: 'contain', stretch: '100% 100%', tile: 'auto', original: 'auto'};

export function isVisualPath(path: unknown): path is string {
    return typeof path === 'string' && path.startsWith('images/') && Array.from(path).length <= 128 &&
        /^images\/[\p{L}\p{N}_-][\p{L}\p{N} _.-]*\.(?:png|jpe?g|webp)$/iu.test(path);
}

function check(test: unknown, code = 'visual'): asserts test {
    if (!test) throw new Error(code);
}
function object(value: unknown): asserts value is Record<string, unknown> {
    check(value && typeof value === 'object' && !Array.isArray(value) &&
        (Object.getPrototypeOf(value) === Object.prototype || Object.getPrototypeOf(value) === null));
}
function validateStyle(style: unknown, assets: Record<string, string>, nested = false, hero = false): asserts style is VisualStyle {
    object(style);
    if (nested) check(style.image || style.darkImage);
    for (const [key, value] of Object.entries(style)) {
        switch (key) {
            case 'image': case 'darkImage':
                check(isVisualPath(value) && Object.prototype.hasOwnProperty.call(assets, value), 'reference');
                break;
            case 'fit':
                check(typeof value === 'string' && Object.prototype.hasOwnProperty.call(fits, value));
                break;
            case 'x': case 'y': case 'opacity': case 'scale': case 'radius': {
                check(!(nested && key === 'radius') && typeof value === 'number' && Number.isInteger(value));
                check(key === 'scale' ? value >= 10 && value <= 300 : value >= 0 && value <= (key === 'radius' ? 48 : 100));
                break;
            }
            case 'color': case 'darkColor': case 'border': case 'darkBorder': case 'text': case 'darkText':
                check(!nested && typeof value === 'string' && /^#[\da-f]{6}$/i.test(value));
                break;
            case 'shadow':
                check(!nested && typeof value === 'string' && Object.prototype.hasOwnProperty.call(shadows, value));
                break;
            case 'blur': case 'brightness': case 'contrast': case 'saturation': case 'fillOpacity':
                check(!nested && typeof value === 'number' && Number.isInteger(value));
                check(value >= (key === 'contrast' || key === 'brightness' ? 20 : 0)
                    && value <= (key === 'blur' ? 24 : key === 'fillOpacity' ? 100 : 200));
                break;
            case 'layout':
                check(hero && (value === 'classic' || value === 'wide'));
                break;
            case 'align':
                check(hero && (value === 'left' || value === 'right'));
                break;
            case 'layers':
                check(!nested && Array.isArray(value) && value.length <= 3);
                for (const layer of value) validateStyle(layer, assets, true);
                break;
            default: throw new Error('visual');
        }
    }
}

export function parseVisuals(raw: unknown, assets: Record<string, string>): Visuals {
    if (raw === undefined) return {};
    object(raw);
    const out: Visuals = {};
    for (const [slot, style] of Object.entries(raw)) {
        check(visualSlots.includes(slot as VisualSlot));
        validateStyle(style, assets, false, slot === 'hero');
        out[slot as VisualSlot] = style;
    }
    return out;
}

// The editor preview and the application share all painting defaults.
export function visualSurfaceStyle(style: VisualStyle = {}, dark: boolean, base?: string): Properties {
    const props: Properties = {};
    const color = dark ? style.darkColor ?? style.color : style.color;
    const border = dark ? style.darkBorder ?? style.border : style.border;
    const text = dark ? style.darkText ?? style.text : style.text;
    if (text) props.color = text;
    const fill = color ?? (style.fillOpacity != null ? base : undefined);
    if (fill) props['background-color'] = style.fillOpacity == null ? fill :
        fill + Math.round(style.fillOpacity * 255 / 100).toString(16).padStart(2,'0');
    if (border) props.border = '1px solid ' + border;
    if (style.radius != null) props['border-radius'] = style.radius + 'px';
    if (style.shadow) props['box-shadow'] = shadows[style.shadow];
    return props;
}

export function imageEffects(style?: VisualStyle): Properties {
    if (!style || !(style.blur || style.brightness != null || style.contrast != null || style.saturation != null)) return {};
    return {filter: 'blur(' + (style.blur ?? 0) + 'px) brightness(' + (style.brightness ?? 100)
        + '%) contrast(' + (style.contrast ?? 100) + '%) saturate(' + (style.saturation ?? 100) + '%)'};
}

export function baseFill(slot: VisualSlot, palette?: {accent:string; bg:string; panel:string}) {
    if (slot === 'hero') return '#143462';
    if (slot === 'background') return palette?.bg;
    if (slot === 'active' || slot === 'primary') return palette?.accent;
    return palette?.panel;
}

export function visualLayers(style: VisualStyle = {}, urls: Record<string, string>, dark: boolean): Properties[] {
    const out: Properties[] = [];
    for (const layer of [style, ...style.layers ?? []]) {
        const key = dark ? layer.darkImage ?? layer.image : layer.image;
        const url = key && urls[key];
        if (!url || layer.opacity === 0) continue;
        // The asset store is the sole source of URLs. Never interpolate paths
        // or user-provided URLs, even if a manifest was modified after import.
        if (!/^blob:[\w.\/:-]+$/.test(url) && !/^data:image\/(?:png|jpeg|webp);base64,[a-zA-Z0-9+/]+=*$/.test(url)) continue;
        out.push({
            'background-image': 'url("' + url + '")',
            'background-position': (layer.x ?? 50) + '% ' + (layer.y ?? 50) + '%',
            'background-size': layer.scale ? layer.scale + '% auto' : fits[layer.fit ?? 'cover'],
            'background-repeat': layer.fit === 'tile' ? 'repeat' : 'no-repeat',
            opacity: String((layer.opacity ?? 100) / 100),
        });
    }
    return out;
}

// WebView2 and WKWebView both support the prefixed cross-fade function.
// It applies alpha to each stacked image without fading adjacent text.
const clearPixel = 'url("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVR42mNgAAIAAAUAAen63NgAAAAASUVORK5CYII=")';
function paint(images: Properties[]): Properties {
    if (images.length === 1) return images[0];
    const topFirst = images.slice().reverse();
    const merged: Properties = {opacity: '1'};
    for (const name of ['background-image', 'background-size', 'background-repeat', 'background-position']) {
        merged[name] = topFirst.map(layer => name !== 'background-image' || layer.opacity === '1'
            ? layer[name] : '-webkit-cross-fade(' + clearPixel + ',' + layer[name] + ',' + layer.opacity + ')').join(',');
    }
    return merged;
}

let sheet: HTMLStyleElement | undefined;
export function applyVisuals(visuals: Visuals | undefined, urls: Record<string, string>, dark: boolean, palette?: {accent:string;bg:string;panel:string}): void {
    sheet?.remove();
    sheet = undefined;
    if (typeof document !== 'undefined' && document.documentElement) {
        const root = document.documentElement.dataset;
        if (visuals?.hero?.layout === 'wide') root.themeLayout = 'wide';
        else delete root.themeLayout;
    }
    if (!visuals || !Object.keys(visuals).length) return;
    const rules: string[] = [];
    const add = (selector: string, props: Properties) => {
        const body = Object.entries(props).map(([key, value]) => key + ':' + value + ' !important').join(';');
        if (body) rules.push(selector + '{' + body + '}');
    };
    // Use a fixed order so individual card and button styles win over general
    // rules, independent of how the theme JSON was formatted.
    for (const slot of visualSlots) {
        const style = visuals[slot];
        if (!style) continue;
        const icon = isIcon(slot);
        const target = icon ? '.nav-rail [data-theme-icon="' + slot.slice(4) + '"]' : surfaces[slot][2];
        const sel = ':root[data-theme-plugin] .app-frame ' + target + ':not(:is([role="dialog"],[role="alertdialog"]) *)';
        const props = visualSurfaceStyle(style, dark, baseFill(slot, palette));
        if (slot === 'hero' && style.align === 'right') {
            props['align-items'] = 'flex-end';
            props['text-align'] = 'right';
        }
        if (props.color && slot === 'sidebar') {
            add(sel + ' :is(.side-wordmark,.side-section-label,.side-item:not(.is-active):not(:hover))', {color: props.color});
        }
        if (props.color && slot === 'hero') {
            add(sel + ' > :is(h2,p,span)', {color: props.color});
        }
        const layers = visualLayers(style, urls, dark);
        if (slot === 'background' && layers.length) {
            // Keep page headings readable against patterned wallpapers.
            add(sel + '::before', {
                content: '""', position: 'absolute', inset: '0 0 auto', height: '260px',
                'pointer-events': 'none', 'z-index': '-1',
                background: 'linear-gradient(var(--bg) 0%, var(--bg) 49%, transparent 100%)',
                opacity: '0.56',
            });
            if (visuals.card?.fillOpacity != null && visuals.card.fillOpacity < 100) {
                add(sel + ' :is(.desk-card,.settings-card)', {
                    '-webkit-backdrop-filter': 'blur(6px)', 'backdrop-filter': 'blur(6px)',
                });
            }
        }
        if (slot === 'logo') Object.assign(props, {display: 'grid', flex: 'none', 'border-radius': props['border-radius'] ?? 'var(--radius-lg)'});
        if (slot === 'hero' && (layers.length || props['background-color'])) {
            props['background-image'] = 'none';
            props.position = 'relative';
            props.isolation = 'isolate';
            add(sel + '::before', {
                content: '""', position: 'absolute', inset: '0', 'border-radius': 'inherit',
                'pointer-events': 'none', 'z-index': '-1',
                background: 'linear-gradient(' + (style.align === 'right' ? '270' : '90') + 'deg,#06142fdb,#06142fb3 37%,#06142f44 80%,#06142f14)',
            });
        }
        if (layers.length) {
            props.position = 'relative';
            props.isolation = 'isolate';
            add(sel + '::after', {
                content: '""', position: 'absolute', inset: '0', 'border-radius': 'inherit',
                'pointer-events': 'none', 'z-index': '-2', ...paint(layers), ...imageEffects(style),
                ...(style.blur ? {'clip-path':'inset(0 round ' + (style.radius ?? 0) + 'px)'} : {}),
            });
            if (icon || slot === 'logo') add(sel + (icon ? ' > svg' : ' > img'), {visibility: 'hidden'});
        }
        add(sel, props);
    }
    if (!rules.length) return;
    sheet = document.createElement('style');
    sheet.dataset.themeVisuals = '';
    sheet.textContent = rules.join('\n');
    document.head.appendChild(sheet);
}

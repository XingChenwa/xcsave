import {ref} from 'vue';
import {language, uiText} from '../../i18n';
import type {RailKey} from '../../lib/routes';
import {themeText} from '../../theme/engine';

export type NavKey = Exclude<RailKey, 'account'> | 'store' | 'modules' | 'developer';

const baseLabels: Record<NavKey, string> = {
    workbench: '工作台',
    library: '游戏库',
    saves: '存档库',
    pc: 'PC 存档',
    community: '存档分享',
    devices: '设备',
    'guided-save': '引导式存档',
    store: '模块商店',
    themes: '主题商店',
    modules: '模块管理',
    developer: '开发者接入',
    updates: '软件更新',
    settings: '设置',
};

export function navLabel(key: NavKey) {
    return themeText('nav.' + key, language, uiText(baseLabels[key]));
}

// Only the first crumb represents a navigation item. Preserve game titles and user content.
export function firstCrumbLabel(label: string) {
    const key = (Object.keys(baseLabels) as NavKey[]).find(k => uiText(baseLabels[k]) === label);
    return key ? navLabel(key) : label;
}

const railPreference = 'xcsave:sidebar-collapsed';
export const collapsed = ref(false);
try {
    collapsed.value = localStorage.getItem(railPreference) === '1';
} catch { /* Storage is optional in the preview. */ }

export function toggleRail() {
    collapsed.value = !collapsed.value;
    try {
        localStorage.setItem(railPreference, collapsed.value ? '1' : '0');
    } catch { /* Keep the in-memory choice when storage is unavailable. */ }
}

export type RailSlots = {support: HTMLElement; avatar: HTMLElement};
export type RailModel = {
    active: NavKey | 'account';
    select: (key: NavKey) => void;
    account: () => void;
    name?: string;
    signedIn: boolean;
    badges: Partial<Record<NavKey, number>>;
    status: Partial<Record<NavKey, string>>;
    mount: (targets: RailSlots) => void;
};

export type Crumb = {label: string; onClick?: () => void};
export type TitlebarSlots = {tasks: HTMLElement; controls: HTMLElement};
export type TitlebarModel = {
    crumbs: Crumb[];
    searchKey: string;
    search?: () => void;
    mode: 'system' | 'light' | 'dark';
    themeTitle: string;
    cycle: () => void;
    mount: (targets: TitlebarSlots) => void;
};

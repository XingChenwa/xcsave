import messages from './en.json';
import {useSyncExternalStore} from 'react';
import {isMac} from './lib/platform';

export function languageFor(locale: string) {
    return /^zh(?:-|_|$)/i.test(locale) ? 'zh-CN' : 'en';
}

export type LanguageMode = 'system' | 'zh-CN' | 'en';
const preferenceKey = 'xcsave:language';

export function readLanguageMode(): LanguageMode {
    try {
        const value = localStorage.getItem(preferenceKey);
        if (value === 'zh-CN' || value === 'en') return value;
    } catch { /* Storage may be disabled in a preview. */ }
    return 'system';
}

export function saveLanguageMode(mode: LanguageMode) {
    if (mode === 'system') localStorage.removeItem(preferenceKey);
    else localStorage.setItem(preferenceKey, mode);
    const next = mode === 'system' ? systemLanguage : mode;
    if (next === language) return;
    language = next;
    updateDocument();
    listeners.forEach(notify => notify());
}

export const systemLanguage = languageFor(typeof document === 'undefined' || typeof navigator === 'undefined'
    ? 'zh' : navigator.languages?.[0] || navigator.language || 'zh');
const initialMode = readLanguageMode();
export let language = initialMode === 'system' ? systemLanguage : initialMode;
const listeners = new Set<() => void>();
function subscribe(notify: () => void) {
    listeners.add(notify);
    return () => { listeners.delete(notify); };
}

export function useLanguage() {
    return useSyncExternalStore(subscribe, () => language, () => language);
}

function updateDocument() {
    if (typeof document === 'undefined') return;
    document.documentElement.lang = language;
    document.title = language === 'en' ? 'xcsave · Save Manager' : 'xcsave · 存档工作台';
}
updateDocument();

export function uiText(source: string): string {
    if (language !== 'en' && !(isMac && source.includes('Ctrl'))) return source;
    const key = source.trim();
    const value = (messages as Record<string, string>)[key];
    if (typeof value !== 'string') return source;
    const text = language === 'en' ? source.replace(key, () => value) : source;
    // Only localised, built-in labels can carry keyboard hints. Never
    // rewrite filenames, module text or a user's custom theme strings.
    return isMac && key.includes('Ctrl')
        ? text.replace(/Ctrl\s*\+\s*Shift\s*\+\s*/g, '⇧⌘').replace(/Ctrl\s*\+\s*/g, '⌘')
        : text;
}

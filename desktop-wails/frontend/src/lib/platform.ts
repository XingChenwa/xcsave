// The host identifies the actual target. In a Vite preview WKWebView's
// environment is absent, so derive the keyboard layout from the browser.
export function desktopPlatform(os?: string, platform = '', userAgent = '') {
    if (os) return os;
    if (/Android/i.test(userAgent)) return 'android';
    if (/iPhone|iPad|iPod/i.test(userAgent) || (/^Mac/i.test(platform) && globalThis.navigator?.maxTouchPoints > 1)) return 'ios';
    if (/^Mac/i.test(platform) || /Macintosh/.test(userAgent)) return 'darwin';
    if (/^Win/i.test(platform) || /Windows NT/.test(userAgent)) return 'windows';
    return 'other';
}

const host = typeof window === 'undefined' ? undefined :
    (window as Window & {_wails?: {environment?: {OS?: string}}})._wails?.environment;
export const platform = desktopPlatform(host?.OS, globalThis.navigator?.platform, globalThis.navigator?.userAgent);
export const isMac = platform === 'darwin';
export const pcSavesEnabled = !isMac;
export const isMobile = platform === 'android' || platform === 'ios';
export const shortcutKey = isMac ? '⌘' : 'Ctrl';
export const shiftKey = isMac ? '⇧' : 'Shift';
export const shortcutChoices = isMac ? 'kjlgyb' : 'kjmlgyb';

type Modifiers = Pick<KeyboardEvent, 'ctrlKey' | 'metaKey' | 'altKey'>;
export function hasShortcutModifier(event: Modifiers) {
    if (event.altKey) return false;
    // Control+K and Control+Y are text editing commands on macOS.
    return isMac ? event.metaKey && !event.ctrlKey : event.ctrlKey || event.metaKey;
}

export function editingText(target: EventTarget | null) {
    return target instanceof HTMLElement && (
        target.isContentEditable || !!target.closest('input,textarea,[role="combobox"],[role="textbox"]')
    );
}

export function canRunInstaller(artifactType?: string) {
    return platform === 'windows' && artifactType === 'installer';
}

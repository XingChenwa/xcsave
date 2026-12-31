import {uiText} from '../i18n';
import {useCallback, useEffect, useLayoutEffect, useMemo, useState} from 'react';
import type {ThemeMode} from '../types';

const STORAGE_KEY = 'xcsave.beta.theme';
const MODES: ThemeMode[] = ['system', 'light', 'dark'];

function storedMode(): ThemeMode {
    try {
        const value = window.localStorage.getItem(STORAGE_KEY);
        if (value === 'light' || value === 'dark' || value === 'system') return value;
    } catch {
        // localStorage can be unavailable under hardened WebView policies.
    }
    return 'system';
}

const modeLabel: Record<ThemeMode, string> = {
    get system() { return uiText("跟随系统"); },
    get light() { return uiText("浅色"); },
    get dark() { return uiText("深色"); },
};

/**
 * Appearance preference persisted in localStorage. "system" follows the OS
 * color scheme live; the resolved theme is written to <html data-theme>.
 */
export function useTheme() {
    const [mode, setMode] = useState<ThemeMode>(storedMode);
    const [prefersDark, setPrefersDark] = useState(
        () => window.matchMedia('(prefers-color-scheme: dark)').matches,
    );

    useEffect(() => {
        const query = window.matchMedia('(prefers-color-scheme: dark)');
        const onChange = (event: MediaQueryListEvent) => setPrefersDark(event.matches);
        query.addEventListener('change', onChange);
        return () => query.removeEventListener('change', onChange);
    }, []);

    const resolved = mode === 'system' ? (prefersDark ? 'dark' : 'light') : mode;

    // Apply the resolved theme before paint so a dark-mode window never flashes light.
    useLayoutEffect(() => {
        const root = document.documentElement;
        root.dataset.theme = resolved;
        root.style.colorScheme = resolved;
    }, [resolved]);

    useEffect(() => {
        try {
            window.localStorage.setItem(STORAGE_KEY, mode);
        } catch {
            // Persisting the preference is a convenience, never a requirement.
        }
    }, [mode]);

    const cycle = useCallback(() => {
        setMode((previous) => MODES[(MODES.indexOf(previous) + 1) % MODES.length]);
    }, []);

    const next = useMemo(() => MODES[(MODES.indexOf(mode) + 1) % MODES.length], [mode]);

    return {mode, resolved, setMode, cycle, label: modeLabel[mode], nextLabel: modeLabel[next]};
}

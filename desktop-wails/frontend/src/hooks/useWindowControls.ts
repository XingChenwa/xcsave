import {preferences} from '../features/desktop/PersonalSettings';
import {useCallback, useEffect, useState} from 'react';
import {Window as WailsWindow} from '@wailsio/runtime';
import {allowModuleExit} from '../features/module-ui/sessionState';

export function hasNativeWindowRuntime(): boolean {
    if (typeof window === 'undefined') return false;
    const runtime = window as typeof window & {
        _wails?: {flags?: Record<string, unknown>};
        chrome?: {webview?: unknown};
    };
    return Boolean(runtime._wails?.flags || runtime.chrome?.webview);
}

export function isInteractiveWindowTarget(target: EventTarget | null): boolean {
    return (
        target instanceof Element &&
        Boolean(target.closest('button, a, input, select, textarea, [role="button"], [data-window-no-drag]'))
    );
}

export type WindowControlsModel = {
    available: boolean;
    maximized: boolean;
    minimize: () => void;
    toggleMaximise: () => void;
    close: () => void;
};

/**
 * The Wails drag region consumes mouse events in the topbar, so React's
 * onDoubleClick never fires there. Detect the gesture in the capture phase
 * before the drag handler sees it.
 */
export function useTitlebarDoubleClick(controls: WindowControlsModel, selector = '[data-window-drag]') {
    const {available, toggleMaximise} = controls;
    useEffect(() => {
        if (!available) return;
        let lastTime = 0;
        let lastX = 0;
        let lastY = 0;
        const onPointerDown = (event: PointerEvent) => {
            if (event.button !== 0 || event.pointerType === 'touch') return;
            const target = event.target;
            if (
                !(target instanceof Element) ||
                !target.closest(selector) ||
                isInteractiveWindowTarget(target)
            ) {
                return;
            }
            const now = performance.now();
            const isDouble =
                now - lastTime < 450 &&
                Math.abs(event.clientX - lastX) < 8 &&
                Math.abs(event.clientY - lastY) < 8;
            if (isDouble) {
                lastTime = 0;
                toggleMaximise();
                return;
            }
            lastTime = now;
            lastX = event.clientX;
            lastY = event.clientY;
        };
        window.addEventListener('pointerdown', onPointerDown, true);
        return () => window.removeEventListener('pointerdown', onPointerDown, true);
    }, [available, selector, toggleMaximise]);
}

/**
 * Custom titlebar controls for the frameless Wails window. Browser previews
 * hide the controls because there is no native window to control.
 */
export function useWindowControls(enabled = true): WindowControlsModel {
    const [runtime, setRuntime] = useState(hasNativeWindowRuntime);
    const [maximized, setMaximized] = useState(false);
    const available = enabled && runtime;

    useEffect(() => {
        if (runtime || !enabled) return;
        const timer = window.setInterval(() => {
            if (hasNativeWindowRuntime()) {
                setRuntime(true);
                window.clearInterval(timer);
            }
        }, 250);
        const stop = window.setTimeout(() => window.clearInterval(timer), 5000);
        return () => {
            window.clearInterval(timer);
            window.clearTimeout(stop);
        };
    }, [enabled, runtime]);

    const refresh = useCallback(async () => {
        if (!available) return;
        try {
            setMaximized(await WailsWindow.IsMaximised());
        } catch {
            // Window may be closing or the runtime may be unavailable.
        }
    }, [available]);

    useEffect(() => {
        if (!available) return;
        void refresh();
        const onResize = () => void refresh();
        window.addEventListener('resize', onResize);
        window.addEventListener('focus', onResize);
        return () => {
            window.removeEventListener('resize', onResize);
            window.removeEventListener('focus', onResize);
        };
    }, [available, refresh]);

    const minimize = useCallback(() => {
        if (!available) return;
        void WailsWindow.Minimise().catch(() => undefined);
    }, [available]);

    const toggleMaximise = useCallback(() => {
        if (!available) return;
        void (async () => {
            try {
                await WailsWindow.ToggleMaximise();
                await refresh();
            } catch {
                // Keep the UI usable if the native call is rejected.
            }
        })();
    }, [available, refresh]);

    const close = useCallback(() => {
        if (!available) return;
        void (async()=>{
            if (!preferences().tray && !(await allowModuleExit())) return;
            await WailsWindow.Close();
        })().catch(()=>undefined);
    }, [available]);

    return {available, maximized, minimize, toggleMaximise, close};
}

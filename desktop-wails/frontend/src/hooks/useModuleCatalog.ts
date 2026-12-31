import {useCallback, useEffect, useRef, useState} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {ExternalModuleInfo} from '../types';

export function useModuleCatalog(enabled: boolean) {
    const [catalog, setCatalog] = useState<ExternalModuleInfo[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const generation = useRef(0);
    const pending = useRef<Promise<void> | null>(null);

    const refresh = useCallback(async () => {
        if (!enabled) return;
        if (pending.current) return pending.current;
        const ticket = generation.current;
        setLoading(true);
        const request = (async () => {
            try {
                const next = await backend.moduleCatalog();
                if (ticket !== generation.current) return;
                setCatalog(next);
                setError('');
            } catch (cause) {
                if (ticket === generation.current) setError(cleanError(cause));
            } finally {
                if (ticket === generation.current) setLoading(false);
            }
        })();
        pending.current = request;
        try { await request; } finally {
            if (pending.current === request) pending.current = null;
        }
    }, [enabled]);

    useEffect(() => {
        generation.current += 1;
        pending.current = null;
        if (!enabled) {
            setCatalog([]);
            setError('');
            setLoading(false);
            return;
        }
        const focus = () => { void refresh(); };
        const stopOpen = Events.On('module-ui:open', focus);
        const stopClosed = Events.On('module-ui:closed', focus);
        void refresh();
        window.addEventListener('focus', focus);
        return () => {
            generation.current += 1;
            stopOpen();
            stopClosed();
            window.removeEventListener('focus', focus);
        };
    }, [enabled, refresh]);

    const running = catalog.some(module => module.running || module.status === 'starting');
    useEffect(() => {
        if (!enabled || !running) return;
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            await refresh();
            if (!cancelled) timer = window.setTimeout(tick, 5000);
        };
        timer = window.setTimeout(tick, 5000);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, running, refresh]);

    return {catalog, loading, error, refresh};
}

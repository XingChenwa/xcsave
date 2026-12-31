import {useCallback, useEffect, useRef, useState} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../../api';
import {cleanError} from '../../lib/format';
import type {ModuleUIPresentation} from './types';

export const moduleSessionKey = (item: Pick<ModuleUIPresentation, 'id' | 'sessionId'>) =>
    JSON.stringify([item.id, item.sessionId]);

/** Keep module processes and drafts alive when the user visits another page. */
export function useModuleUI(enabled: boolean, onOpen: (item: ModuleUIPresentation) => void) {
    const [sessions, setSessions] = useState<ModuleUIPresentation[]>([]);
    const [loading, setLoading] = useState(enabled);
    const [error, setError] = useState('');
    const [refreshKey, setRefreshKey] = useState(0);
    const refresh = useCallback(() => setRefreshKey(key => key + 1), []);
    const openRef = useRef(onOpen);
    openRef.current = onOpen;
    useEffect(() => {
        if (!enabled) {
            setSessions([]);
            setLoading(false);
            return;
        }
        let disposed = false;
        let revision = 0;
        const refresh = async () => {
            const ticket = ++revision;
            setError('');
            try {
                const items = await backend.moduleUIPresentations();
                if (disposed || ticket !== revision) return;
                setSessions(items);
            } catch (cause) {
                if (!disposed && ticket === revision) setError(cleanError(cause));
            } finally {
                if (!disposed && ticket === revision) setLoading(false);
            }
        };
        setLoading(true);
        const stopOpen = Events.On('module-ui:open', (event) => {
            const opened = event.data as ModuleUIPresentation;
            if (disposed || !opened?.id || !opened.sessionId || !['form', 'editor', 'web'].includes(opened.mode)) return;
            // The event already contains the ready session. Show it immediately
            // and reconcile other sessions without delaying the first frame.
            ++revision;
            setError('');
            setLoading(false);
            setSessions(items => [...items.filter(item => item.id !== opened.id), opened]);
            openRef.current(opened);
            void refresh();
        });
        const stopClosed = Events.On('module-ui:closed', (event) => {
            const closed = event.data as Pick<ModuleUIPresentation, 'id' | 'sessionId'>;
            const key = moduleSessionKey(closed);
            setSessions((items) => items.filter((item) => moduleSessionKey(item) !== key));
            // Also refresh after close: a different module may have opened while
            // an older snapshot was in flight. Only the newest snapshot wins.
            void refresh();
        });
        void refresh();
        return () => {
            disposed = true;
            stopOpen();
            stopClosed();
        };
    }, [enabled, refreshKey]);
    return {sessions, loading, error, refresh};
}

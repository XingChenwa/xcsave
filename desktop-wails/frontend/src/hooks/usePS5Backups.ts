import {useCallback, useContext, useEffect, useRef, useState} from 'react';
import {PS5BackupsContext} from './hostState';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {PS5Backup, PS5StorageSettings} from '../types';

/**
 * Lists PS5 backups under the selected backup root and its storage settings.
 */
export function usePS5Backups() {
    const state = useContext(PS5BackupsContext);
    if (!state) throw new Error('PS5 backup state requires HostStateProvider');
    return state;
}

export function usePS5BackupsState(enabled: boolean) {
    const [backups, setBackups] = useState<PS5Backup[]>([]);
    const [settings, setSettings] = useState<PS5StorageSettings | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const sequence = useRef(0);

    const refresh = useCallback(async () => {
        if (!enabled) return;
        const ticket = ++sequence.current;
        setLoading(true);
        try {
            const [rows, storage] = await Promise.all([
                backend.ps5Backups(),
                backend.ps5StorageSettings(),
            ]);
            if (ticket !== sequence.current) return;
            setBackups(rows);
            setSettings(storage);
            setError('');
        } catch (cause) {
            if (ticket !== sequence.current) return;
            setBackups([]);
            setSettings(null);
            setError(cleanError(cause));
        } finally {
            if (ticket === sequence.current) setLoading(false);
        }
    }, [enabled]);

    useEffect(() => {
        if (enabled) void refresh();
        else {
            setBackups([]);
            setSettings(null);
            setLoading(false);
            setError('');
        }
        return () => { sequence.current += 1; };
    }, [enabled, refresh]);

    return {backups, settings, loading, error, refresh};
}

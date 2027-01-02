import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {SelectableNodeID} from '../lib/serviceNodes';
import type {ServiceNodeReport} from '../types';

/**
 * Startup node speed test and selection. The dialog is shown once per launch;
 * the chosen node is persisted by the backend and applies immediately.
 */
export function useServiceNodes(enabled: boolean, onSelected?: (id: SelectableNodeID) => void) {
    const [open, setOpen] = useState(false);
    const [report, setReport] = useState<ServiceNodeReport | null>(null);
    const [loading, setLoading] = useState(false);
    const [selecting, setSelecting] = useState(false);
    const [error, setError] = useState('');
    const [selected, setSelected] = useState('');
    const requestId = useRef(0);
    const started = useRef(false);
    const onSelectedRef = useRef(onSelected);
    onSelectedRef.current = onSelected;

    const probe = useCallback(async () => {
        const ticket = ++requestId.current;
        setLoading(true);
        setError('');
        try {
            const next = await backend.probeServiceNodes();
            if (ticket !== requestId.current) return;
            setReport(next);
            if (next.selected === 'official' || next.selected === 'edgeone') setSelected(next.selected);
        } catch (cause) {
            if (ticket === requestId.current) setError(cleanError(cause));
        } finally {
            if (ticket === requestId.current) setLoading(false);
        }
    }, []);

    useEffect(() => {
        if (!enabled) {
            setOpen(false);
            return;
        }
        if (started.current) return;
        started.current = true;
        setOpen(true);
        void probe();
    }, [enabled, probe]);

    const choose = useCallback(async (id: SelectableNodeID) => {
        if (selecting || loading) return;
        setSelecting(true);
        setError('');
        try {
            await backend.selectServiceNode(id);
            setSelected(id);
            setOpen(false);
            onSelectedRef.current?.(id);
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            setSelecting(false);
        }
    }, [loading, selecting]);

    const skip = useCallback(() => {
        if (selecting) return;
        setOpen(false);
    }, [selecting]);

    const openChooser = useCallback(() => {
        setOpen(true);
        setError('');
        void probe();
    }, [probe]);

    return {open, report, loading, selecting, error, selected, probe, choose, skip, openChooser};
}

import {uiText} from '../i18n';
import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {PS5UploadPreview, PS5UploadStatus} from '../types';

const activeStates = new Set([
    'upload_preparing',
    'upload_encrypting',
    'upload_verifying',
    'upload_waiting_console',
    'upload_transferring',
    'upload_waiting_receipts',
    'cancelling',
]);

export function isPS5UploadActive(status: PS5UploadStatus | null | undefined): boolean {
    return Boolean(status && activeStates.has(status.state));
}

export function usePS5Upload(enabled: boolean, packPath: string) {
    const [loading, setLoading] = useState(false);
    const [preview, setPreview] = useState<PS5UploadPreview | null>(null);
    const [status, setStatus] = useState<PS5UploadStatus | null>(null);
    const [starting, setStarting] = useState(false);
    const [pollError, setPollError] = useState('');
    const [localError, setLocalError] = useState('');
    const requestSeq = useRef(0);

    const prepare = useCallback(async () => {
        if (!packPath) return;
        const seq = ++requestSeq.current;
        setLoading(true);
        setStarting(false);
        setPreview(null);
        setStatus(null);
        setLocalError('');
        setPollError('');
        try {
            const next = await backend.preparePS5Upload(packPath);
            if (seq !== requestSeq.current) return;
            setPreview(next);
            setStatus(null);
        } catch (cause) {
            if (seq !== requestSeq.current) return;
            setLocalError(cleanError(cause));
        } finally {
            if (seq === requestSeq.current) setLoading(false);
        }
    }, [packPath]);

    useEffect(() => {
        setPollError('');
        if (!enabled) {
            requestSeq.current += 1;
            setLoading(false);
            setPreview(null);
            setStatus(null);
            setStarting(false);
            setLocalError('');
            return;
        }
        let cancelled = false;
        const seq = ++requestSeq.current;
        setLoading(true);
        setPreview(null);
        setStatus(null);
        setStarting(false);
        setLocalError('');
        void (async () => {
            try {
                const current = await backend.ps5UploadStatus();
                if (cancelled || seq !== requestSeq.current) return;
                if (isPS5UploadActive(current)) {
                    setStatus(current);
                    return;
                }
                const next = await backend.preparePS5Upload(packPath);
                if (cancelled || seq !== requestSeq.current) return;
                setPreview(next);
            } catch (cause) {
                if (!cancelled && seq === requestSeq.current) setLocalError(cleanError(cause));
            } finally {
                if (!cancelled && seq === requestSeq.current) setLoading(false);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [enabled, packPath]);

    useEffect(() => {
        if (!enabled || !status || !isPS5UploadActive(status)) return;
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            if (cancelled) return;
            try {
                const next = await backend.ps5UploadStatus();
                if (cancelled) return;
                setPollError('');
                setStatus(next);
                if (!isPS5UploadActive(next)) return;
                timer = window.setTimeout(tick, 500);
            } catch (cause) {
                if (cancelled) return;
                setPollError(cleanError(cause));
                timer = window.setTimeout(tick, 1500);
            }
        };
        timer = window.setTimeout(tick, 300);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, status?.state]);

    const start = useCallback(async (verifyRoundTrip = false): Promise<string | null> => {
        if (!preview || starting) return uiText("传回服务暂时不可用");
        setStarting(true);
        setLocalError('');
        setPollError('');
        try {
            const next = await backend.startPS5Upload(packPath, preview.confirmationToken, verifyRoundTrip);
            setStatus(next);
            return null;
        } catch (cause) {
            const message = cleanError(cause);
            setLocalError(message);
            return message;
        } finally {
            setStarting(false);
        }
    }, [packPath, preview, starting]);

    const cancel = useCallback(async () => {
        try {
            setStatus(await backend.cancelPS5Upload());
            setPollError('');
            setLocalError('');
        } catch (cause) {
            setLocalError(cleanError(cause));
        }
    }, []);

    return {
        loading,
        preview,
        status,
        starting,
        localError: localError || pollError,
        prepare,
        start,
        cancel,
        active: isPS5UploadActive(status),
    };
}

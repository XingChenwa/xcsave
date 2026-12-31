import {uiText} from '../i18n';
import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {PS5Console, PS5PairingStatus} from '../types';

const activeStates = new Set(['preparing', 'waiting', 'reading', 'cancelling']);

export function isPS5PairingActive(status: PS5PairingStatus | null | undefined): boolean {
    return Boolean(status && activeStates.has(status.state));
}

/**
 * Host-owned pairing session. The backend advertises the service, performs the
 * DT handshake and saves the pairing prefix; this hook only polls its state.
 */
export function usePS5Pairing(enabled: boolean) {
    const [status, setStatus] = useState<PS5PairingStatus | null>(null);
    const [starting, setStarting] = useState(false);
    const [pollError, setPollError] = useState('');
    const [localError, setLocalError] = useState('');

    const revision = useRef(0);
    useEffect(() => {
        if (!enabled) {
            setStatus(null);
            setPollError('');
            setLocalError('');
            return;
        }
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            const ticket = revision.current;
            try {
                const next = await backend.ps5PairingStatus();
                if (cancelled) return;
                if (ticket === revision.current) {
                    setStatus(next);
                    setPollError('');
                }
                if (ticket === revision.current && !isPS5PairingActive(next)) return;
                timer = window.setTimeout(tick, 650);
            } catch (cause) {
                if (cancelled) return;
                if (ticket === revision.current) setPollError(cleanError(cause));
                timer = window.setTimeout(tick, 1500);
            }
        };
        if (status === null) void tick();
        else if (isPS5PairingActive(status)) timer = window.setTimeout(tick, 500);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, status?.state]);

    const start = useCallback(async (console: PS5Console): Promise<string | null> => {
        if (!enabled || starting) return uiText("配对服务暂时不可用");
        setStarting(true);
        setLocalError('');
        setPollError('');
        try {
            const next = await backend.startPS5Pairing(console);
            revision.current++;
            setStatus(next);
            return null;
        } catch (cause) {
            const message = cleanError(cause);
            setLocalError(message);
            return message;
        } finally {
            setStarting(false);
        }
    }, [enabled, starting]);

    const cancel = useCallback(async () => {
        if (!enabled) return;
        try {
            const next = await backend.cancelPS5Pairing();
            revision.current++;
            setStatus(next);
            setPollError('');
            setLocalError('');
        } catch (cause) {
            setLocalError(cleanError(cause));
        }
    }, [enabled]);

    return {
        status,
        starting,
        localError: localError || pollError,
        start,
        cancel,
    };
}

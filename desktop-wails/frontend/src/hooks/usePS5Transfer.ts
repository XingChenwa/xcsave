import {uiText} from '../i18n';
import {useCallback, useContext, useEffect, useRef, useState} from 'react';
import {PS5TransferContext} from './hostState';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {PS5Console, PS5DecryptScope, PS5TransferStatus} from '../types';

const activeStates = new Set([
    'preparing',
    'checking_console',
    'connecting',
    'need_power',
    'reading_list',
    'cancelling',
    'download_preparing',
    'download_checking_console',
    'download_connecting',
    'download_need_power',
    'downloading',
    'choose_decrypt',
    'decrypting',
    'importing',
]);

export function isPS5TransferActive(status: PS5TransferStatus | null | undefined): boolean {
    return Boolean(status && activeStates.has(status.state));
}

/**
 * Host-owned PS5 catalogue read. Pairing must already be complete; this hook
 * only mirrors the session state and its power-button/reading stages.
 */
export function usePS5Transfer() {
    const state = useContext(PS5TransferContext);
    if (!state) throw new Error('PS5 transfer state requires HostStateProvider');
    return state;
}

export function usePS5TransferState(enabled: boolean) {
    const [status, setStatus] = useState<PS5TransferStatus | null>(null);
    const [starting, setStarting] = useState(false);
    const [localError, setLocalError] = useState('');
    const [pollError, setPollError] = useState('');
    const revision = useRef(0);

    useEffect(() => {
        if (!enabled) {
            setStatus(null);
            setLocalError('');
            setPollError('');
            return;
        }
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            if (cancelled) return;
            const ticket = revision.current;
            let delay = 2500;
            try {
                const next = await backend.ps5TransferStatus();
                if (cancelled) return;
                if (ticket !== revision.current) {
                    timer = window.setTimeout(tick, 500);
                    return;
                }
                setStatus(next);
                setPollError('');
                delay = activeStates.has(next.state) ? 500 : 2500;
            } catch (cause) {
                if (cancelled) return;
                if (ticket === revision.current) setPollError(cleanError(cause));
                delay = 1500;
            }
            if (!cancelled) timer = window.setTimeout(tick, delay);
        };
        void tick();
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled]);

    const start = useCallback(
        async (console: PS5Console): Promise<string | null> => {
            if (!enabled || starting) return uiText("读取服务暂时不可用");
            setStarting(true);
            setLocalError('');
            try {
                const next = await backend.startPS5Transfer(console);
                revision.current += 1;
                setPollError('');
                setStatus(next);
                return null;
            } catch (cause) {
                const message = cleanError(cause);
                setLocalError(message);
                return message;
            } finally {
                setStarting(false);
            }
        },
        [enabled, starting],
    );

    const submit = useCallback(
        async (request: () => Promise<PS5TransferStatus>): Promise<string | null> => {
            if (!enabled || starting) return uiText("下载服务暂时不可用");
            setStarting(true);
            setLocalError('');
            try {
                const next = await request();
                revision.current += 1;
                setPollError('');
                setStatus(next);
                return null;
            } catch (cause) {
                const message = cleanError(cause);
                setLocalError(message);
                return message;
            } finally {
                setStarting(false);
            }
        },
        [enabled, starting],
    );

    const startDownload = (owner: string, scope: PS5DecryptScope, titleId: string) =>
        submit(() => backend.startPS5Download(owner, scope, titleId));
    const startDirectImport = (workspacePath: string, owner: string) =>
        submit(() => backend.startPS5DirectImport(workspacePath, owner));
    const chooseDecrypt = (choiceId: string) => submit(() => backend.choosePS5Decrypt(choiceId));

    const cancel = useCallback(async () => {
        if (!enabled) return;
        try {
            const next = await backend.cancelPS5Transfer();
            revision.current += 1;
            setPollError('');
            setLocalError('');
            setStatus(next);
        } catch (cause) {
            setLocalError(cleanError(cause));
        }
    }, [enabled]);

    const reset = () => {
        revision.current += 1;
        setStatus(null);
        setLocalError('');
        setPollError('');
    };

    return {
        reset,
        status,
        starting,
        localError: localError || pollError,
        start,
        startDownload,
        startDirectImport,
        chooseDecrypt,
        cancel,
    };
}

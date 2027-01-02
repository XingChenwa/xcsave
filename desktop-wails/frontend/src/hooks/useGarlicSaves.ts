import {uiText} from '../i18n';
import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import type {GarlicAuthStart, GarlicStatus} from '../types';

function emptyStatus(error = ''): GarlicStatus {
    return {
        provider: 'moon',
        signedIn: false,
        username: '',
        error,
        waiting: false,
    };
}

/**
 * Personal GarlicSaves device authorization. The backend keeps the worker key
 * and opens the browser; the UI only mirrors the public state and polls.
 */
export function useGarlicSaves(enabled: boolean) {
    const [status, setStatus] = useState<GarlicStatus | null>(null);
    const [checking, setChecking] = useState(false);
    const [starting, setStarting] = useState(false);
    const [waiting, setWaiting] = useState(false);
    const [authError, setAuthError] = useState('');
    const [authStart, setAuthStart] = useState<GarlicAuthStart | null>(null);
    const intervalRef = useRef(3);
    const startBusy = useRef(false);

    useEffect(() => {
        if (!enabled) {
            setChecking(false);
            return;
        }
        let cancelled = false;
        setChecking(true);
        void (async () => {
            try {
                const current = await backend.garlicStatus();
                if (cancelled) return;
                setStatus(current);
                setChecking(false);
                if (current.waiting) {
                    intervalRef.current = 3;
                    setWaiting(true);
                    const info=await backend.garlicAuthStart();if(!cancelled)setAuthStart(info);
                }
            } catch (cause) {
                if (cancelled) return;
                const message = cleanError(cause);
                setChecking(false);
                setAuthError(message);
                setStatus(emptyStatus(message));
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [enabled]);

    useEffect(() => {
        if (!enabled || !waiting) return;
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            if (cancelled) return;
            if(authStart?.expiresAt&&authStart.expiresAt<=Date.now()/1000){setWaiting(false);setAuthStart(null);setAuthError(uiText('授权链接已过期，请重新获取。'));return;}
            try {
                const result = await backend.garlicAuthPoll();
                if (cancelled) return;
                setStatus(result.account);
                setAuthError('');
                if (result.status === 'authorized') {
                    setWaiting(false);
                    setAuthStart(null);
                    setAuthError('');
                    return;
                }
                if (result.status === 'error') {
                    setWaiting(false);
                    setAuthStart(null);
                    setAuthError(result.message || result.account.error || '连接失败，请重试');
                    return;
                }
                intervalRef.current = Math.max(1, result.interval || intervalRef.current);
                timer = window.setTimeout(tick, intervalRef.current * 1000);
            } catch (cause) {
                if (cancelled) return;
                const message=cleanError(cause);setAuthError(message);
                if(/没有进行中的授权|授权已取消|授权已过期|设备授权已过期/.test(message)){setWaiting(false);setAuthStart(null);return;}
                timer=window.setTimeout(tick,4000);
            }
        };
        timer = window.setTimeout(tick, Math.max(1, intervalRef.current) * 1000);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, waiting,authStart?.expiresAt]);

    const startAuth = useCallback(async (remember = true) => {
        if (!enabled || startBusy.current || waiting) return;
        startBusy.current = true;
        setStarting(true);
        setAuthError('');
        let timeout:number|undefined;
        try {
            const info = await Promise.race([backend.garlicAuthStart(remember),new Promise<never>((_,reject)=>{timeout=window.setTimeout(()=>reject(Error(uiText('请求授权超时，请检查存档服务网络后重试'))),25000);})]);
            intervalRef.current = Math.max(1, info.interval || 3);
            setAuthStart(info);
            setWaiting(true);
        } catch (cause) {
            setAuthError(cleanError(cause));
        } finally {
            if(timeout!==undefined)window.clearTimeout(timeout);
            startBusy.current = false;
            setStarting(false);
        }
    }, [enabled, waiting]);

    const cancelAuth = useCallback(async () => {
        if (!enabled) return;
        setWaiting(false);
        setAuthStart(null);
        try {
            setStatus(await backend.garlicAuthCancel());
        } catch (cause) {
            setAuthError(cleanError(cause));
        }
    }, [enabled]);

    const logout = useCallback(async (): Promise<boolean> => {
        if (!enabled) return false;
        try {
            const next = await backend.garlicLogout();
            setStatus(next);
            setAuthError('');
            setWaiting(false);
            setAuthStart(null);
            return true;
        } catch (cause) {
            setAuthError(cleanError(cause));
            return false;
        }
    }, [enabled]);

    const selectProvider = useCallback(async (name:string) => {
        if (!enabled || checking || starting || waiting) return;
        setChecking(true);
        setAuthError('');
        try {
            setStatus(await backend.selectSaveProvider(name));
            setAuthStart(null);
        } catch (e) {
            setAuthError(cleanError(e));
        } finally {
            setChecking(false);
        }
    }, [enabled, checking, starting, waiting]);

    const refresh = useCallback(async () => {
        if (!enabled) return;
        try {
            const current = await backend.garlicStatus();
            setStatus(current);
            setAuthError('');
            setWaiting(Boolean(current.waiting));
        } catch (cause) {setAuthError(cleanError(cause));}
    }, [enabled]);

    return {
        refresh,
        selectProvider,
        status,
        checking,
        starting,
        waiting,
        authError,
        authStart,
        startAuth,
        cancelAuth,
        logout,
    };
}

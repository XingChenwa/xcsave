import {useCallback, useEffect, useRef, useState} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import {uiText} from '../i18n';
import type {AccountLoginStart,AccountStatus} from '../types';

function emptyStatus(error = ''): AccountStatus {
    return {
        signedIn: false,
        user: null,
        permissions: [],
        error,
        waiting: false,
    };
}

/**
 * App-account sessions, native email verification, and desktop browser login.
 * The backend owns the bearer token; this hook exposes only the public status.
 */
export function useAccount(enabled: boolean) {
    const [status, setStatus] = useState<AccountStatus | null>(null);
    const [checking, setChecking] = useState(false);
    const [starting, setStarting] = useState(false);
    const [waiting, setWaiting] = useState(false);
    const [loginError, setLoginError] = useState('');
    const [loginInfo,setLoginInfo]=useState<AccountLoginStart|null>(null);
    const intervalRef = useRef(3);
    const startBusy = useRef(false);
    useEffect(() => {
        if (!enabled) return;
        return Events.On('account:expired', () => {
            void backend.accountStatus().then(setStatus).catch(() => {});
        });
    }, [enabled]);

    useEffect(() => {
        if (!enabled) {
            setChecking(false);
            return;
        }
        let cancelled = false;
        setChecking(true);
        void (async () => {
            try {
                const current = await backend.accountStatus();
                if (cancelled) return;
                setStatus(current);
                setChecking(false);
                if (current.waiting) {
                    // A page reload during an active browser login should resume
                    // polling instead of leaving the backend pending attempt
                    // stranded.
                    intervalRef.current = 3;
                    setWaiting(true);
                    try{const info=await backend.accountLoginStart();if(!cancelled)setLoginInfo(info);}catch(cause){if(!cancelled)setLoginError(cleanError(cause));}
                }
                if (current.signedIn) {
                    // Revalidate the cached session in the background. A
                    // network failure keeps the cached profile; only a real
                    // 401/403 clears the session in the backend.
                    try {
                        const refreshed = await backend.accountRefresh();
                        if (!cancelled) setStatus(refreshed);
                    } catch (cause) {
                        if (!cancelled) {
                            setStatus((previous) => previous ? {
                                ...previous,
                                error: cleanError(cause),
                            } : previous);
                        }
                    }
                }
            } catch (cause) {
                if (cancelled) return;
                const message = cleanError(cause);
                setChecking(false);
                setLoginError(message);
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
            if(loginInfo?.expiresAt&&loginInfo.expiresAt<=Date.now()/1000){setWaiting(false);setLoginInfo(null);setLoginError(uiText('登录链接已过期，请重新获取。'));return;}
            try {
                const result = await backend.accountLoginPoll();
                if (cancelled) return;
                setStatus(result.account);
                setLoginError('');
                if (result.status === 'complete') {
                    setWaiting(false);
                    setLoginError('');
                    setLoginInfo(null);
                    return;
                }
                if (result.status === 'error') {
                    setWaiting(false);
                    setLoginInfo(null);
                    setLoginError(result.message || result.account.error || '登录未完成，请重试');
                    return;
                }
                timer = window.setTimeout(tick, Math.max(1, intervalRef.current) * 1000);
            } catch (cause) {
                if (cancelled) return;
                const message=cleanError(cause);setLoginError(message);
                if(/没有进行中的登录|登录已取消|登录会话无效|登录已过期/.test(message)){setWaiting(false);setLoginInfo(null);return;}
                // Network failures do not invalidate a usable browser link.
                timer=window.setTimeout(tick,4000);
            }
        };
        timer = window.setTimeout(tick, Math.max(1, intervalRef.current) * 1000);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, waiting,loginInfo?.expiresAt]);

    const startLogin = useCallback(async () => {
        if (!enabled || startBusy.current || waiting) return;
        startBusy.current = true;
        setStarting(true);
        setLoginError('');
        let timeout:ReturnType<typeof setTimeout>|undefined;
        try {
            const info = await Promise.race([backend.accountLoginStart(),new Promise<never>((_,reject)=>{timeout=setTimeout(()=>reject(Error(uiText('获取登录链接超时，请检查网络后重试。'))),25000);})]);
            setLoginInfo(info);
            setStatus(previous=>previous?{...previous,error:'',waiting:true}:previous);
            intervalRef.current = Math.max(1, info.interval || 3);
            setWaiting(true);
        } catch (cause) {
            setLoginError(cleanError(cause));
        } finally {
            if(timeout!==undefined)clearTimeout(timeout);
            startBusy.current = false;
            setStarting(false);
        }
    }, [enabled, waiting]);

    const cancelLogin = useCallback(async () => {
        if (!enabled) return;
        setWaiting(false);setLoginInfo(null);
        try {
            setStatus(await backend.accountLoginCancel());
        } catch (cause) {
            setLoginError(cleanError(cause));
        }
    }, [enabled]);

    const logout = useCallback(async (): Promise<boolean> => {
        if (!enabled) return false;
        try {
            const next = await backend.accountLogout();
            setStatus(next);
            setWaiting(false);setLoginInfo(null);
            setLoginError('');
            return true;
        } catch (cause) {
            setLoginError(cleanError(cause));
            return false;
        }
    }, [enabled]);

    const refresh = useCallback(async () => {
        if (!enabled) return;
        try {
            setStatus(await backend.accountRefresh());
        } catch (cause) {
            setStatus((previous) => previous ? {...previous, error: cleanError(cause)} : previous);
        }
    }, [enabled]);

    const emailLogin = useCallback(async (challenge: string, code: string, purpose: string, name: string, accepted: boolean) => {
        if (!enabled) throw new Error('请在安装后的应用中登录');
        const next = await backend.accountEmailVerify(challenge, code, purpose, name, accepted);
        setStatus(next);
        setLoginError('');
    }, [enabled]);

    const deleteAccount = useCallback(async (challenge: string, code: string) => {
        if (!enabled) throw new Error('请在安装后的应用中管理账号');
        const next = await backend.accountDelete(challenge, code);
        setStatus(next);
        setWaiting(false);
        setLoginError('');
    }, [enabled]);

    const passwordLogin = useCallback(async (email: string, password: string) => {
        if (!enabled) throw new Error('请在安装后的应用中登录');
        setStatus(await backend.accountPasswordLogin(email, password));
        setLoginError('');
    }, [enabled]);
    const passwordRegister = useCallback(async (challenge: string, code: string, name: string, password: string, accepted: boolean) => {
        if (!enabled) throw new Error('请在安装后的应用中注册');
        setStatus(await backend.accountPasswordRegister(challenge, code, name, password, accepted));
        setLoginError('');
    }, [enabled]);

    return {
        status,
        checking,
        starting,
        waiting,
        loginError,
        loginInfo,
        startLogin,
        cancelLogin,
        logout,
        refresh,
        emailLogin,
        passwordLogin,
        passwordRegister,
        deleteAccount,
    };
}

import {uiText} from '../../i18n';
import {useAccess} from '../../pages/LoginPage';
import {createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode} from 'react';
import {backend} from '../../api';
import {cleanError} from '../../lib/format';
import type {AppUpdate, ModuleTransferStatus} from '../../types';

const active = (status: ModuleTransferStatus | null) =>
    Boolean(status && ['downloading', 'verifying', 'installing', 'cancelling'].includes(status.state));
type TransferState = {
    channel: string;
    setChannel: (c: string) => void;
    update: AppUpdate | null;
    checking: boolean;
    checkedAt: number;
    checkError: string;
    check: () => Promise<void>;
    status: ModuleTransferStatus | null;
    busy: boolean;
    starting: boolean;
    install: (id: string, version: string) => Promise<void>;
    downloadUpdate: (version: string) => Promise<void>;
    cancel: () => Promise<void>;
};
const Context = createContext<TransferState | null>(null);
export function ModuleTransferProvider({
    enabled,
    onModuleInstalled,
    currentVersion,
    children,
}: {
    enabled: boolean;
    currentVersion?: string;
    onModuleInstalled: () => Promise<void>;
    children: ReactNode;
}) {
    const [channel, setCurrent] = useState(() =>
        typeof window !== 'undefined' && localStorage.getItem('xc-channel') === 'beta' ? 'beta' : 'stable',
    );
    const setChannel = (v: string) => {
        if (checking || update?.required || v === channel) return;
        localStorage.setItem('xc-channel', v);
        setCurrent(v);
        setUpdate(null);
        setCheckedAt(0);
    };
    const [update, setUpdate] = useState<AppUpdate | null>(null);
    const [checking, setChecking] = useState(false);
    const [checkedAt, setCheckedAt] = useState(0);
    const [checkError, setCheckError] = useState('');
    const generation = useRef(0);
    const check = useCallback(async () => {
        const id = ++generation.current;
        setChecking(true);
        setCheckError('');
        try {
            const next = await backend.checkAppUpdate(channel);
            if (id !== generation.current) return;
            setUpdate(next);
            setCheckedAt(Date.now());
            // An outage must not dismiss a mandatory update that was already confirmed.
            // Native code re-fetches the actual package and digest before downloading.
            try {
                const key = 'xc-required-' + channel;
                if (next.available && next.required && next.release)
                    localStorage.setItem(key, JSON.stringify(next));
                else localStorage.removeItem(key);
            } catch {
                /* Private storage may be unavailable. */
            }
        } catch (cause) {
            if (id === generation.current) setCheckError(cleanError(cause));
        } finally {
            if (id === generation.current) setChecking(false);
        }
    }, [channel]);
    useEffect(() => {
        if (!enabled) return;
        try {
            const cached = JSON.parse(
                localStorage.getItem('xc-required-' + channel) || 'null',
            ) as AppUpdate | null;
            if (
                currentVersion &&
                cached?.currentVersion === currentVersion &&
                cached.required &&
                cached.available &&
                cached.release?.version
            )
                setUpdate(cached);
        } catch {
            /* Ignore a malformed or unavailable cache. */
        }
    }, [enabled, currentVersion, channel]);
    useEffect(() => {
        if (!enabled) return;
        const timer = window.setTimeout(() => void check(), 0);
        return () => {
            window.clearTimeout(timer);
            generation.current++;
        };
    }, [enabled, check]);
    const [status, setStatus] = useState<ModuleTransferStatus | null>(null);
    const [starting, setStarting] = useState(false);
    const revision = useRef(0);
    const handled = useRef('');
    useEffect(() => {
        if (!enabled) return;
        let cancelled = false;
        const ticket = revision.current;
        backend
            .moduleTransferStatus()
            .then((next) => {
                if (!cancelled && ticket === revision.current) setStatus(next);
            })
            .catch(() => {});
        return () => {
            cancelled = true;
        };
    }, [enabled]);
    useEffect(() => {
        if (!enabled || !active(status)) return;
        let cancelled = false;
        let timer: number | undefined;
        const tick = async () => {
            const ticket = revision.current;
            try {
                const next = await backend.moduleTransferStatus();
                if (!cancelled && ticket === revision.current) setStatus(next);
            } finally {
                if (!cancelled) timer = window.setTimeout(() => void tick().catch(() => {}), 500);
            }
        };
        timer = window.setTimeout(() => void tick().catch(() => {}), 350);
        return () => {
            cancelled = true;
            if (timer !== undefined) window.clearTimeout(timer);
        };
    }, [enabled, status?.state]);
    useEffect(() => {
        if (status?.kind === 'module' && status.state === 'complete' && handled.current !== status.id) {
            handled.current = status.id;
            void onModuleInstalled();
        }
    }, [status, onModuleInstalled]);
    const {requireLogin} = useAccess();
    const install = useCallback(
        async (id: string, version: string) => {
            if (update?.required || !(await requireLogin(uiText("下载并安装模块")))) return;
            setStarting(true);
            try {
                const next = await backend.startModuleInstall(id, version);
                revision.current++;
                setStatus(next);
            } finally {
                setStarting(false);
            }
        },
        [requireLogin, update?.required],
    );
    const downloadUpdate = useCallback(
        async (version: string) => {
            setStarting(true);
            try {
                const next = await backend.startAppUpdateDownload(version, channel);
                revision.current++;
                setStatus(next);
            } finally {
                setStarting(false);
            }
        },
        [channel],
    );
    const cancel = useCallback(async () => {
        const next = await backend.cancelModuleTransfer();
        revision.current++;
        setStatus(next);
    }, []);
    return (
        <Context.Provider
            value={{
                channel,
                setChannel,
                update,
                checking,
                checkedAt,
                checkError,
                check,
                status,
                busy: starting || active(status),
                starting,
                install,
                downloadUpdate,
                cancel,
            }}
        >
            {children}
        </Context.Provider>
    );
}
export function useModuleTransfer() {
    const state = useContext(Context);
    if (!state) throw new Error('Module transfer provider missing');
    return state;
}

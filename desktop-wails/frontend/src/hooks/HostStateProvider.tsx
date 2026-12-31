import {useEffect, type ReactNode} from 'react';
import {PS5BackupsContext, PS5TransferContext} from './hostState';
import {usePS5BackupsState} from './usePS5Backups';
import {usePS5TransferState} from './usePS5Transfer';

/** One host subscription shared by navigation, workbench and device pages. */
export function HostStateProvider({enabled, children}: {enabled: boolean; children: ReactNode}) {
    const backups = usePS5BackupsState(enabled);
    const transfer = usePS5TransferState(enabled);
    useEffect(() => {
        if (transfer.status?.state === 'downloaded') void backups.refresh();
    }, [transfer.status?.state, transfer.status?.workspacePath, transfer.status?.localSavePath, backups.refresh]);
    useEffect(() => {
        if (!enabled) return;
        const refresh = () => { void backups.refresh(); };
        window.addEventListener('focus', refresh);
        return () => window.removeEventListener('focus', refresh);
    }, [enabled, backups.refresh]);
    return (
        <PS5BackupsContext.Provider value={backups}>
            <PS5TransferContext.Provider value={transfer}>{children}</PS5TransferContext.Provider>
        </PS5BackupsContext.Provider>
    );
}

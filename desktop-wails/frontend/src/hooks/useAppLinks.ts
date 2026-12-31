import {uiText} from '../i18n';
import {useEffect, useRef} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../api';
import type {AppLink} from '../types';

export function useAppLinks(enabled: boolean, open: (link: AppLink) => void, error: (message: string) => void) {
    const callbacks = useRef({open, error});
    callbacks.current = {open, error};
    const handled = useRef(0);
    useEffect(() => {
        if (!enabled) return;
        let disposed = false;
        const receive = (link: AppLink) => {
            const moduleLink = /^[a-z0-9][a-z0-9._-]{1,47}$/.test(link?.moduleId || '');
            const saveLink = /^[a-f0-9]{48}$/.test(link?.saveId || '');
            if (disposed || !Number.isSafeInteger(link?.id) || link.id <= handled.current || moduleLink === saveLink) return;
            handled.current = link.id;
            callbacks.current.open(link);
            // A failed acknowledgment must not undo a destination already shown.
            void backend.acknowledgeAppLink(link.id).catch(() => {});
        };
        const stop = Events.On('app:link', event => receive(event.data as AppLink));
        void backend.pendingAppLink().then(receive).catch(() => {
            if (!disposed) callbacks.current.error(uiText("未能读取官网跳转，请返回官网再试一次。"));
        });
        return () => {disposed = true; stop();};
    }, [enabled]);
}

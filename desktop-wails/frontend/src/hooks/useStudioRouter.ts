import {useCallback, useEffect, useState} from 'react';
import {parseRouteHash, routeToHash, type StudioRoute} from '../lib/routes';

type NavigateOptions = {
    replace?: boolean;
};

function currentHash(): string {
    if (typeof window === 'undefined') return '';
    return window.location.hash || '';
}

function initialRoute(): StudioRoute {
    return parseRouteHash(currentHash());
}

/**
 * Hash-backed router for the Wails SPA. Hash URLs keep deep links and browser
 * back/forward working without touching the embedded asset server.
 */
export function useStudioRouter() {
    const [route, setRoute] = useState<StudioRoute>(initialRoute);

    useEffect(() => {
        const sync = () => setRoute(parseRouteHash(currentHash()));
        // Canonicalize the empty hash so reloads keep the current section.
        if (!currentHash()) {
            window.history.replaceState(null, '', routeToHash(route));
        }
        window.addEventListener('popstate', sync);
        window.addEventListener('hashchange', sync);
        return () => {
            window.removeEventListener('popstate', sync);
            window.removeEventListener('hashchange', sync);
        };
        // The initial route is read once; subsequent hash changes are handled
        // by the event listeners and navigate().
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    const navigate = useCallback((next: StudioRoute, options?: NavigateOptions) => {
        const hash = routeToHash(next);
        if (hash !== currentHash()) {
            if (options?.replace) {
                window.history.replaceState(null, '', hash);
            } else {
                window.history.pushState(null, '', hash);
            }
        }
        setRoute(parseRouteHash(hash));
    }, []);

    return {route, navigate};
}

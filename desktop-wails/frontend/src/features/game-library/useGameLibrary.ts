import {useEffect, useMemo, useState} from 'react';
import {Events} from '@wailsio/runtime';
import type {GameProfile} from '../../../bindings/xcsave/modulehub/models';
import {backend} from '../../api';
import {buildLibrary, editionKey, type GameRef, type LibraryOptions} from './games';

type Preferences = {
    added: GameRef[];
    stars: string[];
    defaults: Record<string, string>;
    mode: 'grid' | 'list';
    recent: Record<string, number>;
};
const empty: Preferences = {added: [], stars: [], defaults: {}, mode: 'list', recent: {}};
const cacheKey = 'xcsave.directory.v1';
function read<T>(key: string, fallback: T): T {
    try {
        return JSON.parse(localStorage.getItem(key) || 'null') ?? fallback;
    } catch {
        return fallback;
    }
}
function persist(key: string, value: unknown) {
    try {
        localStorage.setItem(key, JSON.stringify(value));
    } catch {
        /* Usable for this session when storage is unavailable. */
    }
}
export function useGameLibrary(options: LibraryOptions, account: string, enabled: boolean) {
    const storage = 'xcsave.library.v1.' + account;
    const [data, setData] = useState(() => ({storage, prefs: read(storage, empty)}));
    const prefs = data.storage === storage ? data.prefs : read(storage, empty);
    const [profiles, setProfiles] = useState(() => read<GameProfile[]>(cacheKey, []));
    const [request, refresh] = useState(0);
    const [offline, setOffline] = useState(false);
    useEffect(() => {
        if (!enabled) return;
        let expired = false;
        backend
            .gameDirectory()
            .then((rows) => {
                if (expired) return;
                const list = rows || [];
                setProfiles(list);
                persist(cacheKey, list);
                setOffline(false);
            })
            .catch(() => {
                if (!expired) setOffline(true);
            });
        return () => {
            expired = true;
        };
    }, [enabled, request]);
    useEffect(() => {
        persist(data.storage, data.prefs);
    }, [data]);
    const change = (update: (p: Preferences) => Preferences) =>
        setData((old) => ({
            storage,
            prefs: update(old.storage === storage ? old.prefs : read(storage, empty)),
        }));
    const {catalog, backups, device, recent} = options;
    const [local, setLocal] = useState<GameProfile[]>([]);
    const titles = [
        ...new Set(
            [
                ...(backups || []).map((b) => b.titleId),
                ...catalog.filter((m) => m.platforms.includes('ps5')).flatMap((m) => m.titleIds || []),
                ...prefs.added.filter((p) => p.platform === 'ps5').map((p) => p.titleId),
                ...(device?.saves || []).map((s) => s.titleId),
                ...(device?.detectedTitles || []).map((s) => s.titleId),
                ...(device?.otherTitles || []).map((s) => s.titleId),
            ].filter((id) => /^(PPSA|CUSA)[0-9]{5}$/i.test(id)),
        ),
    ]
        .sort()
        .join(',');
    useEffect(() => {
        if (!enabled || !titles) {
            setLocal([]);
            return;
        }
        let expired = false;
        backend
            .libraryTitles(titles.split(','))
            .then((rows) => {
                if (!expired) setLocal(rows || []);
            })
            .catch(() => {});
        return () => {
            expired = true;
        };
    }, [titles, enabled]);
    useEffect(() => {
        if (!enabled) return;
        return Events.On('library-art', (event) => {
            const rows = (Array.isArray(event.data) ? event.data : []) as GameProfile[];
            if (!rows.length) return;
            setLocal((prev) => {
                const indexed = new Map(prev.map((item) => [editionKey(item.platform, item.titleId), item]));
                for (const row of rows) {
                    if (!row?.titleId || (!row.cover && !row.hero && !row.icon)) continue;
                    const key = editionKey(row.platform || 'ps5', row.titleId);
                    const old = indexed.get(key);
                    indexed.set(key, {
                        ...old,
                        ...row,
                        platform: row.platform || old?.platform || 'ps5',
                        name: row.name || old?.name || '',
                        cover: row.cover || old?.cover || '',
                        hero: row.hero || old?.hero || '',
                        icon: row.icon || old?.icon || '',
                        region: row.region || old?.region || '',
                        seriesKey: row.seriesKey || old?.seriesKey || '',
                    });
                }
                return [...indexed.values()];
            });
        });
    }, [enabled]);
    const combined = useMemo(() => {
        const indexed = new Map(local.map((p) => [editionKey(p.platform, p.titleId), p]));
        for (const profile of profiles) {
            const key = editionKey(profile.platform, profile.titleId);
            const old = indexed.get(key);
            indexed.set(key, {
                ...old,
                ...profile,
                name: profile.name || old?.name || '',
                cover: profile.cover || old?.cover || '',
                hero: profile.hero || old?.hero || '',
                icon: profile.icon || old?.icon || '',
                alias: profile.alias || old?.alias || '',
                description: profile.description || old?.description || '',
                region: profile.region || old?.region || '',
                seriesKey: profile.seriesKey || old?.seriesKey || '',
            });
        }
        return [...indexed.values()];
    }, [profiles, local]);
    const games = useMemo(
        () => buildLibrary({catalog, backups, device, recent, profiles: combined, added: prefs.added}),
        [catalog, backups, device, recent, combined, prefs.added],
    );
    const add = (item: GameRef) =>
        change((p) => ({
            ...p,
            added: [
                item,
                ...p.added.filter(
                    (a) => editionKey(a.platform, a.titleId) !== editionKey(item.platform, item.titleId),
                ),
            ],
        }));
    const remove = (key: string) =>
        change((p) => ({
            ...p,
            added: p.added.filter((a) => editionKey(a.platform, a.titleId) !== key),
            stars: p.stars.filter((k) => k !== key),
        }));
    const favorite = (game: GameRef) =>
        change((p) => {
            const key = editionKey(game.platform, game.titleId);
            const star = p.stars.includes(key);
            return {
                ...p,
                stars: star ? p.stars.filter((s) => s !== key) : [...p.stars, key],
                added:
                    star || p.added.some((a) => editionKey(a.platform, a.titleId) === key)
                        ? p.added
                        : [...p.added, {platform: game.platform, name: game.name, titleId: game.titleId}],
            };
        });
    return {
        games,
        prefs,
        profiles: combined,
        offline,
        add,
        remove,
        favorite,
        refresh: () => refresh((n) => n + 1),
        switchMode: (mode: Preferences['mode']) => change((p) => ({...p, mode})),
        touch: (key: string) => change((p) => ({...p, recent: {...p.recent, [key]: Date.now()}})),
        setDefault: (key: string, id: string) =>
            change((p) => ({...p, defaults: {...p.defaults, [key]: id}})),
    };
}
export type GameLibrary = ReturnType<typeof useGameLibrary>;

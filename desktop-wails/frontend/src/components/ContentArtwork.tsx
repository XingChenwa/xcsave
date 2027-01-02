import {createContext, useContext, useEffect, useState} from 'react';
import type {ExternalModuleInfo} from '../types';
import {Icon} from './Icon';
import './content-artwork.css';

export const ArtworkCatalogContext = createContext<ExternalModuleInfo[]>([]);
export const GameIconContext = createContext<Record<string, string>>({});

function SaveTile({title}: {title: string}) {
    const words = title.trim().split(/\s+/);
    const initials = words.length > 1 && /^[A-Za-z]/.test(title)
        ? words.slice(0, 3).map(word => word[0]).join('').toUpperCase()
        : Array.from(title).slice(0, 2).join('');
    const tone = Array.from(title).reduce((hash, ch) => (hash * 31 + ch.charCodeAt(0)) % 6, 0);
    return <span className="save-initials" data-tone={tone}><Icon name="gamepad" size={44}/>{initials}</span>;
}

export function storeIcon(titleId?: string, icons?: Record<string, string>) {
    const id = titleId?.trim().toUpperCase();
    return (id && icons?.[id]) || '';
}

const artworkPrefixes = ['/v2/artwork/', '/v2/game-icons/', '/v2/avatars/'];
const previewPath = /^\/v2\/saves\/[a-f0-9]{48}\/preview$/;

// Retry only public first-party images; login/download URLs never become images.
// Node 2 is tried before the official website fallback so it also helps when
// the original API hostname is unreachable.
export function officialArtworkFallbacks(raw: string): string[] {
    try {
        const url = new URL(raw);
        if (url.protocol !== 'https:' || url.host !== 'api.xcsave.fun' || url.username || url.password || url.search || url.hash) return [];
        if (!artworkPrefixes.some(prefix => url.pathname.startsWith(prefix)) && !previewPath.test(url.pathname)) return [];
        const node2 = new URL(url.toString());
        node2.host = 'savecdn.uuze.cn';
        node2.pathname = '/v3/' + node2.pathname.slice('/v2/'.length);
        const site = new URL(url.toString());
        site.host = 'xcsave.fun';
        site.pathname = '/client-api/v2/' + site.pathname.slice('/v2/'.length);
        return [node2.toString(), site.toString()];
    } catch { return []; }
}

export function officialArtworkFallback(raw: string) {
    return officialArtworkFallbacks(raw)[1] || '';
}

/** App branding is never a fallback for a game, save or editor. */
export function ContentArtwork({
    src,
    moduleId,
    titleId,
    title,
    kind = 'save',
    className = '',
}: {
    src?: string;
    moduleId?: string;
    titleId?: string;
    title?: string;
    kind?: 'save' | 'editor' | 'console';
    className?: string;
}) {
    const catalog = useContext(ArtworkCatalogContext);
    const icons = useContext(GameIconContext);
    const module =
        catalog.find((item) => item.id === moduleId) ||
        catalog.find(
            (item) =>
                titleId &&
                item.titleIds?.some(
                    (id) => id.toUpperCase() === titleId.toUpperCase(),
                ),
        );
    const image =
        kind === 'save'
            ? storeIcon(titleId, icons) || src || module?.iconDataUrl || module?.coverDataUrl || ''
            : module?.coverDataUrl || module?.iconDataUrl || src || '';
    const [failed, setFailed] = useState(false);
    const [fallback, setFallback] = useState('');
    const [attempted, setAttempted] = useState(0);
    useEffect(() => {setFailed(false);setFallback('');setAttempted(0);}, [image]);
    return (
        <span
            className={`content-artwork ${className}`}
            data-kind={kind}
            aria-hidden="true"
        >
            {image && !failed ? (
                <img src={fallback || image} alt="" referrerPolicy="no-referrer" onError={() => {
                    const alternate = officialArtworkFallbacks(image)[attempted];
                    if (alternate) {
                        setFallback(alternate);
                        setAttempted(attempted + 1);
                    } else {
                        setFailed(true);
                    }
                }} />
            ) : kind === 'save' && title?.trim() ? (
                <SaveTile title={title}/>
            ) : (
                <Icon
                    name={
                        kind === 'editor'
                            ? 'gamepad'
                            : kind === 'console'
                              ? 'console'
                              : 'file'
                    }
                    size={26}
                />
            )}
        </span>
    );
}

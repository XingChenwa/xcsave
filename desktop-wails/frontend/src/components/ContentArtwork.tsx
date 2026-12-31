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
    useEffect(() => setFailed(false), [image]);
    return (
        <span
            className={`content-artwork ${className}`}
            data-kind={kind}
            aria-hidden="true"
        >
            {image && !failed ? (
                <img src={image} alt="" referrerPolicy="no-referrer" onError={() => setFailed(true)} />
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

import {cx} from '../lib/format';
import type {ModuleDef} from '../game-modules';
import {ContentArtwork} from './ContentArtwork';

export function moduleArtClass(module: ModuleDef, base: string): string {
    return cx(base, module.artMode === 'logo' && 'is-logo-art');
}

export function moduleArtStyle(module: ModuleDef, variant: 'cover' | 'hero' = 'cover') {
    return {backgroundImage: `url(${variant === 'hero' ? module.hero : module.cover})`};
}

export function ModuleCoverImage({
    module,
    className,
    alt = '',
}: {
    module: ModuleDef;
    className?: string;
    alt?: string;
}) {
    return <ContentArtwork className={className} src={module.cover} moduleId={module.id} kind="editor"/>;
}

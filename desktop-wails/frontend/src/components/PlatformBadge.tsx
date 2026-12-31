import {Icon, type IconName} from './Icon';
import {platformShortLabel, type PlatformId} from '../game-modules';

const platformIcons: Record<PlatformId, IconName> = {
    ps5: 'console',
    xbox: 'gamepad',
    pc: 'monitor',
};

export function PlatformIcon({platform, size = 15}: {platform: PlatformId; size?: number}) {
    return <Icon name={platformIcons[platform] || 'gamepad'} size={size}/>;
}

export function PlatformTag({platform, muted = false}: {platform: PlatformId; muted?: boolean}) {
    return (
        <span className={`studio-tag${muted ? ' is-muted' : ''}`}>
            {platformShortLabel(platform)}
        </span>
    );
}

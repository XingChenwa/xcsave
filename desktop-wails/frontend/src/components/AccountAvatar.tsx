import {useState} from 'react';
import type {AccountUser} from '../types';
import {Icon} from './Icon';

export function AccountAvatar({user, className}: {user?: AccountUser | null; className: string}) {
    const [failed, setFailed] = useState('');
    const src = user?.avatar;
    const first = Array.from(user?.name?.trim() || '')[0]?.toUpperCase();
    return (
        <span className={className} aria-hidden="true">
            {src && failed !== src ? (
                <img key={src} src={src} alt="" referrerPolicy="no-referrer" onError={() => setFailed(src)} />
            ) : (
                first || <Icon name="user" size={20} />
            )}
        </span>
    );
}

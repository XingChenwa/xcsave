import {useEffect, useState} from 'react';
import {cx} from '../lib/format';

/** Round character portrait with a graceful initial-letter fallback. */
export function FaceAvatar({name, src, size = 'md'}: {
    name: string;
    src: string;
    size?: 'sm' | 'md' | 'lg' | 'xl';
}) {
    const [broken, setBroken] = useState(false);
    useEffect(() => setBroken(false), [src]);
    const initial = (name.trim().charAt(0) || '?').toUpperCase();

    return (
        <span className={cx('face-avatar', `face-${size}`)} title={name}>
            {broken ? (
                <span className="face-ini">{initial}</span>
            ) : (
                <img
                    className="face-img"
                    src={src}
                    alt={name}
                    loading="lazy"
                    decoding="async"
                    onError={() => setBroken(true)}
                />
            )}
        </span>
    );
}

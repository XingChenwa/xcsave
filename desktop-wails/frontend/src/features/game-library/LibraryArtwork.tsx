import {useState, type CSSProperties} from 'react';
import type {Edition} from './games';

// Deterministic lightweight placeholders. Nearby Title IDs should not all look the same.
function Landscape({seed}: {seed: number}) {
    const motif = seed % 5;
    return (
        <svg viewBox="0 0 300 165" preserveAspectRatio="xMidYMid slice">
            {Array.from({length: 20}, (_, i) => (
                <circle
                    key={i}
                    cx={(seed + i * 89) % 300}
                    cy={(seed + i * i * 21) % 87}
                    r={i % 3 === 0 ? 1.1 : 0.6}
                    fill="#fff"
                    opacity=".52"
                />
            ))}
            {motif === 0 && (
                <>
                    <circle cx="202" cy="62" r="36" fill="#fff" opacity=".58" />
                    <path d="M0 142L82 69L135 98L173 80L220 105L281 65L300 81V165H0Z" fill="#fff" opacity=".17" />
                    <path d="M0 83L68 119L153 77L206 117L272 90L300 102V165H0Z" fill="#142140" opacity=".46" />
                    <path d="M0 147L64 109L133 134L223 91L300 129V165H0Z" fill="#10192f" opacity=".55" />
                    <path d="M0 150L111 115L173 145L300 104V165H0Z" fill="#12172a" opacity=".7" />
                </>
            )}
            {motif === 1 && (
                <>
                    <circle cx="198" cy="76" r="53" fill="#fff" opacity=".29" />
                    <circle cx="209" cy="61" r="43" fill="#fff" opacity=".11" />
                    <ellipse cx="150" cy="128" rx="170" ry="36" fill="#10192f" opacity=".55" />
                    <path d="M0 118L48 96L92 124L150 88L214 126L300 92V165H0Z" fill="#142140" opacity=".62" />
                    <path d="M0 146L90 118L168 148L300 112V165H0Z" fill="#12172a" opacity=".78" />
                </>
            )}
            {motif === 2 && (
                <>
                    <circle cx="64" cy="48" r="22" fill="#fff" opacity=".7" />
                    <path d="M0 96L40 70L78 108L126 64L188 112L246 78L300 104V165H0Z" fill="#fff" opacity=".14" />
                    <path d="M0 128L70 100L140 136L210 108L300 132V165H0Z" fill="#10192f" opacity=".66" />
                    <rect x="214" y="96" width="7" height="28" fill="#d7e4ff" opacity=".35" />
                    <rect x="228" y="84" width="11" height="40" fill="#d7e4ff" opacity=".22" />
                </>
            )}
            {motif === 3 && (
                <>
                    <path d="M18 78L48 28L78 78Z" fill="#fff" opacity=".16" />
                    <path d="M168 70L214 18L258 70Z" fill="#fff" opacity=".2" />
                    <path d="M0 110L56 86L104 118L168 74L230 116L300 90V165H0Z" fill="#142140" opacity=".5" />
                    <path d="M0 140C70 118 130 150 190 128C240 112 270 136 300 124V165H0Z" fill="#10192f" opacity=".72" />
                </>
            )}
            {motif === 4 && (
                <>
                    {Array.from({length: 7}, (_, i) => (
                        <rect
                            key={i}
                            x={24 + i * 38}
                            y={78 + (i % 3) * 8}
                            width={10 + (i % 2) * 6}
                            height={36 - (i % 3) * 6}
                            fill="#d7e4ff"
                            opacity={0.12 + (i % 3) * 0.06}
                        />
                    ))}
                    <path d="M0 133Q70 115 158 139T300 131V165H0Z" fill="#141d32" />
                </>
            )}
        </svg>
    );
}

export function LibraryArtwork({game, banner = false}: {game: Edition; banner?: boolean}) {
    const src = banner ? game.hero || game.cover : game.cover || game.hero;
    const [broken, setBroken] = useState('');
    const hash = [...game.key].reduce((n, c) => Math.imul(n ^ c.charCodeAt(0), 16777619) >>> 0, 2166136261);
    const hue = (hash >>> 8) % 360;
    const initials =
        (game.name.match(/\b[A-Z0-9]/g) || []).slice(0, 3).join('') ||
        Array.from(game.name).slice(0, 2).join('');
    return (
        <span
            className={'gl-art' + (banner ? ' is-banner' : '')}
            style={{'--tone': hue} as CSSProperties}
            aria-hidden
        >
            {src && broken !== src ? (
                <img
                    src={src}
                    loading="lazy"
                    alt=""
                    referrerPolicy="no-referrer"
                    onError={() => setBroken(src)}
                />
            ) : (
                <>
                    <Landscape seed={hash} />
                    {!banner && <b>{initials}</b>}
                </>
            )}
        </span>
    );
}

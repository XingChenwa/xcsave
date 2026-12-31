import {uiText} from '../i18n';
import './profile-badges.css';
export type ProfileBadge = {id:string;label:string;color:string};
const tones = ['blue','jade','violet','amber'];
export function ProfileBadges({badges}:{badges?:ProfileBadge[] | null}) {
    if (!badges?.length) return null;
    return <span className="profile-badges" aria-label={uiText("账号认证")}>{badges.map(b=>
        <span key={b.id} className={'profile-badge '+(tones.includes(b.color)?b.color:'blue')}>
            <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true">
                <path className="profile-badge-seal" d="M3.85 8.62a4 4 0 0 1 4.78-4.77 4 4 0 0 1 6.74 0 4 4 0 0 1 4.78 4.78 4 4 0 0 1 0 6.74 4 4 0 0 1-4.77 4.78 4 4 0 0 1-6.75 0 4 4 0 0 1-4.78-4.77 4 4 0 0 1 0-6.76Z"/>
                <path className="profile-badge-check" d="m8.6 12.2 2.3 2.3 4.5-4.8"/>
            </svg>
            {b.label}
        </span>)}</span>;
}

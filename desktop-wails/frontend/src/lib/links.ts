import {backend} from '../api';

export const officialGroup = 'https://qm.qq.com/q/nJ9rKw3tcW';
export const website = 'https://xcsave.fun';
export const apiBase = 'https://api.xcsave.fun/v2';

// The desktop opens links in the system browser; the web preview uses a tab.
export async function openLink(url: string, bridged: boolean) {
    if (bridged) await backend.openHTTPS(url);
    else window.open(url, '_blank', 'noopener');
}

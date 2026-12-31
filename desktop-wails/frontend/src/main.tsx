import {installAnimatedTabs} from '../../../ui-shared/animated-tabs';
import '../../../ui-shared/animated-tabs.css';
import React from 'react';
import {createRoot} from 'react-dom/client';
import './style.css';
import App from './App';
import {DesktopDialogHost} from './components/DesktopDialogHost';
import {AgreementGate} from './features/desktop/AgreementGate';
import {backend} from './api';
import './desktop.css';
import './features/desktop/desktop-tools.css';
import './notifications.css';
import './desktop-controls.css';
import './atelier-theme.css';
import './mobile.css';
import {initThemes} from './theme/engine';
import {platform, isMac, isMobile, editingText} from './lib/platform';
import {isExpectedNativeCancellation} from './lib/nativeCancellation';

document.documentElement.dataset.platform = platform;

// Keep native editing commands inside inputs, without browser chrome on the shell.
document.addEventListener('contextmenu', (event) => {
    if (!editingText(event.target)) event.preventDefault();
});
document.addEventListener(
    'keydown',
    (event) => {
        if (event.isComposing || (isMac && editingText(event.target))) return;
        if (event.key === 'F5' || ((isMac ? event.metaKey : event.ctrlKey) && ['p', 'r', 'u'].includes(event.key.toLowerCase())))
            event.preventDefault();
    },
    true,
);

function reportClientIssue(kind: string, detail = '') {
    const text = detail.replace(/\s+/g, ' ').slice(0, 180);
    try {void backend.reportClientEvent(kind, text).catch(() => {});} catch { /* Host not available yet. */ }
}
window.addEventListener('error', (event) => reportClientIssue('error', event.message || ''));
window.addEventListener('unhandledrejection', (event) => {
    const reason = event.reason;
    if (isExpectedNativeCancellation(reason)) {
        event.preventDefault();
        return;
    }
    const text = reason instanceof Error ? reason.message : typeof reason === 'string' ? reason : '';
    reportClientIssue('promise', text);
});

const container = document.getElementById('root');

const root = createRoot(container!, {
    onUncaughtError: () => reportClientIssue('render'),
    onCaughtError: () => reportClientIssue('render'),
});

// Check any installed theme before the first paint. A damaged plugin must
// never prevent the user from opening Settings to recover the default.
const initialized = isMobile ? Promise.resolve() : initThemes().catch(() => reportClientIssue('theme', 'Theme initialization failed'));
void initialized.then(() => root.render(
    <React.StrictMode>
        {isMobile ? <App/> :
        <AgreementGate>
            <App />
            <DesktopDialogHost/>
        </AgreementGate>}
    </React.StrictMode>,
));

const stopTabMotion = installAnimatedTabs();
if (import.meta.hot) import.meta.hot.dispose(stopTabMotion);

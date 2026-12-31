import {uiText} from '../../i18n';
import {useEffect, useRef, useState, type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {Events} from '@wailsio/runtime';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {WindowChrome} from '../../components/layout/WindowChrome';
import {useTheme} from '../../hooks/useTheme';
import {openLink, website} from '../../lib/links';
import {preferences} from './PersonalSettings';
import {isMac} from '../../lib/platform';
import {disclaimer, disclaimerTitle} from './disclaimer';
import './agreement.css';

// The web preview has no profile directory, so it remembers the choice itself.
const previewKey = 'xcsave:agreement:2026-12-19';

function DisclaimerText() {
    return (
        <div className="agreement-text" tabIndex={0}>
            {disclaimer.map((paragraph) => (
                <p key={paragraph}>{uiText(paragraph)}</p>
            ))}
        </div>
    );
}

/** Nothing inside the app starts until the disclaimer has been accepted. */
export function AgreementGate({children}: {children: ReactNode}) {
    useTheme();
    const [state, setState] = useState<'checking' | 'required' | 'accepted' | 'declined'>('checking');
    const [bridged, setBridged] = useState(false);
    const [busy, setBusy] = useState(false);
    useEffect(() => {
        document.documentElement.dataset.accent = preferences().accent;
        let stop = false;
        void (async () => {
            let accepted = false;
            let native = true;
            try {
                accepted = await backend.agreementAccepted();
            } catch {
                native = false;
                try {
                    accepted = localStorage.getItem(previewKey) === 'accepted';
                } catch {
                    /* Ask again when storage is unavailable. */
                }
            }
            if (stop) return;
            setBridged(native);
            setState(accepted ? 'accepted' : 'required');
        })();
        return () => {
            stop = true;
        };
    }, []);
    // The shell asks the page before it closes or makes way for an installer.
    // Nothing is open yet, so leave at once until the app takes over.
    useEffect(() => {
        if (state === 'accepted' || (!isMac && (state !== 'required' || !bridged))) return;
        const leave = () => void backend.exitShell().catch(() => {});
        if (isMac) return Events.On('shell:exit', leave);
        const stops = [Events.On('shell:exit', leave), Events.On('shell:install', leave)];
        return () => stops.forEach((stop) => stop());
    }, [state, bridged]);
    async function accept() {
        setBusy(true);
        try {
            await backend.acceptAgreement();
        } catch {
            try {
                localStorage.setItem(previewKey, 'accepted');
            } catch {
                /* The question simply returns on the next start. */
            }
        }
        setState('accepted');
    }
    async function decline() {
        setBusy(true);
        try {
            await backend.exitShell();
        } catch {
            window.close();
            setState('declined');
            setBusy(false);
        }
    }
    if (state === 'accepted') return <>{children}</>;
    if (state === 'checking') return null;
    return (
        <div className="agreement-gate">
            <WindowChrome enabled={bridged}/>
            <section className="agreement-card" role="dialog" aria-modal="true" aria-labelledby="agreement-title">
                <header>
                    <img src="/brand-icon.png" alt="" width={44} height={44}/>
                    <div>
                        <small>{uiText("开始使用 xcsave 之前")}</small>
                        <h1 id="agreement-title">{uiText(disclaimerTitle)}</h1>
                    </div>
                </header>
                <DisclaimerText/>
                {state === 'declined' ? (
                    <p className="agreement-note" role="status">{uiText("你没有同意本声明，可以直接关闭这个页面。")}</p>
                ) : (
                    <p className="agreement-note">
                        <Icon name="shield" size={15}/>
                        {uiText("点击“同意并进入”表示你已阅读并接受以上内容。不同意将退出应用。")}</p>
                )}
                <footer>
                    <button type="button" className="btn" disabled={busy} onClick={() => void decline()}>
                        {uiText("不同意并退出")}</button>
                    <button type="button" className="btn primary" disabled={busy} autoFocus onClick={() => void accept()}>
                        {uiText("同意并进入")}</button>
                </footer>
            </section>
            <p className="agreement-links">
                <button type="button" onClick={() => void openLink(website + '/terms', bridged).catch(() => {})}>{uiText("服务条款")}</button>
                <button type="button" onClick={() => void openLink(website + '/privacy', bridged).catch(() => {})}>{uiText("隐私政策")}</button>
            </p>
        </div>
    );
}

/** Read-only copy for Settings → 关于. */
export function DisclaimerDialog({onClose}: {onClose: () => void}) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const dialog = ref.current!;
        dialog.showModal();
        return () => dialog.close();
    }, []);
    return createPortal(
        <dialog
            ref={ref}
            className="agreement-dialog"
            aria-labelledby="disclaimer-title"
            onCancel={(event) => {
                event.preventDefault();
                onClose();
            }}
        >
            <h2 id="disclaimer-title">{uiText(disclaimerTitle)}</h2>
            <DisclaimerText/>
            <footer>
                <button type="button" className="btn primary" onClick={onClose}>
                    {uiText("关闭")}</button>
            </footer>
        </dialog>,
        document.body,
    );
}

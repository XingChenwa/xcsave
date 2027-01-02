import {BrowserAuthorizationLink} from '../components/BrowserAuthorizationLink';
import type {AccountLoginStart} from '../types';
import {uiText} from '../i18n';
import {createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {Icon} from '../components/Icon';
import {WindowChrome} from '../components/layout/WindowChrome';
import type {useAccount} from '../hooks/useAccount';
import './access.css';
import {isMobile} from '../lib/platform';
import {MobileAuthDialog} from '../features/mobile/MobileAuthDialog';

export function LoginSplash() {
    return (
        <div className="login-splash" role="status">
            <WindowChrome />
            <img className="xc-mark" src="/brand-icon.png" alt="" />
            <strong>xcsave</strong>
            <span>{uiText("正在打开工作台…")}</span>
        </div>
    );
}

type Account = ReturnType<typeof useAccount>;
type Access = {userId?: string; requireLogin: (purpose: string) => Promise<boolean>};
const AccessContext = createContext<Access>({requireLogin: async () => false});
export const useAccess = () => useContext(AccessContext);

// A single user-initiated action may resume after login. Closing the prompt
// discards the action, keeping navigation and the current editor intact.
export function AccountAccess({
    account,
    enabled,
    children,
}: {
    account: Account;
    enabled: boolean;
    children: ReactNode;
}) {
    const userId = account.status?.signedIn ? account.status.user?.id : undefined;
    const pending = useRef<((ok: boolean) => void) | null>(null);
    const [purpose, setPurpose] = useState('');
    const requireLogin = useCallback(
        (action: string) => {
            if (userId) return Promise.resolve(true);
            if (!enabled || pending.current) return Promise.resolve(false);
            return new Promise<boolean>((resolve) => {
                pending.current = resolve;
                setPurpose(action);
            });
        },
        [enabled, userId],
    );
    const finish = useCallback((ok: boolean) => {
        const resolve = pending.current;
        pending.current = null;
        setPurpose('');
        resolve?.(ok);
    }, []);
    useEffect(() => {
        if (userId && pending.current) finish(true);
        else if (!enabled && pending.current) finish(false);
    }, [userId, enabled, finish]);
    useEffect(
        () => () => {
            pending.current?.(false);
            pending.current = null;
        },
        [],
    );
    const close = () => {
        if (account.starting) return;
        finish(false);
        if (account.waiting) void account.cancelLogin();
    };
    return (
        <AccessContext.Provider value={{userId, requireLogin}}>
            {children}
            {!userId && (purpose || account.waiting) && (
                isMobile ? <MobileAuthDialog
                    initialMode={purpose.includes('注册') ? 'register' : 'login'}
                    onClose={close}
                    onSubmit={account.emailLogin}
                    onPasswordLogin={account.passwordLogin}
                    onPasswordRegister={account.passwordRegister}
                    bridged={enabled}
                /> :
                <LoginPage
                    purpose={purpose}
                    starting={account.starting}
                    waiting={account.waiting}
                    error={account.loginError || account.status?.error}
                    loginInfo={account.loginInfo||undefined}
                    bridged={enabled}
                    onLogin={() => void account.startLogin()}
                    onCancelLogin={close}
                />
            )}
        </AccessContext.Provider>
    );
}

export function LoginPage({
    loginInfo,
    bridged=true,
    purpose,
    starting,
    waiting,
    error,
    onLogin,
    onCancelLogin,
}: {
    loginInfo?:AccountLoginStart;
    bridged?:boolean;
    purpose?: string;
    starting: boolean;
    waiting: boolean;
    error?: string;
    onLogin: () => void;
    onCancelLogin: () => void;
}) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const dialog = ref.current!;
        dialog.showModal();
        return () => dialog.close();
    }, []);
    const content = (
        <dialog
            ref={ref}
            className="access-prompt"
            aria-labelledby="login-heading"
            onCancel={(e) => {
                e.preventDefault();
                if (!starting) onCancelLogin();
            }}
        >
            <button
                className="studio-icon-btn"
                aria-label={uiText("关闭登录")}
                disabled={starting}
                onClick={onCancelLogin}
            >
                <Icon name="x" size={17} />
            </button>
            <img src="/brand-icon.png" alt="" width={50} height={50} />
            <h2 id="login-heading">{waiting ? uiText("请在浏览器中授权") : uiText("登录 xcsave")}</h2>
            <p>
                {waiting
                    ? uiText("授权后会自动返回客户端，继续刚才的操作。")
                    : purpose
                      ? uiText("登录后即可") + purpose + uiText("。你也可以稍后登录，继续使用本地功能。")
                      : uiText("使用杂鱼账号登录，管理你的分享和收藏。")}
            </p>
            {error&&<p role="alert">{error}</p>}
            {loginInfo?.browserUrl&&waiting?<>
                <p className="settings-hint">{uiText(loginInfo.browserOpened?'已请求打开浏览器，也可以复制链接手动登录。':'浏览器没有打开时，可复制下方登录链接，在同一台电脑的浏览器中完成登录。')}</p>
                <BrowserAuthorizationLink account bridged={bridged} url={loginInfo.browserUrl} expiresAt={loginInfo.expiresAt}/>
            </>:error&&!starting?<small>{uiText('当前没有可用的客户端登录链接，请检查网络后重新获取。')}</small>:null}
            <footer>
                <button className="btn" disabled={starting} onClick={onCancelLogin}>
                    {waiting ? uiText("取消授权") : uiText("暂不登录")}
                </button>
                {!waiting && (
                    <button className="btn primary" disabled={starting} onClick={onLogin}>
                        {starting ? uiText("正在获取登录链接…") : uiText("使用杂鱼账号登录")}
                    </button>
                )}
            </footer>
            <small>
                {waiting ? uiText("请在 5 分钟内完成授权。") : uiText("授权读取账号 ID 和邮箱。登录不会上传本地存档。")}
            </small>
        </dialog>
    );
    return typeof document === 'undefined' ? content : createPortal(content, document.body);
}

import {useEffect, useRef, useState, type FormEvent, type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {cleanError} from '../../lib/format';
import {openLink, website} from '../../lib/links';
import type {AccountEmailChallenge} from '../../types';
import './mobile-app.css';

export function MobileSheet({title, children, onClose, busy = false, className = ''}: {
    title: string; children: ReactNode; onClose: () => void; busy?: boolean; className?: string;
}) {
    const ref = useRef<HTMLDialogElement>(null);
    const titleId = useRef(`mobile-sheet-${Math.random().toString(36).slice(2)}`);
    useEffect(() => {const dialog = ref.current!; dialog.showModal(); return () => dialog.close();}, []);
    return createPortal(<dialog ref={ref} className={`m-sheet ${className}`} aria-labelledby={titleId.current}
        onCancel={e => {e.preventDefault(); if (!busy) onClose();}}>
        <div className="m-sheet-handle" aria-hidden="true"/>
        <header><h2 id={titleId.current}>{title}</h2><button type="button" className="m-icon-button" aria-label="关闭" disabled={busy} onClick={onClose}><Icon name="x" size={20}/></button></header>
        {children}
    </dialog>, document.body);
}

export function MobileAuthDialog({initialMode = 'login', email: registeredEmail = '', onClose, onSubmit, onPasswordLogin, onPasswordRegister, bridged}: {
    initialMode?: 'login' | 'register' | 'delete'; email?: string; onClose: () => void; bridged: boolean;
    onSubmit: (challenge: string, code: string, purpose: string, name: string, accepted: boolean) => Promise<void>;
    onPasswordLogin?: (email: string, password: string) => Promise<void>;
    onPasswordRegister?: (challenge: string, code: string, name: string, password: string, accepted: boolean) => Promise<void>;
}) {
    const [mode, setMode] = useState<'login'|'code-login'|'register'|'reset'|'delete'>(initialMode);
    const [email, setEmail] = useState(registeredEmail);
    const [name, setName] = useState('');
    const [code, setCode] = useState('');
    const [password, setPassword] = useState('');
    const [confirmation, setConfirmation] = useState('');
    const [notice, setNotice] = useState('');
    const [accepted, setAccepted] = useState(false);
    const [challenge, setChallenge] = useState<AccountEmailChallenge>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [cooldown, setCooldown] = useState(0);
    const codeInput = useRef<HTMLInputElement>(null);
    const emailInput = useRef<HTMLInputElement>(null);
    useEffect(() => {
        if (!cooldown) return;
        const timer = window.setInterval(() => setCooldown(n => Math.max(0, n - 1)), 1000);
        return () => window.clearInterval(timer);
    }, [cooldown > 0]);
    const deleting = mode === 'delete';
    function switchMode(next: 'login' | 'code-login' | 'register' | 'reset') {
        setMode(next); setChallenge(undefined); setCode(''); setError(''); setAccepted(false); setPassword(''); setConfirmation(''); setNotice('');
    }
    async function sendCode() {
        if (busy || cooldown || !bridged) return;
        if (!emailInput.current?.reportValidity()) return;
        setBusy(true); setError('');
        try {
            const result = await backend.accountEmailCode(email.trim(), mode === 'reset' ? 'password-reset' : mode === 'code-login' ? 'login' : mode);
            setChallenge(result); setCode(''); setCooldown(result.retryAfter);
            window.setTimeout(() => codeInput.current?.focus(), 0);
        } catch (e) {setError(cleanError(e));}
        finally {setBusy(false);}
    }
    async function submit(e: FormEvent) {
        e.preventDefault();
        if (busy) return;
        if (mode !== 'login' && !challenge) return;
        if (mode !== 'login' && challenge!.expiresAt <= Date.now() / 1000) {setError('验证码已过期，请重新获取'); return;}
        if ((mode === 'register' || mode === 'reset') && ([...password].length < 12 || [...password].length > 128 || confirmation !== password)) {setError('请设置 12–128 位密码，并确保两次输入一致。'); return;}
        setBusy(true); setError('');
        try {
            if (mode === 'login') {if (!onPasswordLogin) throw Error('登录暂不可用'); await onPasswordLogin(email.trim(), password);}
            else if (mode === 'code-login') await onSubmit(challenge!.challengeId, code, 'login', '', false);
            else if (mode === 'register') {if (!onPasswordRegister) throw Error('注册暂不可用'); await onPasswordRegister(challenge!.challengeId, code, name, password, accepted);}
            else if (mode === 'reset') {await backend.accountPasswordReset(challenge!.challengeId, code, password); switchMode('login'); setNotice('密码设置成功，请使用新密码登录。');}
            else await onSubmit(challenge!.challengeId, code, mode, name, accepted);
        }
        catch (e) {setError(cleanError(e));}
        finally {setBusy(false);}
    }
    return <MobileSheet title={deleting ? '注销账号' : mode === 'reset' ? '忘记密码' : '欢迎来到 xcsave'} busy={busy} onClose={onClose} className="m-auth">
        {!deleting && <div className="m-segment" aria-label="账号操作">
            <button type="button" aria-pressed={mode === 'login'} disabled={busy} onClick={() => switchMode('login')}>密码登录</button>
            <button type="button" aria-pressed={mode === 'code-login'} disabled={busy} onClick={() => switchMode('code-login')}>验证码登录</button>
            <button type="button" aria-pressed={mode === 'register'} disabled={busy} onClick={() => switchMode('register')}>注册账号</button>
        </div>}
        <p className="m-muted">{deleting ? '永久删除此账号、在线个人资料、分享与收藏，并撤销所有登录。本机存档保留，可在存档页单独删除。此操作无法撤销。' : mode === 'reset' ? '验证原邮箱后设置手机登录密码，也可在官网设置。官网与桌面端继续使用杂鱼授权。' : mode === 'register' ? '验证邮箱并设置手机登录密码，安卓与 iOS 通用。' : mode === 'code-login' ? '验证邮箱后直接登录手机账号，无需输入密码。' : '使用 xcsave 邮箱和密码直接登录手机账号。'}</p>
        <form onSubmit={e => void submit(e)}>
            {mode === 'register' && <label className="m-field">昵称<input autoComplete="nickname" maxLength={32} required value={name} disabled={busy} onChange={e => setName(e.target.value)} placeholder="如何称呼你"/></label>}
            <label className="m-field">邮箱地址<input ref={emailInput} type="email" inputMode="email" autoComplete="email" autoCapitalize="none" spellCheck={false} required maxLength={254} value={email} readOnly={deleting} disabled={busy} autoFocus={!deleting}
                onChange={e => {setEmail(e.target.value); setChallenge(undefined); setCode('');}} placeholder="you@example.com"/></label>
            {!deleting && mode !== 'code-login' && <label className="m-field">{mode === 'login' ? '密码' : '设置密码'}<input type="password" autoComplete={mode === 'login' ? 'current-password' : 'new-password'} autoCapitalize="none" required maxLength={256} value={password} disabled={busy} onChange={e => setPassword(e.target.value)} placeholder={mode === 'login' ? '请输入 xcsave 密码' : '12–128 位，支持中文和符号'}/></label>}
            {(mode === 'register' || mode === 'reset') && <label className="m-field">确认密码<input type="password" autoComplete="new-password" required maxLength={256} value={confirmation} disabled={busy} onChange={e => setConfirmation(e.target.value)} placeholder="再次输入密码"/></label>}
            {mode !== 'login' && <label className="m-field">邮箱验证码<span className="m-code-field"><input ref={codeInput} aria-label="邮箱验证码" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required value={code} disabled={busy} onChange={e => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))} placeholder="6 位验证码"/>
                <button type="button" disabled={busy || cooldown > 0 || !bridged || !email.trim()} onClick={() => void sendCode()}>{cooldown ? `${cooldown} 秒后重发` : challenge ? '重新发送' : '获取验证码'}</button></span></label>}
            {mode !== 'login' && challenge && <p className="m-small" role="status">验证码已发送，10 分钟内有效。未收到时请检查垃圾邮件。</p>}
            {(mode === 'register' || deleting) && <label className="m-checkbox"><input type="checkbox" required checked={accepted} disabled={busy} onChange={e => setAccepted(e.target.checked)}/><span>{deleting ? '我确认永久删除此账号及在线个人数据' : <>我已阅读并同意<button type="button" onClick={() => void openLink(website + '/terms', bridged)}>服务条款</button>与<button type="button" onClick={() => void openLink(website + '/privacy', bridged)}>隐私政策</button></>}</span></label>}
            {error && <p className="m-error" role="alert">{error}</p>}
            {notice && <p className="m-small" role="status">{notice}</p>}
            <button type="submit" className={`m-primary ${deleting ? 'm-destructive' : ''}`} disabled={busy || !bridged || (mode === 'login' ? !password : !challenge || code.length !== 6) || ((deleting || mode === 'register') && !accepted)}>
                {busy ? '正在处理…' : deleting ? '永久删除账号' : mode === 'register' ? '注册并登录' : mode === 'reset' ? '确认设置密码' : '登录'}
            </button>
        </form>
        {!deleting && mode === 'login' && <button className="m-text-button" disabled={busy} onClick={() => switchMode('reset')}>忘记密码</button>}
        {!deleting && <p className="m-auth-foot">本地存档功能无需登录。<button type="button" disabled={busy} onClick={onClose}>稍后再说</button></p>}
    </MobileSheet>;
}

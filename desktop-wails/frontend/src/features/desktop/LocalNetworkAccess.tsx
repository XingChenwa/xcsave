import {useCallback, useEffect, useState} from 'react';
import {backend} from '../../api';
import {uiText} from '../../i18n';
import {platform} from '../../lib/platform';
import {cleanError} from '../../lib/format';
import {Icon} from '../../components/Icon';
import type {LANAccessStatus} from '../../types';
import './local-network-access.css';
import {lanIssue} from './lan-errors';
export {isLANConnectionError} from './lan-errors';

function accessError(cause: unknown) {return uiText(cleanError(cause));}

export function LocalNetworkAccess({bridged, compact = false, onReady, connectionError=''}: {
    bridged?: boolean; compact?: boolean; onReady?: () => void; connectionError?: string;
}) {
    const native = bridged ?? Boolean((window as Window & {_wails?: {environment?: unknown}})._wails?.environment);
    const [status, setStatus] = useState<LANAccessStatus | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [notice, setNotice] = useState('');
    const supported = platform === 'windows' || platform === 'darwin';
    const windows = (status?.platform || platform) === 'windows';
    const active = status?.state === 'active';
    const configured = !windows && status?.state==='configured';
    const issue=lanIssue(connectionError);
    const refresh = useCallback(() => {
        if (native && supported) void backend.lanAccessStatus().then(setStatus).catch(() => {});
    }, [native, supported]);
    useEffect(() => {
        refresh();
        window.addEventListener('focus', refresh);
        window.addEventListener('xc:lan-access', refresh);
        return () => {
            window.removeEventListener('focus', refresh);
            window.removeEventListener('xc:lan-access', refresh);
        };
    }, [refresh]);
    if (!supported) return null;

    async function request() {
        setBusy(true); setError(''); setNotice('');
        try {
            const next = await backend.requestLANAccess();
            setStatus(next);
            window.dispatchEvent(new Event('xc:lan-access'));
            if (next.state === 'active') onReady?.();
        } catch (cause) {setError(accessError(cause)); refresh();}
        finally {setBusy(false);}
    }
    async function release() {
        setBusy(true); setError(''); setNotice('');
        try {
            setStatus(await backend.releaseLANAccess());
            setNotice(uiText('本次临时防火墙规则已清理。'));
            window.dispatchEvent(new Event('xc:lan-access'));
        } catch (cause) {setError(accessError(cause)); refresh();}
        finally {setBusy(false);}
    }
    async function openSettings(firewall=false) {
        setError(''); setNotice('');
        try {await (firewall?backend.openLANFirewallSettings():backend.openLANSettings()); setNotice(uiText(windows ? '已打开 Windows 防火墙设置。' : firewall?'已打开防火墙设置，请在“选项”中允许 xcsave 传入连接。':'已打开系统设置，请在“本地网络”中允许 xcsave。'));}
        catch (cause) {setError(accessError(cause));}
    }
    const message = !native ? uiText('请在 xcsave 客户端中管理局域网访问。')
        : active ? uiText('本次运行的临时防火墙规则已添加。退出 xcsave 后自动清理。')
        : configured ? uiText('已配置本应用的防火墙传入规则。本地网络隐私权限仍需在系统设置中确认。')
        : status?.state === 'requested' ? uiText('已尝试唤起系统授权。选择“允许”后重新搜索；若未弹出，请打开系统设置。')
        : status?.state === 'error' ? uiText('局域网授权尚未完成，请重新允许或检查系统设置。')
        : uiText(windows ? '点击后会打开 PowerShell 授权终端，并请求管理员确认。配置结果与错误会同步到这里。' : '允许 xcsave 访问本地网络，并配置本应用的防火墙传入规则。macOS 会请求管理员确认。');

    return <section className={`studio-card settings-card local-network-access${compact ? ' is-compact' : ''}`} aria-label={uiText('局域网访问')}>
        <div className="local-network-heading">
            <Icon name="monitor" size={22}/>
            <div><h2>{uiText('局域网访问')}</h2><p>{uiText('让电脑与同一网络内的主机连接。')}</p></div>
            {active && <span className="local-network-badge">{uiText('本次已启用')}</span>}
        </div>
        <p className="local-network-message" role="status" aria-live="polite">{message}</p>
        {issue&&<div className="local-network-diagnosis" role="note"><strong>{uiText(issue==='read-timeout'?'主机响应超时':issue==='timeout'?'局域网通信超时':issue==='permission'?'系统拒绝网络访问':'主机暂时不可达')}</strong>
            <p>{uiText(issue==='read-timeout'?'已建立 TCP 连接，但等待主机响应超时。请检查主机传输状态和传入连接权限，再重新读取。':'请检查局域网授权、设备地址和当前网络连接，再重试。')}</p></div>}
        <p className="local-network-scope">{uiText(windows
            ? '仅放行当前 xcsave 程序的局域网入站连接：TCP 1004/1005、UDP 1006。不会关闭防火墙。'
            : '仅配置当前 xcsave.app 的防火墙传入规则。建议先将应用移入“应用程序”；本地网络隐私权限需另行允许。')}</p>
        <div className="local-network-actions">
            {active ? <button type="button" className="btn" disabled={busy || !native} onClick={() => void release()}>{busy ? uiText('正在处理…') : uiText('关闭本次临时放行')}</button>
                : <button type="button" className="btn primary" disabled={busy || !native} onClick={() => void request()}>
                    <Icon name={busy ? 'refresh' : 'monitor'} size={15} className={busy ? 'is-spinning' : undefined}/>
                    {busy ? uiText('正在等待系统授权…') : uiText('允许局域网访问')}
                </button>}
            <button type="button" className="btn" disabled={busy || !native} onClick={() => void openSettings()}>{uiText(windows ? '防火墙设置' : '打开系统设置')}</button>
            {!windows&&<button type="button" className="btn" disabled={busy||!native} onClick={()=>void openSettings(true)}>{uiText('传入连接设置')}</button>}
            {!windows && (configured||status?.state === 'requested') && onReady && <button type="button" className="btn" disabled={busy} onClick={onReady}>{uiText('授权后重新搜索')}</button>}
        </div>
        {!compact && status?.interfaces?.length ? <p className="local-network-addresses">{uiText('本机局域网地址：')}{status.interfaces.map(n => n.address).join(' · ')}</p> : null}
        {notice && <p className="local-network-message" role="status">{notice}</p>}
        {error && <p className="local-network-error" role="alert">{error}</p>}
    </section>;
}

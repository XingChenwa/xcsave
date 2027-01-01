import {cleanError} from '../lib/format';
import {copyText} from '../lib/clipboard';
import {language, uiText} from '../i18n';
import {useEffect, useState} from 'react';
import {useGarlicSaves} from '../hooks/useGarlicSaves';
import {backend} from '../api';
import {Icon} from './Icon';
import {SaveServiceMonitor} from './SaveServiceMonitor';
import {DecryptPreference} from './DecryptScope';

/**
 * Personal GarlicSaves authorization. This is separate from the app account:
 * pairing and future save processing use this worker key.
 */
export function SaveServiceCard({bridged, onConnected}: {bridged: boolean; onConnected?: () => void}) {
    const service = useGarlicSaves(bridged);
    useEffect(() => {if (service.status?.signedIn) onConnected?.();},[service.status?.signedIn,onConnected]);
    const [confirmLogout, setConfirmLogout] = useState(false);
    const [receipt, setReceipt] = useState('');
    const [remember, setRemember] = useState(true);
    const moon = service.status?.provider !== 'garlic';
    const name = moon ? 'SaveNexus(CN)' : 'GarlicSaves';
    async function retry() {
        setReceipt(uiText("正在核对…"));
        try {
            await backend.retryMoonReceipts();
            setReceipt(uiText("已核对本机回执"));
        } catch (e) {
            setReceipt(String(e));
        }
    }
    async function openAuthorization(){
        if(!service.authStart?.verificationUrl)return;setReceipt(uiText('正在尝试打开系统浏览器…'));
        let timer:number|undefined;
        try{await Promise.race([backend.openHTTPS(service.authStart.verificationUrl),new Promise<never>((_,reject)=>{timer=window.setTimeout(()=>reject(Error(uiText('系统浏览器未响应，请复制授权链接手动打开'))),3000);})]);setReceipt(uiText('已请求打开授权页；未打开时请复制链接手动访问。'));}
        catch(e){setReceipt(cleanError(e));}finally{if(timer!==undefined)window.clearTimeout(timer);}
    }
    const error = service.authError || service.status?.error || '';

    const logout = async () => {
        if (!confirmLogout) {
            setConfirmLogout(true);
            return;
        }
        await service.logout();
        setConfirmLogout(false);
    };

    return (
        <section className="studio-card settings-card settings-service-card">
            <div className="studio-section-head">
                <div className="settings-service-title">
                    <h2>{uiText("存档服务")}</h2>
                    <small>{uiText("第三方存档服务")}</small>
                </div>
                <div className="save-providers" role="group" aria-label={uiText("选择存档服务")}>
                    {([{label:'SaveNexus(CN)', provider:'moon'}, {label:'GarlicSaves', provider:'garlic'}] as const).map(({label, provider}) => (
                        <button
                            type="button"
                            key={label}
                            aria-pressed={name === label}
                            disabled={!bridged || service.checking || service.starting || service.waiting}
                            onClick={() => {
                                setConfirmLogout(false);
                                setReceipt('');
                                void service.selectProvider(provider);
                            }}
                        >
                            {label}
                        </button>
                    ))}
                </div>
            </div>

            <DecryptPreference/>
            <SaveServiceMonitor enabled={bridged} provider={moon?'moon':'garlic'} signedIn={!!service.status?.signedIn}/>
            {moon && service.status?.signedIn && (
                <p className="settings-service-description">{uiText("传回时先预占次数，主机确认后提交回执。")}</p>
            )}
            {!bridged ? (
                <p className="settings-service-description">{uiText("请在客户端中连接个人账号。")}</p>
            ) : service.checking && !service.status ? (
                <div className="settings-service-loading" role="status">
                    <div className="devices-spinner" aria-hidden="true" />
                    <span>{uiText("正在读取存档服务授权状态…")}</span>
                </div>
            ) : service.waiting ? (
                <div className="settings-service-waiting" role="status" aria-live="polite">
                    <div className="settings-service-waiting-head">
                        <span className="settings-service-icon">
                            <Icon name="external" size={19} />
                        </span>
                        <div>
                            <strong>{uiText("请在浏览器中完成")} {name} {uiText("授权")}</strong>
                            <small>{uiText(service.authStart?.browserOpened?'授权页已经打开，确认后这里会自动更新。':'请打开授权页完成确认；浏览器未打开时可复制链接。')}</small>
                        </div>
                    </div>
                    {receipt&&<p role="status">{receipt}</p>}
                    {service.authStart?.userCode && (
                        <div className="settings-service-code">
                            <span>{uiText("授权确认码")}</span>
                            <code>{service.authStart.userCode}</code>
                        </div>
                    )}
                    {error && (
                        <div className="login-error" role="alert">
                            <Icon name="alert" size={16} />
                            <span>{error}</span>
                        </div>
                    )}
                    <div className="settings-service-actions">
                        {service.authStart?.verificationUrl&&<>
                          <button className="btn primary" onClick={()=>void openAuthorization()}>{uiText('打开授权页')}</button>
                          <button className="btn soft" onClick={()=>void copyText(service.authStart!.verificationUrl).then(()=>setReceipt(uiText('授权链接已复制'))).catch(e=>setReceipt(cleanError(e)))}>{uiText('复制授权链接')}</button>
                          <input className="service-authorization-link" aria-label={uiText('授权链接')} value={service.authStart.verificationUrl} readOnly onFocus={e=>e.currentTarget.select()}/>
                        </>}
                        <button type="button" className="btn soft" onClick={() => void service.cancelAuth()}>
                            {uiText("取消等待")}</button>
                    </div>
                </div>
            ) : service.status?.signedIn ? (
                <>
                    <div className="settings-service-identity">
                        <span className="settings-service-icon">
                            <Icon name="shield" size={20} />
                        </span>
                        <div>
                            <strong>{uiText("已连接")} {name}</strong>
                            <small>{service.status.username || uiText('个人账号')} · {moon && !service.status.remembered ? uiText("仅本次运行有效") : uiText("授权已加密保存在本机")}</small>
                            {moon && !!service.status.expiresAt && <small>{uiText("授权到期：")} {new Date(service.status.expiresAt * 1000).toLocaleString(language)}</small>}
                        </div>
                        <span className="studio-pill">{uiText("已授权")}</span>
                    </div>
                    {error && (
                        <div className="login-error" role="alert">
                            <Icon name="alert" size={16} />
                            <span>{error}</span>
                        </div>
                    )}
                    <div className="settings-service-actions">
                        {moon && !confirmLogout && (
                            <>
                                <button
                                    type="button"
                                    className="btn soft"
                                    disabled={receipt === '正在核对…'}
                                    onClick={() => void retry()}
                                >
                                    {uiText("重试回执")}</button>
                                <small role="status">{receipt}</small>
                            </>
                        )}
                        {confirmLogout ? (
                            <>
                                <button
                                    type="button"
                                    className="btn soft"
                                    onClick={() => setConfirmLogout(false)}
                                >
                                    {uiText("取消")}</button>
                                <button
                                    type="button"
                                    className="btn primary settings-confirm-logout"
                                    onClick={() => void logout()}
                                >
                                    {uiText("确认退出存档服务")}</button>
                            </>
                        ) : (
                            <button
                                type="button"
                                className="btn ghost settings-logout"
                                onClick={() => void logout()}
                            >
                                {uiText("退出")} {name}
                            </button>
                        )}
                    </div>
                </>
            ) : (
                <>
                    <p className="settings-service-description">
                        {uiText("连接后即可配对、解密和传回。")} {moon ? uiText("传回时先预占次数，主机确认后提交回执。") : ''}
                    </p>
                    {error && (
                        <div className="login-error" role="alert">
                            <Icon name="alert" size={16} />
                            <span>{error}</span>
                        </div>
                    )}
                    {moon && <label className="settings-remember-moon">
                        <input type="checkbox" checked={remember} disabled={service.checking || service.starting}
                            onChange={event => setRemember(event.target.checked)}/>
                        {uiText("记住本机授权 7 天")}</label>}
                    {service.starting&&<p role="status" aria-live="polite">{uiText('正在请求授权，请稍候。系统浏览器无法打开时会提供授权链接。')}</p>}
                    <div className="settings-service-actions">
                        <button
                            type="button"
                            className="btn primary"
                            disabled={service.checking || service.starting}
                            onClick={() => void service.startAuth(remember)}
                        >
                            <Icon name="external" size={15} />
                            {service.starting ? uiText("正在打开浏览器…") : uiText("连接 ") + name + uiText(" 账号")}
                        </button>
                    </div>
                    <p className="settings-hint">{uiText("两项服务需分别授权。")}</p>
                </>
            )}
        </section>
    );
}

import {uiText} from '../i18n';
import {LocalNetworkAccess, isLANConnectionError} from '../features/desktop/LocalNetworkAccess';
import {systemVersion} from '../lib/format';
import {Icon} from './Icon';
import type {PS5Console, PS5PairingStatus} from '../types';

const activeStates = new Set(['preparing', 'waiting', 'reading', 'cancelling']);

const titles: Record<string, string> = {
    get preparing() { return uiText("准备配对"); },
    get waiting() { return uiText("等待 PS5 确认"); },
    get reading() { return uiText("正在完成配对"); },
    get cancelling() { return uiText("正在取消"); },
    get paired() { return uiText("配对成功"); },
    get failed() { return uiText("配对没有完成"); },
    get cancelled() { return uiText("配对已取消"); },
};

export function PairingDialog({
    embedded=false,
    status,
    console: target,
    error,
    canRetry,
    busy,
    onCancel,
    onRetry,
    onReadUsers,
    onClose,
}: {
    embedded?: boolean;
    status: PS5PairingStatus | null;
    console: PS5Console | null;
    error?: string;
    canRetry: boolean;
    busy: boolean;
    onCancel: () => void;
    onRetry: () => void;
    onReadUsers?: () => void;
    onClose: () => void;
}) {
    const state = status?.state || 'preparing';
    const isActive = activeStates.has(state);
    const title = titles[state] || uiText('配对');
    const displayError = status?.error || error || '';
    const consoleInfo = status?.hostId ? status : target;
    const consoleLabel = consoleInfo?.name || 'PS5';
    const versionLabel = systemVersion(consoleInfo?.version, consoleInfo?.firmware);
    const host = consoleInfo?.host || '';
    const sourceName = status?.sourceName;
    return (
        <div className={embedded?"ps5-import-embedded":"pairing-overlay"} role="presentation">
            <section
                className="pairing-dialog"
                role={embedded?"group":"dialog"}
                aria-modal={embedded?undefined:true}
                aria-labelledby="pairing-dialog-title"
            >
                <header className="pairing-dialog-head">
                    <span className="pairing-dialog-mark">
                        <Icon name="console" size={24}/>
                    </span>
                    <div className="pairing-dialog-title">
                        <h2 id="pairing-dialog-title">{title}</h2>
                    </div>
                    {!isActive && (
                        <button type="button" className="pairing-close" aria-label={uiText("关闭")} onClick={onClose}>
                            <Icon name="x" size={18}/>
                        </button>
                    )}
                </header>

                <div className="pairing-console">
                    <span className="pairing-console-icon" aria-hidden="true">
                        <Icon name="console" size={20}/>
                    </span>
                    <div>
                        <strong>{uiText("目标主机 ·")} {consoleLabel}</strong>
                        <small>
                            {host || uiText('局域网主机')}
                            {versionLabel ? `${uiText(" · 系统版本 ")}${versionLabel}` : ''}
                        </small>
                    </div>
                </div>

                {(state === 'preparing' || state === 'waiting') && (
                    <>
                        <div className="pairing-source" role="status" aria-live="polite">
                            <Icon name="monitor" size={22}/>
                            <div>
                                <small>{uiText("在 PS5 上选择这台电脑")}</small>
                                <strong>{sourceName || status?.message || uiText('正在准备配对…')}</strong>
                            </div>
                            <div className="pairing-spinner" aria-hidden="true"/>
                        </div>
                        <div className="pairing-guide">
                            <div className="pairing-guide-step">
                                <span>1</span>
                                <div>
                                    <strong>{uiText("在 PS5 打开数据传输")}</strong>
                                    <small>{uiText("设置 → 系统 → 系统软件 → 数据传输")}</small>
                                </div>
                            </div>
                            <div className="pairing-guide-step">
                                <span>2</span>
                                <div>
                                    <strong>{uiText("核对列表中的电脑名称")}</strong>
                                    <small>{uiText("选择上方显示的电脑。如果仍显示旧名称，请退出数据传输后重新搜索。")}</small>
                                </div>
                            </div>
                            <div className="pairing-guide-step">
                                <span>3</span>
                                <div>
                                    <strong>{uiText("等待应用完成验证")}</strong>
                                    <small>{uiText("保持 xcsave 打开，配对完成后这里会自动更新。")}</small>
                                </div>
                            </div>
                        </div>
                    </>
                )}

                {state === 'reading' && (
                    <div className="pairing-active-status" role="status" aria-live="polite">
                        <div className="pairing-spinner" aria-hidden="true"/>
                        <p>{uiText("PS5 已连接，正在读取配对请求并申请会话密钥…")}</p>
                    </div>
                )}

                {state === 'cancelling' && (
                    <div className="pairing-active-status" role="status" aria-live="polite">
                        <div className="pairing-spinner" aria-hidden="true"/>
                        <p>{uiText("正在关闭配对监听…")}</p>
                    </div>
                )}

                {state === 'paired' && (
                    <div className="pairing-result" role="status">
                        <span className="pairing-result-icon is-success">
                            <Icon name="check" size={28}/>
                        </span>
                        <h3>{uiText("配对信息已保存")}</h3>
                <p>{uiText("配对前缀已经保存在本机。可以继续读取控制台用户与存档目录；下载导入后可在编辑器里传回 PS5。")}</p>
                    </div>
                )}

                {state === 'failed' && (
                    <div className="pairing-result" role="alert">
                        <span className="pairing-result-icon is-error">
                            <Icon name="alert" size={28}/>
                        </span>
                        <h3>{uiText("配对没有完成")}</h3>
                        <p>{displayError || uiText('请确认 PS5 与电脑在同一网络，然后重试。')}</p>
                        {isLANConnectionError(displayError) && <LocalNetworkAccess compact connectionError={displayError}/>}
                    </div>
                )}

                {state === 'cancelled' && (
                    <div className="pairing-result" role="status">
                        <span className="pairing-result-icon">
                            <Icon name="console" size={28}/>
                        </span>
                        <h3>{uiText("配对已取消")}</h3>
                        <p>{uiText("配对监听已经关闭，可以重新开始。")}</p>
                    </div>
                )}

                <div className="pairing-dialog-actions">
                    {isActive && state !== 'cancelling' && (
                        <button type="button" className="btn" onClick={onCancel}>
                            {uiText("取消配对")}</button>
                    )}
                    {!isActive && (
                        <>
                            {(state === 'failed' || state === 'cancelled') && canRetry && (
                                <button
                                    type="button"
                                    className="btn"
                                    disabled={busy}
                                    onClick={onRetry}
                                >
                                    <Icon name="refresh" size={15}/>
                                    {uiText("重试")}</button>
                            )}
                            <button
                                type="button"
                                className={`btn${state === 'paired' && onReadUsers ? '' : ' primary'}`}
                                onClick={onClose}
                            >
                                {uiText("完成")}</button>
                            {state === 'paired' && onReadUsers && (
                                <button
                                    type="button"
                                    className="btn primary"
                                    onClick={onReadUsers}
                                >
                                    <Icon name="user" size={15}/>
                                    {uiText("读取用户列表")}</button>
                            )}
                        </>
                    )}
                </div>
            </section>
        </div>
    );
}

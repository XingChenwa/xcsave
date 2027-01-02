import {uiText} from '../i18n';
import {systemVersion} from '../lib/format';
import {useEffect, useMemo, useRef, useState} from 'react';
import {backend} from '../api';
import {Callout} from './Callout';
import {Icon} from './Icon';
import {prettyDuration, prettySize} from '../lib/format';
import type {PS5Console, PS5DecryptScope, PS5TransferStatus} from '../types';
import {isPS5TransferActive} from '../hooks/usePS5Transfer';
import {LocalNetworkAccess, isLANConnectionError} from '../features/desktop/LocalNetworkAccess';
import {DecryptRows, DecryptScopeButtons, defaultDecryptScope, gamesForOwner} from './DecryptScope';

const titles: Record<string, string> = {
    get preparing() { return uiText("准备读取控制台"); },
    get checking_console() { return uiText("唤醒 PS5"); },
    get connecting() { return uiText("连接 PS5"); },
    get need_power() { return uiText("等待 PS5 授权"); },
    get reading_list() { return uiText("读取存档目录"); },
    get cancelling() { return uiText("正在取消"); },
    get ready() { return uiText("选择解密范围"); },
    get choose_decrypt() { return uiText("选择存档槽"); },
    get download_preparing() { return uiText("准备下载"); },
    get download_checking_console() { return uiText("唤醒 PS5"); },
    get download_connecting() { return uiText("连接 PS5"); },
    get download_need_power() { return uiText("等待 PS5 授权"); },
    get downloading() { return uiText("下载存档"); },
    get downloaded() { return uiText("下载完成"); },
    get decrypting() { return uiText("解密存档"); },
    get importing() { return uiText("导入本地会话"); },
    get imported() { return uiText("存档已就绪"); },
    get failed() { return uiText("读取没有完成"); },
    get cancelled() { return uiText("读取已取消"); },
};

export function TransferDialog({
    status,
    console: target,
    error,
    canRetry,
    busy,
    onCancel,
    onRetry,
    onDownload,
    onDirectImport,
    onChooseDecrypt,
    onOpenImported,
    onOpenRawWorkspace,
    attempt,
    onClose,
    targetTitleId,
    openWorkspaceLabel,
    autoOpenWorkspace,
    initialScope,
}: {
    status: PS5TransferStatus | null;
    console: PS5Console | null;
    error?: string;
    canRetry: boolean;
    busy: boolean;
    onCancel: () => void;
    onRetry: () => void;
    onDownload?: (owner: string, scope: PS5DecryptScope, titleId: string) => void;
    onDirectImport?: (owner: string) => void;
    onChooseDecrypt?: (choiceId: string) => void;
    onOpenImported?: (path: string) => void;
    onOpenRawWorkspace?: (path: string) => void;
    attempt?: 'read' | 'download';
    onClose: () => void;
    targetTitleId?: string;
    openWorkspaceLabel?: string;
    autoOpenWorkspace?: boolean;
    initialScope?: PS5DecryptScope;
}) {
    const [selectedOwner, setSelectedOwner] = useState('');
    const autoOpened = useRef(false);
    const rawState = status?.state || '';
    const state = titles[rawState] ? rawState : 'failed';
    const isActive = isPS5TransferActive(status);
    const choosing = state === 'choose_decrypt';
    const [scope, setScope] = useState(() => targetTitleId ? 'game' as const : initialScope || defaultDecryptScope());
    const [gameId, setGameId] = useState(targetTitleId || '');
    const [regionIds, setRegionIds] = useState<string[]>([]);
    useEffect(() => {
        if (!targetTitleId) {
            setRegionIds([]);
            return;
        }
        let active = true;
        void backend.sameGameTitles(targetTitleId).then((rows) => {
            if (active) setRegionIds((rows || []).map((row) => row.titleId.trim().toUpperCase()));
        }).catch(() => {
            if (active) setRegionIds([]);
        });
        return () => {
            active = false;
        };
    }, [targetTitleId]);
    const [choiceId, setChoiceId] = useState('');
    const operation = status?.operation || '';
    const downloadMode = operation === 'download' || (!status && attempt === 'download');
    const isPowerState = state === 'need_power' || state === 'download_need_power';
    const backupOnly = status?.decryptScope === 'slot' && Boolean(status.totalImages) && !status.decryptSlot;
    const title = targetTitleId && (choosing || state === 'ready') ? uiText('选择接收用户与槽位') : targetTitleId && state === 'failed' ? uiText('导入尚未完成') :
        state === 'failed'
            ? `${downloadMode ? uiText("下载") : uiText("读取")}${uiText("没有")}${status ? uiText("完成") : uiText("开始")}`
            : state === 'cancelled' && downloadMode
              ? backupOnly
                  ? uiText("解密已取消")
                  : uiText("下载已取消")
              : titles[state] || uiText('读取控制台用户');
    const displayError = status?.error || error || '';
    const consoleLabel = target?.name || status?.name || 'PS5';
    const versionLabel = systemVersion(target?.version || status?.version, target?.firmware || status?.firmware);
    const host = target?.host || status?.host || '';
    const users = status?.users ?? [];
    const saves = status?.saves ?? [];
    const otherTitles = status?.otherTitles ?? [];
    const isRaw = Boolean(status?.raw);
    const downloadOwners = users.filter((user) => user.saveCount > 0);
    const effectiveOwner = users.some((user) => user.id === selectedOwner && user.saveCount > 0)
        ? selectedOwner
        : (downloadOwners[0]?.id ?? '');
    const downloadPercent =
        status && status.downloadEntries > 0
            ? Math.min(100, Math.round((status.downloadEntriesDone / status.downloadEntries) * 100))
            : 0;
    const decryptPhase = status?.decryptPhase ?? '';
    const decryptBytes = status?.decryptBytes ?? 0;
    const decryptTotalBytes = status?.decryptTotalBytes ?? 0;
    const decryptResultBytes = status?.decryptResultBytes ?? 0;
    const decryptResultTotalBytes = status?.decryptResultTotalBytes ?? 0;
    const decryptUploading = decryptPhase === 'uploading';
    const decryptProcessing = decryptPhase === 'processing';
    const decryptDownloading = decryptPhase === 'downloading';
    const transferRateSample = useRef<{phase: string; at: number; bytes: number} | null>(null);
    const [transferRate, setTransferRate] = useState(0);
    useEffect(() => {
        if (state !== 'decrypting' || (!decryptUploading && !decryptDownloading)) {
            transferRateSample.current = null;
            setTransferRate(0);
            return;
        }
        const activeBytes = decryptUploading ? decryptBytes : decryptResultBytes;
        const now = Date.now();
        const previous = transferRateSample.current;
        if (!previous || previous.phase !== decryptPhase || activeBytes < previous.bytes) {
            transferRateSample.current = {phase: decryptPhase, at: now, bytes: activeBytes};
            setTransferRate(0);
            return;
        }
        if (activeBytes === previous.bytes) return;
        const seconds = (now - previous.at) / 1000;
        transferRateSample.current = {phase: decryptPhase, at: now, bytes: activeBytes};
        if (seconds <= 0) return;
        const instant = (activeBytes - previous.bytes) / seconds;
        setTransferRate((current) => (current > 0 ? current * 0.65 + instant * 0.35 : instant));
    }, [state, decryptPhase, decryptBytes, decryptResultBytes, decryptUploading, decryptDownloading]);
    const decryptDeterminate =
        (decryptUploading && decryptBytes > 0 && decryptTotalBytes > 0) ||
        (decryptDownloading && decryptResultTotalBytes > 0);
    const decryptPercent =
        decryptUploading && decryptTotalBytes > 0
            ? Math.min(100, Math.round((decryptBytes / decryptTotalBytes) * 100))
            : decryptDownloading && decryptResultTotalBytes > 0
              ? Math.min(100, Math.round((decryptResultBytes / decryptResultTotalBytes) * 100))
              : 0;
    const rateTotal = decryptUploading ? decryptTotalBytes : decryptDownloading ? decryptResultTotalBytes : 0;
    const rateBytes = decryptUploading ? decryptBytes : decryptDownloading ? decryptResultBytes : 0;
    const rateEtaSeconds =
        transferRate > 0 && rateTotal > rateBytes ? (rateTotal - rateBytes) / transferRate : 0;
    const transferRateLabel = transferRate > 0 ? ` · ${prettySize(transferRate)}/s` : '';
    const etaLabel = rateEtaSeconds > 0 ? `${uiText(" · 剩余约 ")}${prettyDuration(rateEtaSeconds)}` : '';
    let decryptServiceLabel = uiText("正在连接 存档服务…");
    let decryptServiceState = 'pending';
    if (decryptUploading) {
        decryptServiceState = decryptBytes > 0 ? 'connected' : 'uploading';
        decryptServiceLabel = decryptBytes > 0 ? uiText("存档服务 在线 · 正在上传存档") : uiText("正在向 存档服务 上传存档");
    } else if (decryptProcessing) {
        decryptServiceLabel = uiText('存档服务 在线 · 服务端解密中');
        decryptServiceState = 'connected';
    } else if (decryptDownloading) {
        decryptServiceLabel = uiText('存档服务 在线 · 正在接收结果');
        decryptServiceState = 'connected';
    }
    let decryptProgressLabel = uiText("正在建立与 存档服务 的连接");
    if (decryptUploading) {
        decryptProgressLabel =
            decryptBytes > 0 && decryptTotalBytes > 0
                ? `${uiText("加密存档包（ZIP） · ")}${prettySize(decryptBytes)} / ${prettySize(decryptTotalBytes)} · ${decryptPercent}%${transferRateLabel}${etaLabel}`
                : uiText("加密存档包（ZIP） · 等待上传响应");
    } else if (decryptProcessing) {
        decryptProgressLabel = uiText('加密存档包上传完成 · 服务端解密中');
    } else if (decryptDownloading) {
        decryptProgressLabel =
            decryptResultTotalBytes > 0
                ? `${prettySize(decryptResultBytes)} / ${prettySize(decryptResultTotalBytes)} · ${decryptPercent}%${transferRateLabel}${etaLabel}`
                : `${prettySize(decryptResultBytes)}${uiText(" 已下载")}${transferRateLabel}`;
    }
    const showDownloadAction = state === 'ready' && Boolean(onDownload) && Boolean(effectiveOwner) && !onDirectImport;
    const showDirectImport = state === 'ready' && Boolean(onDirectImport) && Boolean(effectiveOwner);
    const showOpenImported =
        state === 'imported' && !isRaw && Boolean(status?.localSavePath) && Boolean(onOpenImported);
    const showOpenRawWorkspace =
        state === 'imported' &&
        isRaw &&
        Boolean(status?.workspacePath || status?.localSavePath) &&
        Boolean(onOpenRawWorkspace);
    useEffect(() => {
        if (!autoOpenWorkspace || autoOpened.current || !showOpenRawWorkspace) return;
        autoOpened.current = true;
        onOpenRawWorkspace?.(status?.workspacePath || status?.localSavePath || '');
    }, [autoOpenWorkspace, showOpenRawWorkspace, onOpenRawWorkspace, status?.workspacePath, status?.localSavePath]);

    const ownerGames = useMemo(() => gamesForOwner(saves, effectiveOwner), [saves, effectiveOwner]);
    const targetID = targetTitleId?.trim().toUpperCase();
    const games = useMemo(() => ownerGames.filter(row => !targetID || row.id === targetID || regionIds.includes(row.id)), [ownerGames, targetID, regionIds]);
    const game = games.length === 1 ? games[0] : games.find((row) => row.id === gameId);
    const titleId = scope === 'all' ? '' : (game?.id ?? '');
    const slots = (status?.decryptChoices ?? []).map(({id, name, size}) => ({
        id,
        title: name.replace(/^sdimg_/, ''),
        detail: name,
        size,
    }));
    const selection = slots.find((row) => row.id === choiceId);
    const currentGame = saves.find(
        (save) => save.titleId === status?.decryptTitleId && save.owner === status?.owner,
    );
    const selectedRow = choosing ? selection : scope === 'all' ? undefined : game;
    const ownerLabel = status?.ownerName || status?.owner || uiText('控制台用户');
    const totalSize = games.reduce((sum, row) => sum + row.size, 0);
    const summary =
        scope === 'all'
            ? uiText("下载并解密该用户在以下游戏中的全部存档槽。")
            : scope === 'game'
              ? uiText("仅下载所选游戏，解密其中的全部存档槽。")
              : uiText("先下载所选游戏，再选择一个槽位解密。其余槽位只保留加密备份。");
    return (
        <div className="pairing-overlay" role="presentation">
            <section
                key={state}
                className={`pairing-dialog transfer-dialog${state === 'ready' || choosing ? ' transfer-dialog-wide decrypt-dialog' : ''}`}
                role="dialog"
                aria-modal="true"
                aria-labelledby="transfer-dialog-title"
            >
                <header className="pairing-dialog-head">
                    <span className="pairing-dialog-mark">
                        <Icon name="download" size={24} />
                    </span>
                    <div className="pairing-dialog-title">
                        <h2 id="transfer-dialog-title">{title}</h2>
                    </div>
                    {!isActive && (
                        <button type="button" className="pairing-close" aria-label={uiText("关闭")} onClick={onClose}>
                            <Icon name="x" size={18} />
                        </button>
                    )}
                </header>

                <div className="pairing-console">
                    <span className="pairing-console-icon" aria-hidden="true">
                        <Icon name="console" size={20} />
                    </span>
                    <div>
                        <strong>{consoleLabel}</strong>
                        <small>
                            {host || uiText('局域网主机')}
                            {versionLabel ? `${uiText(" · 系统版本 ")}${versionLabel}` : ''}
                        </small>
                    </div>
                </div>

                {isActive && isPowerState && (
                    <div className="transfer-power-state" role="status" aria-live="polite">
                        <span className="transfer-power-mark" aria-hidden="true">
                            <Icon name="power" size={30} />
                        </span>
                        <h3>{uiText("按住 PS5 电源键")}</h3>
                        <p>{`${uiText("听到鸣响后立即松开。PS5 确认授权后，应用会自动继续")}${downloadMode ? uiText("下载") : uiText("读取")}。`}</p>
                    </div>
                )}

                {isActive && !isPowerState && !choosing && (
                    <div className="pairing-active-status" role="status" aria-live="polite">
                        {state !== 'downloading' && state !== 'decrypting' && (
                            <div className="pairing-spinner" aria-hidden="true" />
                        )}
                        <p>
                            {status?.message ||
                                (downloadMode ? uiText("正在准备下载控制台存档…") : uiText("正在准备读取控制台用户列表…"))}
                        </p>
                        {state === 'decrypting' && (
                            <div className="transfer-decrypt">
                                <div
                                    className="transfer-service-state"
                                    data-state={decryptServiceState}
                                    role="status"
                                    aria-live="polite"
                                >
                                    <span className="transfer-service-dot" aria-hidden="true" />
                                    <span>{decryptServiceLabel}</span>
                                </div>
                                <div
                                    className={`transfer-download-bar${decryptDeterminate ? '' : ' is-indeterminate'}`}
                                    role="progressbar"
                                    aria-label={uiText("存档服务 解密进度")}
                                    aria-valuemin={0}
                                    aria-valuemax={decryptDeterminate ? 100 : undefined}
                                    aria-valuenow={decryptDeterminate ? decryptPercent : undefined}
                                >
                                    {decryptDeterminate ? (
                                        <span style={{width: `${decryptPercent}%`}} />
                                    ) : (
                                        <span />
                                    )}
                                </div>
                                <p className="transfer-download-count">{decryptProgressLabel}</p>
                            </div>
                        )}
                        {state === 'downloading' && (
                            <>
                                <div
                                    className="transfer-download-bar"
                                    role="progressbar"
                                    aria-valuemin={0}
                                    aria-valuemax={status?.downloadEntries ?? 0}
                                    aria-valuenow={status?.downloadEntriesDone ?? 0}
                                >
                                    <span style={{width: `${downloadPercent}%`}} />
                                </div>
                                <p className="transfer-download-count">
                                    {uiText("已完成")} {status?.downloadEntriesDone ?? 0} / {status?.downloadEntries ?? 0}{' '}
                                    {uiText("个目录")} {(status?.downloadBytes ?? 0) > 0
                                        ? ` · ${prettySize(status?.downloadBytes ?? 0)}`
                                        : ''}
                                </p>
                            </>
                        )}
                    </div>
                )}

                {state === 'ready' && (
                    <>
                        <div className="transfer-section">
                            <div className="transfer-section-head">
                                <span>{uiText("控制台用户")}</span>
                                <span>{users.length}</span>
                            </div>
                            {users.length > 0 ? (
                                <ul
                                    className="transfer-user-list"
                                    role="radiogroup"
                                    aria-label={uiText(onDirectImport?"选择目标用户":"选择要下载存档的控制台用户")}
                                >
                                    {users.map((user) => {
                                        const selected = user.id === effectiveOwner;
                                        return (
                                            <li key={user.id}>
                                                <button
                                                    type="button"
                                                    role="radio"
                                                    aria-checked={selected}
                                                    className="transfer-user-choice"
                                                    disabled={user.saveCount <= 0}
                                                    title={
                                                        user.saveCount <= 0
                                                            ? uiText("该用户没有可下载的存档")
                                                            : undefined
                                                    }
                                                    onClick={() => {
                                                        if (user.id !== effectiveOwner) setGameId('');
                                                        setSelectedOwner(user.id);
                                                    }}
                                                >
                                                    <span className="transfer-user-avatar" aria-hidden="true">
                                                        <Icon name="user" size={18} />
                                                    </span>
                                                    <div className="transfer-user-name">
                                                        <strong>{user.name || user.id}</strong>
                                                        <small>{uiText("用户 ID")} {user.id}</small>
                                                    </div>
                                                    <span className="transfer-user-count">
                                                        {user.saveCount} {uiText("个目录")}</span>
                                                </button>
                                            </li>
                                        );
                                    })}
                                </ul>
                            ) : (
                                <p className="transfer-empty">{uiText("没有在存档目录中找到控制台用户。")}</p>
                            )}
                        </div>

                        <div className="transfer-section">
                            <div className="transfer-section-head">
                                <span>{targetTitleId ? uiText('目标游戏与槽位') : uiText("解密范围")}</span>
                                <span>
                                    {games.length} {uiText("款游戏 ·")} {prettySize(totalSize)}
                                </span>
                            </div>
                            {targetTitleId ? <p className="decrypt-hint">{uiText("导入目标：")} {targetTitleId} {uiText("· 先匹配这位用户已有的游戏与槽位。匹配成功后才能继续；不要提前删除主机存档。")}</p> : <DecryptScopeButtons scope={scope} onChange={setScope} />}
                            <p className="decrypt-hint">{summary}</p>
                            {targetTitleId && games.length === 0 && <Callout tone="warn" title={uiText('这位用户没有匹配的游戏存档')}>
                                {uiText('已读到主机用户与目录，但没有识别到这位用户的目标游戏槽位。这不等于配对失效。先切换上方用户；仍为空时，用该用户启动目标游戏并保存一次，退出游戏后点「重新读取」。请核对 Title ID 与地区版本，暂时不要解除配对或删除主机存档。')}
                            </Callout>}
                            {targetTitleId && games.length === 0 && ownerGames.length>0 && <details className="transfer-other-details"><summary>{uiText('查看这位用户已识别的游戏')} ({ownerGames.length})</summary><ul>{ownerGames.map(game=><li key={game.id}>{game.title} · <code>{game.id}</code></li>)}</ul></details>}
                            <DecryptRows
                                key={effectiveOwner + scope}
                                rows={games}
                                selected={titleId}
                                onSelect={scope === 'all' ? undefined : setGameId}
                            />
                        </div>
                        {otherTitles.length > 0 && (
                            <details className="transfer-other-details">
                                <summary>
                                    <span>{uiText("其他游戏")}</span>
                                    <span>{otherTitles.length} {uiText("个 · 仅识别")}</span>
                                </summary>
                                <p className="transfer-other-hint">
                                    {uiText("下载后会按 Title ID / param.sfo\n                                    自动识别并路由到游戏模块；未接入模块的存档进入 Raw 工作区。")}</p>
                                <div className="transfer-title-list">
                                    {otherTitles.map((item) => (
                                        <div className="transfer-title-chip" key={item.titleId}>
                                            <div>
                                                <strong>{item.name || item.titleId}</strong>
                                                <small>
                                                    {item.titleId}
                                                    {item.platform ? ` · ${item.platform.toUpperCase()}` : ''}
                                                </small>
                                            </div>
                                            <span>{item.saveCount} {uiText("个存档")}</span>
                                        </div>
                                    ))}
                                </div>
                            </details>
                        )}
                    </>
                )}

                {choosing && (
                    <div className="transfer-section">
                        <div className="transfer-section-head">
                            <span>
                                {currentGame?.titleName || status?.decryptTitleId} · {ownerLabel}
                            </span>
                            <span>{slots.length} {uiText("个存档槽")}</span>
                        </div>
                        <p className="decrypt-hint">
                            {uiText("游戏已备份到本机。只把选中的一个镜像打包为 ZIP，提交给存档服务；槽位名称来自 PS5 文件名。")}</p>
                        <DecryptRows rows={slots} selected={choiceId} onSelect={setChoiceId} slots />
                    </div>
                )}
                {(state === 'ready' || choosing) && displayError && (
                    <p className="decrypt-error" role="alert">
                        {displayError}
                    </p>
                )}
                {state === 'imported' && (
                    <div className="pairing-result" role="status">
                        <span className="pairing-result-icon is-success">
                            <Icon name="check" size={28} />
                        </span>
                        <h3>
                            {status?.decryptSlot
                                ? uiText("已解密 ") + status.decryptSlot.replace(/^sdimg_/, '')
                                : uiText("解密完成")}
                        </h3>
                        <p>
                            {ownerLabel} {uiText("· 已解密")} {status?.decryptSlot ? 1 : status?.totalImages} /{' '}
                            {status?.totalImages} {uiText("个存档镜像")}</p>
                        <p className="transfer-empty">
                            {uiText("已在本机保留")} {prettySize(status?.downloadBytes ?? 0)} {uiText("原始备份")} {status?.decryptSlot && (status.totalImages ?? 0) > 1 ? uiText("，其余槽位保持加密") : ''}
                            。
                        </p>
                    </div>
                )}
                {state === 'failed' && (
                    <div className="pairing-result" role="alert">
                        <span className="pairing-result-icon is-error">
                            <Icon name="alert" size={28} />
                        </span>
                        <h3>{targetTitleId ? uiText("导入尚未完成") : `${downloadMode ? uiText("下载") : uiText("读取")}${uiText("没有")}${status ? uiText("完成") : uiText("开始")}`}</h3>
                        <p>{displayError || uiText('请确认 PS5 保持开机，并在出现电源键提示时按一次主机电源键。')}</p>
                        {targetTitleId && /槽位|剧情槽|存档目录/.test(displayError) && <Callout tone="info" title={uiText('下一步怎么做')}>
                            <ol><li>{uiText('核对目标用户、游戏 Title ID 和版本。')}</li><li>{uiText('用该用户进入游戏，生成与导入文件同类型的保存：自动保存对应自动槽，手动保存对应手动槽。')}</li><li>{uiText('退出游戏后重新读取槽位。仍无法匹配时，保留原始备份并记录完整错误，不要改文件名强行导入。')}</li></ol>
                        </Callout>}
                        {isLANConnectionError(displayError) && <LocalNetworkAccess compact connectionError={displayError}/>}
                    </div>
                )}

                {state === 'cancelled' && (
                    <div className="pairing-result" role="status">
                        <span className="pairing-result-icon">
                            <Icon name="console" size={28} />
                        </span>
                        <h3>{title}</h3>
                        <p>
                            {backupOnly
                                ? uiText("已保留本机加密备份，未向存档服务提交镜像。")
                                : downloadMode
                                  ? uiText("下载已取消，控制台连接已经关闭。")
                                  : uiText("控制台连接已经关闭，可以重新开始读取。")}
                        </p>
                    </div>
                )}

                <div className="pairing-dialog-actions">
                    {(choosing || (state === 'ready' && scope !== 'all')) && (
                        <div className="decrypt-selection" aria-live="polite">
                            <strong title={selectedRow?.title}>
                                {selectedRow?.title || (choosing ? uiText("请选择存档槽") : uiText("请选择游戏"))}
                            </strong>
                            {selectedRow && (
                                <small>
                                    {choosing ? uiText("仅解密此槽") : selectedRow.id} ·{' '}
                                    {prettySize(selectedRow.size)}
                                </small>
                            )}
                        </div>
                    )}
                    {isActive && (
                        <button type="button" className="btn" onClick={onClose}>
                            {uiText("转到后台")}</button>
                    )}
                    {isActive && state !== 'cancelling' && (
                        <button type="button" className="btn" onClick={onCancel}>
                            {choosing ? uiText("取消解密") : downloadMode ? uiText("取消下载") : uiText("取消读取")}
                        </button>
                    )}
                    {choosing && (
                        <button
                            className="btn primary"
                            type="button"
                            disabled={busy || !onChooseDecrypt || !selection}
                            onClick={() => selection && onChooseDecrypt?.(selection.id)}
                        >
                            {uiText("解密所选槽位")}</button>
                    )}
                    {!isActive && (
                        <>
                            {(!downloadMode || Boolean(targetTitleId)) &&
                                (state === 'ready' || state === 'failed' || state === 'cancelled') &&
                                canRetry && (
                                    <button type="button" className="btn" disabled={busy} onClick={onRetry}>
                                        <Icon name="refresh" size={15} />
                                        {uiText("重新读取")}</button>
                                )}
                            <button
                                type="button"
                                className={`btn${showDownloadAction || showDirectImport || showOpenImported ? '' : ' primary'}`}
                                onClick={onClose}
                            >
                                {state === 'ready' ? uiText("关闭") : uiText("完成")}
                            </button>
                            {showDownloadAction && (
                                <button
                                    type="button"
                                    className="btn primary"
                                    disabled={busy || !games.length || (scope !== 'all' && !titleId)}
                                    onClick={() => onDownload?.(effectiveOwner, scope, titleId)}
                                >
                                    <Icon name="download" size={15} />
                                    {scope === 'slot'
                                        ? uiText("下载并选择槽位")
                                        : scope === 'game'
                                          ? uiText("下载并解密该游戏")
                                          : uiText("下载并全部解密")}
                                </button>
                            )}
                            {showDirectImport && (
                                <button
                                    type="button"
                                    className="btn primary"
                                    disabled={busy || !games.length}
                                    onClick={() => onDirectImport?.(effectiveOwner)}
                                >
                                    <Icon name="upload" size={15} />
                                    {uiText("导入到这台 PS5")}</button>
                            )}
                            {showOpenRawWorkspace && (
                                <button
                                    type="button"
                                    className="btn primary"
                                    onClick={() =>
                                        onOpenRawWorkspace?.(
                                            status?.workspacePath || status?.localSavePath || '',
                                        )
                                    }
                                >
                                    <Icon name="folder" size={15} />
                                    {openWorkspaceLabel || uiText('打开 Raw 工作区')}
                                </button>
                            )}
                            {showOpenImported && (
                                <button
                                    type="button"
                                    className="btn primary"
                                    onClick={() => onOpenImported?.(status?.localSavePath || '')}
                                >
                                    <Icon name="pencil" size={15} />
                                    {uiText("在编辑器中打开")}</button>
                            )}
                        </>
                    )}
                </div>
            </section>
        </div>
    );
}

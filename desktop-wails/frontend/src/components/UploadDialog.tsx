import './upload-success.css';
import {uiText} from '../i18n';
import {LocalNetworkAccess, isLANConnectionError} from '../features/desktop/LocalNetworkAccess';
import {copyText} from '../lib/clipboard';
import {OperationProgress} from './OperationProgress';
import {systemVersion} from '../lib/format';
import {useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {usePS5Upload} from '../hooks/usePS5Upload';
import {moduleById} from '../game-modules';
import {cleanError, fileLeaf, prettySize} from '../lib/format';
import {slotIsAutosave, slotLabelForModule} from '../lib/slots';
import type {PS5UploadStatus} from '../types';
import {Callout} from './Callout';
import {Icon} from './Icon';
import {UploadSuccessSupport} from './SupportAuthorLink';
import {PS5TransferHelp} from './PS5TransferHelp';

const activeStates = new Set([
    'upload_preparing',
    'upload_encrypting',
    'upload_verifying',
    'upload_waiting_console',
    'upload_transferring',
    'upload_waiting_receipts',
    'cancelling',
]);

const titles: Record<string, string> = {
    get upload_ready() { return uiText("确认传回 PS5"); },
    get upload_preparing() { return uiText("准备传回内容"); },
    get upload_encrypting() { return uiText("重新加密修改的存档"); },
    get upload_verifying() { return uiText("校验加密结果"); },
    get upload_waiting_console() { return uiText("等待 PS5 连接"); },
    get upload_transferring() { return uiText("正在传回 PS5"); },
    get upload_waiting_receipts() { return uiText("等待 PS5 确认"); },
    get upload_complete() { return uiText("已传回 PS5"); },
    get failed() { return uiText("传回没有完成"); },
    get cancelled() { return uiText("传回已取消"); },
    get cancelling() { return uiText("正在取消传回"); },
};

export function UploadDialog({
    embedded=false,
    onActiveChange,
    open,
    packPath,
    onClose,
    onNotice,
}: {
    embedded?: boolean;
    onActiveChange?: (active:boolean)=>void;
    open: boolean;
    packPath: string;
    onClose: () => void;
    onNotice?: (kind: 'ok' | 'error', text: string) => void;
}) {
    const upload = usePS5Upload(open, packPath);
    const [confirmed, setConfirmed] = useState(false);
    const [verifyRoundTrip,setVerifyRoundTrip]=useState(false);
    useEffect(()=>{if(open)setVerifyRoundTrip(false);},[open,packPath]);
    const completedNotice = useRef(false);
    const status = upload.status;
    const rawState = status?.state || '';
    const state = rawState === 'upload_ready' ? '' : rawState;
    const active = activeStates.has(rawState);
    useEffect(()=>{onActiveChange?.(active||upload.starting||upload.loading);},[active,upload.starting,upload.loading,onActiveChange]);
    const title = rawState==='upload_complete'?uiText('传回结果'):upload.loading
        ? uiText("检查传回内容")
        : (titles[rawState] || (upload.preview ? uiText("确认传回 PS5") : uiText("传回 PS5")));
    const displayError = upload.localError || status?.error || '';
    const diagnosticId = /（诊断编号 ([a-zA-Z0-9]{10})）/.exec(displayError)?.[1];
    const [copyMessage, setCopyMessage] = useState('');
    const [successCopy,setSuccessCopy]=useState('');
    useEffect(()=>{setSuccessCopy('');},[open,packPath]);
    const [manualReport, setManualReport] = useState('');
    useEffect(() => {
        setCopyMessage('');
        setManualReport('');
    }, [diagnosticId]);
    async function copyDiagnostic() {
        if (!diagnosticId) return;
        let report = '';
        try {
            report = await backend.ps5ReturnDiagnostic(diagnosticId);
            await copyText(report);
            setManualReport('');
            setCopyMessage(uiText("已复制诊断，可粘贴给开发者。"));
        } catch {
            setManualReport(report);
            setCopyMessage(report
                ? uiText("无法写入剪贴板，请点选下方内容并按 Ctrl+C 复制。")
                : uiText("请重新检查，或在「设置 → 客户端日志」中搜索上面的诊断编号。"));
        }
    }
    const backupPath = status?.backupPath || upload.preview?.backupPath || '';
    const consoleName = status?.name || upload.preview?.name || 'PS5';
    const host = status?.host || upload.preview?.host || '';
    const firmware = systemVersion(undefined,status?.firmware || upload.preview?.firmware);
    const ownerLabel = status?.ownerName || status?.owner || upload.preview?.ownerName || upload.preview?.owner || '';

    useEffect(() => {
        setConfirmed(false);
    }, [upload.preview?.confirmationToken]);

    useEffect(() => {
        if (!open) {
            completedNotice.current = false;
            return;
        }
        if (rawState === 'upload_complete' && !completedNotice.current) {
            completedNotice.current = true;
            onNotice?.('ok', uiText("存档已成功传回 PS5"));
        }
    }, [onNotice, open, rawState]);

    if (!open) return null;

    const preview = upload.preview;
    const module = moduleById(status?.moduleId || preview?.moduleId);
    const changedSlots = status?.changedSlots ?? preview?.changedSlots ?? [];
    const encryptedNames = status?.changedSaveNames?.length ? status.changedSaveNames : (preview?.changedImages || []).map(image => fileLeaf(image.remotePath || image.name));
    const autosaveChanged = module ? changedSlots.some((slotName) => slotIsAutosave(module, slotName)) : false;
    const manualChanged = module ? changedSlots.some((slotName) => !slotIsAutosave(module, slotName)) : false;
    const onlyAutosaveChanged = autosaveChanged && !manualChanged;
    const changedSlotLabel = (slotName: string): string => {
        if (!module) return slotName;
        const label = slotLabelForModule(module, slotName);
        return label && label !== slotName ? `${label}（${slotName}）` : (label || slotName);
    };
    const autosaveLabel = module
        ? Array.from(new Set(
            changedSlots
                .filter((slotName) => slotIsAutosave(module, slotName))
                .map((slotName) => slotLabelForModule(module, slotName)),
        )).join('、')
        : '';
    const manualLabel = module
        ? Array.from(new Set(
            changedSlots
                .filter((slotName) => !slotIsAutosave(module, slotName))
                .map((slotName) => slotLabelForModule(module, slotName)),
        )).join('、')
        : '';
    const percent = state === 'upload_transferring' && upload.status && upload.status.bytesTotal > 0
        ? Math.max(0, Math.min(100, Math.round((upload.status.bytesDone / upload.status.bytesTotal) * 100)))
        : state === 'upload_transferring' && upload.status && upload.status.filesTotal > 0
            ? Math.max(0, Math.min(100, Math.round((upload.status.filesDone / upload.status.filesTotal) * 100)))
            : 0;
    const showPreview = !active && rawState !== 'upload_complete' && rawState !== 'failed' &&
        rawState !== 'cancelled' && Boolean(preview) && !upload.loading;
    const showFailure = rawState === 'failed' || rawState === 'cancelled';
    const showStartError = Boolean(upload.localError) && !active && !showPreview && rawState !== 'upload_complete';
    const checkFailed = showStartError && !rawState && !preview;

    return (
        <div className={embedded?"ps5-import-embedded":"pairing-overlay"} role="presentation">
            <section
                className={`pairing-dialog upload-dialog${rawState==='upload_complete'?' is-complete':''}`}
                role={embedded?"group":"dialog"}
                aria-modal={embedded?undefined:true}
                aria-labelledby="upload-dialog-title"
            >
                <header className="pairing-dialog-head">
                    <span className="pairing-dialog-mark">
                        <Icon name={rawState==='upload_complete'?'check':'upload'} size={24}/>
                    </span>
                    <div className="pairing-dialog-title">
                        <h2 id="upload-dialog-title">{title}</h2>
                    </div>
                    {!active && (
                        <button type="button" className="pairing-close" aria-label={uiText("关闭")} onClick={onClose}>
                            <Icon name="x" size={18}/>
                        </button>
                    )}
                </header>

                {rawState!=='upload_complete'&&(preview || status) && (
                    <div className="pairing-console">
                        <span className="pairing-console-icon" aria-hidden="true">
                            <Icon name="console" size={20}/>
                        </span>
                        <div>
                            <strong>{consoleName}</strong>
                            <small>
                                {host || uiText('局域网主机')}
                                {firmware ? `${uiText(" · 系统版本 ")}${firmware}` : ''}
                                {ownerLabel ? ` · ${ownerLabel}` : ''}
                            </small>
                        </div>
                    </div>
                )}

                {rawState!=='upload_complete'&&(encryptedNames.length > 0 || changedSlots.length > 0) && (
                    <Callout tone="info" title={uiText("本次传回的存档槽")} className="upload-warning">
                        <strong>{(encryptedNames.length ? encryptedNames : changedSlots.map(changedSlotLabel)).join('、')}</strong>
                        {encryptedNames.length > 0 && changedSlots.length > 0 && <p>{uiText('内部文件：')}{changedSlots.map(changedSlotLabel).join('、')}</p>}
                        <p>{uiText("槽位是同一游戏的不同存档进度，彼此独立。传回后在游戏「加载游戏」中选择上面的槽位，修改不会自动同步到其他槽。")}</p>
                    </Callout>
                )}

                {showPreview && preview && (
                    <>
                        <Callout tone="warn" title={uiText("传回前请先处理 PS5 上的旧存档")} className="upload-warning">
                            {uiText("PS5 提示「无法传输数据」时，可能是目标游戏的旧存档仍在主机上。请先确认备份完整且可恢复，再仅删除目标用户下本游戏的旧存档，然后选择")}<strong> xcsaveps5 </strong>
                            {uiText("接收。本应用不会自动删除或覆盖主机数据；只有你在主机上确认接收后，文件才会写入。\n                            接收完成后，请在游戏「加载游戏」里明确选择本次修改的槽位，不要只点「继续游戏」。")}</Callout>

                        <PS5TransferHelp/>
                        <div className="transfer-section upload-summary">
                            <div className="transfer-section-head">
                                <span>{uiText("本次将修改并传回")}</span>
                                <span>{preview.changedImages.length} {uiText("个镜像")}</span>
                            </div>
                            <div className="transfer-title-list">
                                {preview.entries.map((entry) => (
                                    <div className="transfer-title-chip" key={entry.id}>
                                        <div>
                                            <strong>{entry.titleName || entry.titleId}</strong>
                                            <small>{entry.titleId} {uiText("· 用户")} {ownerLabel || preview.owner}</small>
                                        </div>
                                        <span>{entry.fileCount} {uiText("个文件 ·")} {prettySize(entry.size)}</span>
                                    </div>
                                ))}
                            </div>
                            <div className="upload-changed-list" aria-label={uiText("修改的存档槽与镜像")}>
                                {preview.changedImages.map((image) => (
                                    <div className="upload-changed-row" key={image.prefix}>
                                        <div>
                                            <strong>{fileLeaf(image.remotePath || image.name)}</strong>
                                            <small>
                                                {image.changedSlots && image.changedSlots.length > 0
                                                    ? image.changedSlots.map(changedSlotLabel).join('、')
                                                    : uiText("内容已修改")}
                                            </small>
                                        </div>
                                        <span>{prettySize(image.size)}</span>
                                    </div>
                                ))}
                            </div>
                            {changedSlots.length > 0 && (
                                <p className="upload-backup-line">
                                    <Icon name="layers" size={14}/>
                                    <span>{uiText("修改的存档槽：")} {changedSlots.map((slotName) => changedSlotLabel(slotName)).join('、')}</span>
                                </p>
                            )}
                            {onlyAutosaveChanged && (
                                <Callout tone="warn" title={uiText("本次只修改了自动保存槽")} className="upload-warning">
                                    {uiText("本次只修改了自动保存槽（")} {autosaveLabel}{uiText("）；请在 PS5 上加载对应进度，或切换到目标存档槽后重新修改传回。")}</Callout>
                            )}
                            {autosaveChanged && manualChanged && (
                                <Callout tone="info" title={uiText("同时修改了自动保存槽与手动存档槽")} className="upload-warning">
                                    {uiText("本次包含自动保存槽（")} {autosaveLabel}{uiText("）与手动存档槽（")} {manualLabel}{uiText("）。请在 PS5 上分别加载对应存档查看，\n                                    修改不会自动同步到其他槽位。")}</Callout>
                            )}
                            <p className="upload-backup-line">
                                <Icon name="shield" size={14}/>
                                <span>
                                    {preview?.directImport
                                        ? uiText("本次将传回导入的存档。若主机已有本游戏的存档，请先备份并确认可恢复，再处理旧存档。")
                                        : uiText("已校验原始加密备份；本次只会重新加密上面列出的镜像，其余镜像按原样传回。")}
                                </span>
                            </p>
                            {backupPath && !preview?.directImport && (
                                <p className="upload-backup-line upload-backup-path">
                                    <Icon name="folder" size={14}/>
                                    <span title={backupPath}>{uiText("本地备份保留在：")} {backupPath}</span>
                                </p>
                            )}
                        </div>

                        {preview?.provider === 'moon' && <Callout tone="warn" title={uiText("SaveNexus(CN) 回传")} className="upload-warning">
                            {uiText("确认后将把修改的镜像交给 SaveNexus(CN) 处理，并预占本次回传次数。仅在 PS5 确认接收后提交成功回执。")}</Callout>}
                        <label className="upload-verify-option">
                            <input type="checkbox" checked={verifyRoundTrip} disabled={upload.starting}
                                onChange={e=>setVerifyRoundTrip(e.target.checked)}/>
                            <span><strong>{uiText("额外重新解密校验（可选）")}</strong>
                                <small>{uiText("将加密结果再次解密并与修改内容比对，会增加处理时间和服务用量。默认关闭。")}</small>
                            </span>
                        </label>
                        <label className="upload-confirm">
                            <input
                                type="checkbox"
                                checked={confirmed}
                                disabled={upload.starting}
                                onChange={(event) => setConfirmed(event.target.checked)}
                            />
                            <span>
                                {uiText("我已确认备份完整且可恢复，并处理好 PS5 目标用户下本游戏的旧存档，确认将以上存档传回这台 PS5。")}</span>
                        </label>

                        {displayError && (
                            <Callout tone="danger" title={uiText("无法开始传回")} className="upload-warning">
                                {cleanError(displayError)}
                            </Callout>
                        )}
                    </>
                )}

                {(upload.loading || active) && (
                    <div className="pairing-active-status" role="status" aria-live="polite">
                        <div className="pairing-spinner" aria-hidden="true"/>
                        <p>{status?.message || (upload.loading ? uiText("正在检查下载记录、备份与修改内容…") : uiText("正在准备传回内容…"))}</p>

                        {(state === 'upload_encrypting' || state === 'upload_verifying') && status && (
                            <OperationProgress state={{
                                phase:status.encryptionPhase||'preparing',
                                startedAt:status.startedAt,phaseStartedAt:status.phaseStartedAt,
                                filesDone:status.encryptionDone,filesTotal:status.encryptionTotal,
                                uploadedBytes:status.encryptionUploadedBytes,uploadTotalBytes:status.encryptionUploadTotalBytes,
                                downloadedBytes:status.encryptionDownloadedBytes,downloadTotalBytes:status.encryptionDownloadTotalBytes,
                            }} label={state==='upload_verifying'?uiText("额外重新解密校验 · ")+({uploading:uiText("上传结果"),processing:uiText("服务处理中"),downloading:uiText("接收校验数据")}[status.encryptionPhase||'processing']||uiText('准备校验')):undefined}
                                stages={['preparing','uploading','processing','downloading']}/>
                        )}
                        {(upload.loading || state==='upload_preparing') && <OperationProgress state={{phase:'preparing',startedAt:status?.startedAt}} label={uiText("检查备份并准备传回")}/>}
                        {status && (state==='upload_encrypting'||state==='upload_verifying') && <p className="transfer-empty">
                            {status.verifyRoundTrip?uiText("已开启额外校验，通过后再连接 PS5。"):uiText("额外重新解密校验未开启，加密结果检查完成后连接 PS5。")}
                        </p>}

                        {state === 'upload_waiting_console' && (
                            <div className="pairing-guide upload-guide">
                                <div className="pairing-guide-step">
                                    <span>1</span>
                                    <div>
                                        <strong>{uiText("确认旧存档已删除")}</strong>
                                        <small>{uiText("如主机仍有本游戏的旧存档，先取消传输并确认备份可恢复，再仅删除目标用户下该游戏的旧存档。")}</small>
                                    </div>
                                </div>
                                <div className="pairing-guide-step">
                                    <span>2</span>
                                    <div>
                                        <strong>{uiText("在 PS5 打开数据传输")}</strong>
                                        <small>{uiText("设置 → 系统 → 系统软件 → 数据传输。")}</small>
                                    </div>
                                </div>
                                <div className="pairing-guide-step">
                                    <span>3</span>
                                    <div>
                                        <strong>{uiText("选择 xcsaveps5 并确认接收")}</strong>
                                        <small>{uiText("选择本机后，按主机提示选择用户与存档并确认；传输会立即开始。")}</small>
                                    </div>
                                </div>
                                <div className="pairing-guide-step">
                                    <span>4</span>
                                    <div>
                                        <strong>{uiText("在游戏里加载修改的槽位")}</strong>
                                        <small>{uiText("重启游戏后进入「加载游戏」，明确选择本次修改的槽位；不要只点「继续游戏」。")}</small>
                                    </div>
                                </div>
                            </div>
                        )}

                        {state === 'upload_transferring' && upload.status && (
                            <div className="upload-progress">
                                <div
                                    className="transfer-download-bar"
                                    role="progressbar"
                                    aria-label={uiText("传回 PS5 进度")}
                                    aria-valuemin={0}
                                    aria-valuemax={upload.status.bytesTotal > 0 ? upload.status.bytesTotal : upload.status.filesTotal}
                                    aria-valuenow={upload.status.bytesTotal > 0 ? upload.status.bytesDone : upload.status.filesDone}
                                >
                                    <span style={{width: `${percent}%`}}/>
                                </div>
                                <p className="transfer-download-count">
                                    {uiText("已完成")} {upload.status.filesDone} / {upload.status.filesTotal} {uiText("个文件")} {upload.status.bytesTotal > 0
                                        ? ` · ${prettySize(upload.status.bytesDone)} / ${prettySize(upload.status.bytesTotal)}`
                                        : ''}
                                </p>
                                {upload.status.file && (
                                    <p className="transfer-download-count">{uiText("正在传回：")} {fileLeaf(upload.status.file)}</p>
                                )}
                            </div>
                        )}

                        {state === 'upload_waiting_receipts' && (
                            <Callout tone="info" title={uiText("文件已发送，等待主机确认")} className="upload-warning">
                                {uiText("请保持 PS5 与电脑连接，直到主机显示传输完成。若 PS5 提示重启，请按主机提示操作。")}</Callout>
                        )}
                        {(state === 'upload_waiting_console' || state === 'upload_waiting_receipts') && <PS5TransferHelp/>}
                    </div>
                )}

                {rawState === 'upload_complete' && (
                    <div className="upload-success" role="status">
                        <div className="upload-success-hero">
                            <div className="upload-success-emblem"><span/><Icon name="check" size={34}/></div>
                            <span className="upload-success-eyebrow">{uiText('传输完成 · 主机已确认')}</span>
                            <h3>{uiText('存档已传回 PS5')}</h3>
                            <p>{uiText('下一次冒险，接着你的新进度。')}</p>
                        </div>
                        <section className="upload-success-receipt" aria-label={uiText('传回明细')}>
                            <div className="upload-success-destination"><span className="upload-success-console-icon"><Icon name="console" size={23}/></span><div><strong>{consoleName}</strong><small>{status?.ownerName||preview?.ownerName||uiText('所选 PS5 用户')}</small></div><span className="upload-success-confirmed"><i/>{uiText('已确认接收')}</span></div>
                            <div className="upload-success-saves"><div className="upload-success-section-label"><span>{uiText('本次修改的存档')}</span>{(encryptedNames.length||changedSlots.length)>0&&<span>{encryptedNames.length||changedSlots.length}</span>}</div>
                                {(encryptedNames.length?encryptedNames:changedSlots.map(changedSlotLabel)).map((name,index)=><div className="upload-success-save" key={index+name}><Icon name="file" size={16}/><strong>{name}</strong><Icon name="check" size={15}/></div>)}
                                {!encryptedNames.length&&!changedSlots.length&&<p>{uiText('PS5 已确认接收本次传回的存档。')}</p>}
                            </div>
                            {(!!status?.filesTotal||!!status?.bytesTotal||!!backupPath)&&<div className="upload-success-metrics">
                                {!!status?.filesTotal&&<div><small>{uiText('传回文件')}</small><strong>{status.filesTotal}<span>{uiText('个')}</span></strong></div>}
                                {!!status?.bytesTotal&&<div><small>{uiText('传输大小')}</small><strong>{prettySize(status.bytesTotal)}</strong></div>}
                                {!!backupPath&&<div><small>{uiText('原始备份')}</small><strong className="upload-success-backup-state"><Icon name="shield" size={14}/>{uiText('已保留')}</strong></div>}
                            </div>}
                        </section>
                        <div className="upload-success-next"><span><Icon name="gamepad" size={22}/></span><div><strong>{uiText('接下来，回到游戏')}</strong><p>{uiText('打开「加载游戏」，选择本次传回的存档槽。')}</p><small>{uiText('请在游戏内确认存档能够正常读取。')}</small></div></div>
                        {onlyAutosaveChanged&&<p className="upload-success-slot-note"><Icon name="info" size={15}/><span><strong>{uiText('请加载自动保存槽查看')}</strong> · {autosaveLabel}</span></p>}
                        {autosaveChanged&&manualChanged&&<p className="upload-success-slot-note"><Icon name="info" size={15}/><span>{uiText('按槽位分别查看修改')} · {autosaveLabel} · {manualLabel}</span></p>}
                        {status?.message&&status.message!=='存档已成功传回 PS5'&&status.message!=='PS5 已确认接收本次传回的存档。'&&<p className="upload-success-followup"><Icon name="info" size={15}/>{status.message}</p>}
                        {(changedSlots.length>0||!!backupPath)&&<details className="upload-success-details"><summary>{uiText('存档与备份详情')}<Icon name="chevron-down" size={14}/></summary>
                            {changedSlots.length>0&&<p>{uiText('内部文件：')}{changedSlots.map(changedSlotLabel).join('、')}</p>}
                            {backupPath&&<p>{uiText('原始备份仍保留在本地：')}<code>{backupPath}</code></p>}
                            <p>{uiText('若存档未显示或无法读取，请保留原备份，核对游戏版本、槽位类型和文件格式，并检查云存档同步。')}</p>
                        </details>}
                        <UploadSuccessSupport compact/>
                    </div>
                )}

                {(showFailure || showStartError) && (
                    <div className="pairing-result" role={rawState === 'cancelled' ? 'status' : 'alert'}>
                        <span className={`pairing-result-icon${rawState === 'cancelled' ? '' : ' is-error'}`}>
                            <Icon name={rawState === 'cancelled' ? 'console' : 'alert'} size={28}/>
                        </span>
                        <h3>{rawState === 'cancelled' ? uiText("传回已取消") : checkFailed ? uiText("传回前检查未通过") : uiText("传回没有完成")}</h3>
                        <p>
                            {rawState === 'failed'
                                ? (status?.message || displayError || uiText('请检查网络、存档服务和 PS5 状态后重试。'))
                                : rawState === 'cancelled'
                                    ? uiText("已停止本地加密或上传监听，控制台连接已经关闭。")
                                    : cleanError(displayError || uiText('无法检查传回内容'))}
                        </p>
                        {isLANConnectionError(displayError || status?.message || '') && <LocalNetworkAccess compact connectionError={displayError||status?.message||''}/>}
                        {diagnosticId && (
                            <div>
                                <button type="button" className="btn sm" onClick={() => void copyDiagnostic()}>{uiText("复制诊断信息")}</button>
                                <p role="status">{copyMessage || uiText('仅含版本、核对结果和存档统计，不含账号或文件路径。')}</p>
                                {manualReport && (
                                    <textarea className="return-diagnostic" readOnly aria-label={uiText("诊断信息")}
                                        value={manualReport} rows={4} onFocus={e => e.currentTarget.select()}/>
                                )}
                            </div>
                        )}
                        {checkFailed && displayError.startsWith('备份目录核对失败') && (
                            <Callout tone="warn" title={uiText("本次传回尚未开始")} className="upload-warning">
                                {uiText("请先保留当前工作区和 PS5 上的存档。可将诊断信息发给开发者排查。")}</Callout>
                        )}
                        {rawState === 'failed' && status?.error && (
                            <p className="upload-error-detail">{cleanError(status.error)}</p>
                        )}
                        {rawState === 'failed' && (
                            <Callout tone="warn" title={uiText("请确认 PS5 上的存档状态")} className="upload-warning">
                                {uiText("如果 PS5 已连接并接收过部分文件，请先到主机上确认存档是否完整，不要直接重复传回。")}</Callout>
                        )}
                        {rawState === 'failed' && <PS5TransferHelp expanded/>}
                    </div>
                )}

                <div className="pairing-dialog-actions">
                    {active && !embedded && <button type="button" className="btn" onClick={onClose}>{uiText("转到后台")}</button>}
                    {active && rawState !== 'cancelling' && (
                        <button type="button" className="btn" onClick={() => void upload.cancel()}>
                            {uiText("取消传回")}</button>
                    )}
                    {showPreview && (
                        <>
                            <button type="button" className="btn" onClick={onClose} disabled={upload.starting}>
                                {uiText(embedded?"取消本次导入":"返回编辑器")}</button>
                            <button
                                type="button"
                                className="btn primary"
                                disabled={!confirmed || upload.starting}
                                onClick={() => void upload.start(verifyRoundTrip)}
                            >
                                <Icon name="upload" size={15}/>
                                {upload.starting ? uiText("正在开始…") : uiText("确认并开始传回")}
                            </button>
                        </>
                    )}
                    {!active && rawState !== 'upload_complete' && !showPreview && (
                        <>
                            {(showFailure || showStartError) && (
                                <button type="button" className="btn" onClick={() => void upload.prepare()}>
                                    <Icon name="refresh" size={15}/>
                                    {uiText("重新检查")}</button>
                            )}
                            <button type="button" className="btn" onClick={onClose}>
                                {uiText("关闭")}</button>
                        </>
                    )}
                    {rawState === 'upload_complete' && (<>
                        {successCopy&&<span className="upload-success-copy-note" role="status">{successCopy}</span>}
                        <button type="button" className="btn" onClick={()=>void copyText(['xcsave · '+uiText('存档已传回 PS5'),...encryptedNames,uiText('请在游戏内确认存档能够正常读取。')].join('\n')).then(()=>setSuccessCopy(uiText('传回摘要已复制'))).catch(e=>setSuccessCopy(cleanError(e)))}><Icon name="copy" size={15}/>{uiText('复制传回摘要')}</button>
                        <button type="button" className="btn primary upload-success-done" onClick={onClose}>{uiText('完成')}<Icon name="check" size={16}/></button>
                    </>)}
                </div>
            </section>
        </div>
    );
}

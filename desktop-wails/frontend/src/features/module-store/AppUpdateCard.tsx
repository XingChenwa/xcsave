import {UpdateDownloadHelp} from './UpdateDownloadHelp';
import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {useState} from 'react';
import {backend} from '../../api';

import {cleanError, prettySize} from '../../lib/format';
import {Icon} from '../../components/Icon';
import {useModuleTransfer} from './ModuleTransferProvider';
import {canRunInstaller, isMac, isMobile} from '../../lib/platform';
import {openLink} from '../../lib/links';
import './module-store.css';

export function AppUpdateCard({
    bridged,
    currentVersion,
    pendingEdits = 0,
}: {
    bridged: boolean;
    currentVersion?: string;
    pendingEdits?: number;
}) {
    const transfer = useModuleTransfer();
    const {update, checking, checkedAt, checkError} = transfer;
    const [error, setError] = useState('');
    const check = () => {
        setError('');
        return transfer.check();
    };
    const download = async () => {
        if (!update?.release) return;
        setError('');
        try {
            if (isMobile) {await openLink(update.release.downloadUrl, bridged); return;}
            await transfer.downloadUpdate(update.release.version);
        } catch (cause) {
            setError(cleanError(cause));
        }
    };
    const install = async () => {
        setError('');
        try {
            await backend.installDownloadedUpdate();
        } catch (cause) {
            setError(cleanError(cause));
        }
    };
    const completed =
        transfer.status?.kind === 'app' &&
        transfer.status.state === 'complete' &&
        !!update?.available &&
        transfer.status.version === update.release?.version;
    return (
        <section className="studio-card settings-card">
            <div className="studio-section-head">
                <h2>{uiText("软件更新")}</h2>
                <span>{uiText("当前 v")} {currentVersion || '—'}</span>
            </div>
            <p className="settings-hint">{uiText("从 GitHub 获取客户端新版本。下载后校验文件，由你决定何时安装。")}</p>
            <div className="module-update-actions">
                <Select className="btn" label={uiText("更新通道")} value={transfer.channel}
                    disabled={checking || transfer.busy || !!update?.required}
                    onChange={channel => transfer.setChannel(channel)}
                    options={[
                        {value: 'stable', label: uiText("正式通道")},
                        {value: 'beta', label: uiText("包含测试版")},
                    ]}/>
                <button
                    type="button"
                    className="btn"
                    disabled={!bridged || checking || transfer.busy}
                    onClick={() => void check()}
                >
                    <Icon name="refresh" size={15} />
                    {checking ? uiText("正在检查…") : uiText("检查更新")}
                </button>
                {update?.available && update.release && !completed && (
                    <button
                        type="button"
                        className="btn primary"
                        disabled={transfer.busy}
                        onClick={() => void download()}
                    >
                        <Icon name="download" size={15} />
                        {uiText("下载 v")} {update.release.version}（{prettySize(update.release.size)}）
                    </button>
                )}
                {completed && (
                    <>
                        <button
                            type="button"
                            className="btn"
                            onClick={() =>
                                void backend
                                    .openDownloadedUpdateFolder()
                                    .catch((cause) => setError(cleanError(cause)))
                            }
                        >
                            {isMac ? uiText('在访达中显示') : uiText("打开下载目录")}</button>
                        {canRunInstaller(transfer.status?.artifactType) && (
                            <button
                                type="button"
                                className="btn primary"
                                disabled={pendingEdits > 0}
                                onClick={() => void install()}
                            >
                                {uiText("退出并安装更新")}</button>
                        )}
                    </>
                )}
            </div>
            {completed && isMac && <p className="settings-hint">{uiText('更新已校验。请保存工作并退出 xcsave，再从访达打开下载的更新文件。')}</p>}
            {pendingEdits > 0 && completed && (
                <p className="settings-hint">{uiText("请先保存当前未完成的编辑，再安装更新。")}</p>
            )}
            {update && !update.available && <p className="settings-hint">{uiText("暂未发现更新。")}</p>}
            {update?.release?.changelog && <p className="module-update-notes">{update.release.changelog}</p>}
            {transfer.status?.kind === 'app' && (
                <div className="module-download-status" role="status">
                    <strong>{transfer.status.message}</strong>
                    {transfer.busy && (
                        <>
                            <progress
                                max={transfer.status.bytesTotal || 1}
                                value={transfer.status.bytesDone}
                            />
                            <button className="btn sm" type="button" onClick={() => void transfer.cancel()}>
                                {uiText("取消下载")}</button>
                        </>
                    )}
                    {transfer.status.error && <p className="module-store-error">{transfer.status.error}</p>}
                </div>
            )}
            {(error||checkError||(transfer.status?.kind==='app'&&transfer.status.state==='failed'))&&<UpdateDownloadHelp bridged={bridged} version={transfer.status?.kind==='app'?transfer.status.version:update?.release?.version}/>}
            {checkedAt > 0 && (
                <p className="settings-hint">{uiText("上次检查 ·")} {new Date(checkedAt).toLocaleString()}</p>
            )}
            {checkError && (
                <p className="module-store-error" role="alert">
                    {checkError}
                </p>
            )}
            {error && (
                <p role="alert" className="module-store-error">
                    {error}
                </p>
            )}
        </section>
    );
}

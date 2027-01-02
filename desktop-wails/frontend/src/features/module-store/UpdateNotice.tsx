import {UpdateDownloadHelp} from './UpdateDownloadHelp';
import {uiText} from '../../i18n';
import {useEffect, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import type {useSaveWorkspace} from '../../hooks/useSaveWorkspace';
import {cleanError, prettySize} from '../../lib/format';
import {allowModuleExit, formSessions} from '../module-ui/sessionState';
import {confirmAction} from '../../lib/desktopDialogs';
import {useModuleTransfer} from './ModuleTransferProvider';
import {canRunInstaller, isMac, isMobile} from '../../lib/platform';
import {openLink} from '../../lib/links';
import './update-notice.css';

type GateProps = {
    workspace: ReturnType<typeof useSaveWorkspace>;
    running: string[];
    stop: (id: string) => Promise<boolean>;
};

function ReleaseSummary({required = false}: {required?: boolean}) {
    const {update, channel} = useModuleTransfer();
    const release = update!.release!;
    return (
        <>
            <header>
                <img src="/brand-icon.png" alt="" width={46} height={46} />
                <div>
                    <div className="release-kicker">
                        xcsave <span>{channel === 'beta' ? uiText("测试通道") : uiText("正式通道")}</span>
                    </div>
                    <h2>{required ? uiText("更新后才能继续使用") : uiText("有新版本可用")}</h2>
                </div>
            </header>
            <div className="release-line">
                <span>v{update!.currentVersion}</span>
                <Icon name="arrow-right" size={15} />
                <strong>v{release.version}</strong>
                <span className="release-size">{prettySize(release.size)}</span>
            </div>
            {release.changelog && <p className="release-notes">{release.changelog}</p>}
        </>
    );
}

// Dismissal lives only in this window, and is never written to preferences.
export function UpdateHint({open}: {open: () => void}) {
    const {update} = useModuleTransfer();
    const [dismissed, dismiss] = useState('');
    const version = update?.release?.version;
    if (!update?.available || update.required || !version || dismissed === version) return null;
    return createPortal(
        <aside className="release-notice update-hint" role="status" aria-label={uiText("可选更新")}>
            <button className="studio-icon-btn" aria-label={uiText("关闭更新提醒")} onClick={() => dismiss(version)}>
                <Icon name="x" size={17} />
            </button>
            <ReleaseSummary />
            <footer>
                <button className="btn ghost" onClick={() => dismiss(version)} title={uiText("下次启动时再提醒")}>
                    {uiText("稍后再说")}</button>
                <button
                    className="btn primary"
                    onClick={() => {
                        dismiss(version);
                        open();
                    }}
                >
                    <Icon name="download" size={16} />
                    {uiText("查看更新")}</button>
            </footer>
        </aside>,
        document.body,
    );
}

export function UpdateGate(props: GateProps) {
    const {update} = useModuleTransfer();
    if (!update?.available || !update.required || !update.release) return null;
    return createPortal(<RequiredUpdate {...props} key={update.release.version} />, document.body);
}

function RequiredUpdate({workspace: ws, running, stop}: GateProps) {
    const gate = useRef<HTMLDialogElement>(null);
    const t = useModuleTransfer();
    const release = t.update!.release!;
    const [error, setError] = useState('');
    const [working, setWorking] = useState(false);
    const job = t.status?.kind === 'app' && t.status.version === release.version ? t.status : null;
    const ready = job?.state === 'complete';
    const waiting = ws.savingAll || ws.exporting || working;
    useEffect(() => {
        const modal = gate.current!;
        modal.showModal();
        modal.focus({preventScroll: true});
        return () => modal.close();
    }, []);
    const run = async (task: () => Promise<unknown>) => {
        setWorking(true);
        setError('');
        try {
            await task();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setWorking(false);
        }
    };
    const exit = async () => {
        if (waiting) return;
        if (ws.pendingCount && !(await confirmAction({title:uiText("退出并放弃修改？"),message:uiText("存档还有尚未保存的修改，退出后将丢失。"),confirmText:uiText("放弃并退出"),tone:'danger'}))) return;
        if (await allowModuleExit()) await run(() => backend.exitShell());
    };
    const install = async () => {
        if (isMobile) return openLink(release.downloadUrl, ws.bridged);
        if (!ready) return t.downloadUpdate(release.version);
        if (!canRunInstaller(job.artifactType)) return backend.openDownloadedUpdateFolder();
        if (await allowModuleExit()) await backend.installDownloadedUpdate();
    };
    const closeEditors = async () => {
        const dirty=[...formSessions].some(([key,state])=>running.some(id=>key.startsWith(id+':'))&&state.dirty);
        if (!dirty && !(await confirmAction({title:uiText("停止正在运行的模块？"),message:uiText("模块将结束运行，请先在编辑器中保存修改。"),confirmText:uiText("停止模块"),tone:'warning'}))) return;
        for (const id of running) if (!(await stop(id))) break;
    };
    const saveForms = async () => {
        for (const f of [...formSessions.values()]) {
            if (f.saving) throw Error(uiText("模块正在保存，请稍候。"));
            if (f.dirty && f.save) await f.save();
        }
    };
    return (
        <dialog
            ref={gate}
            tabIndex={-1}
            className="release-notice required-update"
            aria-label={uiText("强制更新")}
            onCancel={(e) => e.preventDefault()}
        >
            <ReleaseSummary required />
            <div className="release-block">
                <Icon name="shield" size={19} />
                <div>
                    <strong>{uiText("此版本为强制更新")}</strong>
                    <p>{ready && isMac ? uiText('更新已校验。请保存工作并退出 xcsave，再从访达打开下载的更新文件。')
                        : uiText("当前版本已暂停使用。请安装更新后重新打开 xcsave。")}</p>
                </div>
            </div>
            {!!(ws.pendingCount || ws.opened || running.length) && (
                <div className="release-tools">
                    {ws.pendingCount > 0 && (
                        <button className="btn sm" disabled={waiting} onClick={() => void run(ws.saveAll)}>
                            {uiText("保存修改（")} {ws.pendingCount}）
                        </button>
                    )}
                    {ws.opened && (
                        <button
                            className="btn sm"
                            disabled={waiting || ws.pendingCount > 0}
                            onClick={() => void run(ws.exportSave)}
                        >
                            {uiText("导出当前存档")}</button>
                    )}
                    {running.length > 0 && (
                        <>
                            {[...formSessions.values()].some((f) => f.dirty) && (
                                <button
                                    className="btn sm"
                                    disabled={waiting}
                                    onClick={() => void run(saveForms)}
                                >
                                    {uiText("保存模块修改")}</button>
                            )}
                            <button
                                className="btn sm"
                                disabled={waiting}
                                onClick={() => void run(closeEditors)}
                            >
                                {uiText("停止模块（")} {running.length}）
                            </button>
                        </>
                    )}
                    {ws.error && <p role="alert">{ws.error}</p>}
                    {ws.toast && <p role="status">{ws.toast.text}</p>}
                </div>
            )}
            {t.busy && t.status && (
                <div className="release-progress" role="status">
                    <span>{t.status.kind === 'module' ? uiText("请等待模块下载结束") : t.status.message}</span>
                    <button className="btn sm" disabled={waiting} onClick={() => void run(t.cancel)}>
                        {uiText("取消下载")}</button>
                    <progress
                        value={t.status.bytesTotal ? t.status.bytesDone : undefined}
                        max={t.status.bytesTotal || 1}
                    />
                </div>
            )}
            {(error || job?.error || t.checkError) && (
                <p role="alert">{error || job?.error || t.checkError}</p>
            )}
            {(error||job?.error||t.checkError)&&<UpdateDownloadHelp bridged={ws.bridged} version={release.version}/>}
            <footer>
                <button
                    className="btn ghost"
                    disabled={waiting || t.busy || t.checking}
                    onClick={() => void run(t.check)}
                >
                    <Icon name="refresh" size={15} />
                    {t.checking ? uiText("检查中…") : uiText("重新检查")}
                </button>
                <button className="btn" disabled={waiting} onClick={exit}>
                    {uiText("退出应用")}</button>
                <button
                    className="btn primary"
                    disabled={
                        waiting ||
                        t.busy ||
                        t.checking ||
                        (ready && !isMac && (!!ws.pendingCount || running.length > 0))
                    }
                    onClick={() => void run(install)}
                >
                    <Icon name="download" size={16} />
                    {t.busy
                        ? uiText("请稍候")
                        : ready
                          ? canRunInstaller(job.artifactType)
                              ? uiText("立即安装")
                              : isMac ? uiText('在访达中显示') : uiText("打开下载目录")
                          : job?.error
                            ? uiText("重新下载")
                            : uiText("下载更新")}
                </button>
            </footer>
        </dialog>
    );
}

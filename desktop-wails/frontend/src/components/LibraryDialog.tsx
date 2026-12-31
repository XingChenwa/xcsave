import {uiText} from '../i18n';
import {OperationProgress} from './OperationProgress';
import type {OperationState} from './OperationProgress';
import {Select} from './Select';
import {useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {trackTask} from '../features/desktop/tasks';
import {cleanError, isCancelled, prettySize} from '../lib/format';
import {useAccess} from '../pages/LoginPage';
import type {PS5Backup} from '../types';
import {Icon} from './Icon';

type Scope = 'slot' | 'game' | 'all';

export function LibraryDialog({initial, refresh, open, close}: {
    initial?: PS5Backup;
    refresh: () => Promise<void>;
    open: (backup: PS5Backup) => void;
    close: () => void;
}) {
    const {requireLogin, userId} = useAccess();
    const modal = useRef<HTMLDialogElement>(null);
    const controller = useRef<AbortController | null>(null);
    const lock = useRef(false);
    const [busy, setBusy] = useState('');
    const [progress,setProgress]=useState<OperationState|null>(null);
    const [error, setError] = useState('');
    const [backup, setBackup] = useState(initial);
    const previous = initial?.decryptImages?.find(i => i.selected);
    const [scope, setScope] = useState<Scope>(previous || initial?.decryptImages?.length === 1 ? 'slot' : 'all');
    const images = backup?.decryptImages ?? [];
    const titles = [...new Set(images.map(i => i.titleId))].filter(id => id && id !== 'UNKNOWN');
    const [game, setGame] = useState('');
    const [slot, setSlot] = useState(previous?.id ?? '');
    const image = images.find(i => i.id === slot) || images[0];
    const title = scope === 'all' ? '' : scope === 'slot' ? image?.titleId : game || titles[0];
    const selection = scope === 'all' ? images : images.filter(i => scope === 'game' ? i.titleId === title : i === image);
    const size = selection.reduce((sum, i) => sum + i.size, 0);

    useEffect(() => {
        const el = modal.current!;
        el.showModal();
        return () => el.close();
    }, []);

    useEffect(()=>{
        if(!busy)return;
        let alive=true,timer=0;
        const poll=async()=>{
            try {
                const current=await backend.libraryProgress();
                if(alive && current.active)setProgress(current);
            }catch {/* The running operation reports its own final error. */}
            if(alive)timer=window.setTimeout(poll,400);
        };
        void poll();
        return()=>{alive=false;window.clearTimeout(timer);};
    },[busy]);

    async function perform(folder = false) {
        if (lock.current) return;
        lock.current = true;
        setError('');
        try {
            let result: PS5Backup;
            if (backup) {
                // Let the existing login window receive focus, then resume this exact selection.
                if (!userId) {
                    modal.current?.close();
                    const allowed = await requireLogin(uiText("使用存档服务解密"));
                    if (!modal.current) return;
                    modal.current.showModal();
                    if (!allowed) return;
                }
                setProgress({phase:'preparing',startedAt:Date.now()});
                setBusy(uiText("正在校验并解密…"));
                const request = new AbortController();
                controller.current = request;
                result = await trackTask(uiText("解密存档 · ") + backup.titleName, () =>
                    backend.decryptPS5Backup(backup.id, scope, title, scope === 'slot' ? image.id : '', request.signal));
            } else {
                const source = await backend.pickSaveSource(folder);
                if (!source) return;
                setProgress({phase:'preparing',startedAt:Date.now()});
                setBusy(uiText("正在校验并导入副本…"));
                result = await trackTask(uiText("导入本地存档"), () => backend.importPS5Local(source));
            }
            await refresh();
            if (!result.hasWorkspace && result.hasRawBackup) {
                setBackup(result);
                setScope(result.decryptImages?.length === 1 ? 'slot' : 'all');
                return;
            }
            close();
            open(result);
        } catch (e) {
            const message = cleanError(e);
            if (controller.current?.signal.aborted) setError(uiText("已取消解密，原始备份仍在存档库中。"));
            else if (!isCancelled(message)) setError(message);
        } finally {
            setBusy('');
            controller.current = null;
            lock.current = false;
        }
    }

    const finish = () => {
        if (!lock.current) close();
    };
    return (
        <dialog className="save-dialog library-dialog" aria-labelledby="library-title" ref={modal}
            onCancel={e => { e.preventDefault(); finish(); }}>
            <header>
                <h2 id="library-title">{backup ? uiText("解密存档") : uiText("导入本地存档")}</h2>
                <button type="button" className="btn sm" disabled={!!busy} aria-label={uiText("关闭")} onClick={finish}>
                    <Icon name="x" size={16}/>
                </button>
            </header>
            {!backup ? (
                <>
                    <p>{uiText("导入会在存档库中创建副本，原文件保持不变。选择文件时不会上传数据。")}</p>
                    <div className="library-sources">
                        <button className="btn" disabled={!!busy} onClick={() => void perform(false)}>
                            <Icon name="file" size={22}/>
                            <span>{uiText("选择文件")}<small>{uiText("sdimg_ 镜像、ZIP 或 download.json")}</small></span>
                        </button>
                        <button className="btn" disabled={!!busy} onClick={() => void perform(true)}>
                            <Icon name="folder-open" size={22}/>
                            <span>{uiText("选择文件夹")}<small>{uiText("本机备份、加密镜像目录或已解密槽位")}</small></span>
                        </button>
                    </div>
                    <small>{uiText("已解密的 ZIP 或文件夹可包含多个槽位，每个槽位需保留 sce_sys/param.sfo。导入后可本地使用；写回主机时选择「导入到自己的 PS5」，先配对。目标 PSN 账号可以不填。")}</small>
                </>
            ) : (
                <>
                    <div className="source-info">
                        <b>{backup.titleName}</b>
                        <small>{!initial && '已导入存档库 · '}{images.length} {uiText("个原始镜像 ·")} {backup.ownerName}</small>
                    </div>
                    <label>{uiText("解密范围")}<Select label={uiText("解密范围")} disabled={!!busy} value={scope} onChange={v => setScope(v as Scope)}
                            options={[
                                {value: 'all', label: uiText("全部镜像"), icon: 'layers'},
                                ...(titles.length ? [{value: 'game', label: uiText("一个游戏"), icon: 'gamepad' as const}] : []),
                                {value: 'slot', label: uiText("一个存档槽"), icon: 'file'},
                            ]}/>
                    </label>
                    {scope === 'game' && <label>{uiText("游戏 ID")}<Select label={uiText("游戏 ID")} disabled={!!busy} value={title} onChange={setGame}
                            options={titles.map(id => ({value: id, label: id, icon: 'gamepad'}))}/>
                    </label>}
                    {scope === 'slot' && <label>{uiText("存档槽")}<Select label={uiText("存档槽")} disabled={!!busy} value={image?.id} onChange={setSlot}
                            search="搜索槽位、文件名或游戏 ID"
                            options={images.map((i, index) => ({
                                value: i.id,
                                number: index + 1,
                                label: i.name,
                                detail: i.titleId !== 'UNKNOWN' ? i.titleId : '',
                                meta: prettySize(i.size),
                            }))}/>
                    </label>}
                    <p>{uiText("仅将所选的")} {selection.length} {uiText("个镜像（")} {prettySize(size)}{uiText("）打包为一个 ZIP，提交给当前存档服务。解密后将另存为新副本，原备份和已有修改都会保留。")}</p>
                    {backup.localOnly && <small>{uiText("这是本地导入件。编辑保存后，可连接自己的 PS5 并选择目标用户后传回。")}</small>}
                </>
            )}
            {busy && <OperationProgress state={progress||{phase:'preparing'}}
                stages={backup?['preparing','uploading','processing','downloading','importing']:['preparing','copying','importing']}/>}
            {error && <p className="share-error" role="alert">{error}</p>}
            <footer>
                
                {backup && busy ? (
                    <button className="btn" onClick={() => controller.current?.abort()}>{uiText("取消解密")}</button>
                ) : (
                    <>
                        <button className="btn" disabled={!!busy} onClick={finish}>{backup && !initial ? uiText("稍后解密") : uiText("取消")}</button>
                        {backup && <button className="btn primary" disabled={!!busy || !selection.length} onClick={() => void perform()}>
                            <Icon name="unlock" size={16}/>{uiText("开始解密")}</button>}
                    </>
                )}
            </footer>
        </dialog>
    );
}

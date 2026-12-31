import {pcSavesEnabled} from '../lib/platform';
import {uiText} from '../i18n';
import {useEffect, useRef, useState} from 'react';
import {backupsForModule} from '../game-modules/workspaces';
import {cleanError, formatDateTime, prettySize} from '../lib/format';
import type {ExternalModuleInfo, PS5Backup} from '../types';
import {Icon} from './Icon';
import './module-backup-picker.css';

export function ModuleBackupPicker({
    module,
    backups,
    titleId,
    onStandalone,
    onPC,
    loading,
    error,
    onSelect,
    onCancel,
    onDownload,
    onRefresh,
}: {
    module: ExternalModuleInfo;
    titleId?: string;
    onStandalone?: () => void;
    onPC?: () => void;
    backups: PS5Backup[];
    loading: boolean;
    error: string;
    onSelect: (backup: PS5Backup) => Promise<void>;
    onCancel: () => void;
    onDownload: () => void;
    onRefresh: () => void;
}) {
    const dialog = useRef<HTMLDialogElement>(null);
    const [pending, setPending] = useState('');
    const [failure, setFailure] = useState('');
    const rows = backupsForModule(module, backups, titleId);
    useEffect(() => {
        const node = dialog.current!;
        node.showModal();
        return () => node.close();
    }, []);
    async function select(row: PS5Backup) {
        if (pending) return;
        setPending(row.id);
        setFailure('');
        try {
            await onSelect(row);
        } catch (err) {
            setFailure(cleanError(err));
            setPending('');
        }
    }
    return (
        <dialog
            ref={dialog}
            className="module-backup-picker"
            aria-labelledby="pick-title"
            onCancel={(e) => {
                e.preventDefault();
                if (!pending) onCancel();
            }}
        >
            <header>
                <div>
                    <small>{module.name}</small>
                    <h2 id="pick-title">{uiText("选择要编辑的存档")}</h2>
                </div>
                <button className="btn sm" disabled={!!pending} onClick={onCancel} aria-label={uiText("关闭")}>
                    <Icon name="x" size={16} />
                </button>
            </header>
            {pcSavesEnabled && onPC && <button className="btn primary" disabled={!!pending} onClick={onPC}>
                <Icon name="monitor" size={15}/>{module.pcEditorTitle ? uiText("打开 PC 存档或 ASAV") : uiText("PC 存档")}</button>}
            <p>{uiText("首次打开会创建可编辑副本，原始备份保持不变。")}</p>
            {(failure || error) && <p role="alert">{failure || error}</p>}
            <div className="module-pick-list">
                {rows.map((row) => (
                    <button key={row.id} disabled={!!pending} onClick={() => void select(row)}>
                        <span>
                            <strong>{row.titleName || row.titleId}</strong>
                            <small>
                                {row.ownerName || row.owner} · {row.hostName || row.host || 'PS5'} ·{' '}
                                {row.titleId}
                            </small>
                            <small>
                                {formatDateTime(row.createdAt)} · {prettySize(row.size)}
                            </small>
                        </span>
                        <span>
                            {pending === row.id ? uiText("正在打开…") : row.hasWorkspace ? uiText("继续编辑") : uiText("打开副本")}
                        </span>
                    </button>
                ))}
                {!rows.length && !error && (
                    <p>
                        {loading
                            ? uiText("正在查找备份…")
                            : pcSavesEnabled && onPC ? uiText("暂无匹配的 PS5 备份。可直接打开本机 PC 存档。")
                            : uiText("没有可编辑的匹配备份。请先从 PS5 下载并导入存档。支持 ") +
                              (titleId || module.titleIds?.join('、') || 'PS5')}
                    </p>
                )}
            </div>
            <footer>
                {module.workspaceMode === 'optional' && (
                    <button className="btn sm" disabled={!!pending} onClick={onStandalone}>
                        {uiText("不关联存档启动")}</button>
                )}
                <button className="btn sm" disabled={loading || !!pending} onClick={onRefresh}>
                    {uiText("刷新备份")}</button>
                <button className="btn sm" disabled={!!pending} onClick={onDownload}>
                    {uiText("从 PS5 下载")}</button>
            </footer>
        </dialog>
    );
}

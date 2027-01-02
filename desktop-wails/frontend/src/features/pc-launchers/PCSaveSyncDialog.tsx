import {useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {Select, type SelectItem} from '../../components/Select';
import {uiText} from '../../i18n';
import {confirmAction} from '../../lib/desktopDialogs';
import {cleanError, cx} from '../../lib/format';
import {PCSaveSyncResultView} from './PCSaveSyncResult';
import {PCSaveSyncBackupBanner, PCSaveSyncReview} from './PCSaveSyncReview';
import {
    defaultSyncSlotSelection,
    initialSyncPair,
    launcherNameForId,
    selectedSyncSlotNames,
    suggestedSyncSlotSelection,
    swapSyncPair,
    syncLauncherOptions,
    syncPairSelection,
    syncPreviewBlocked,
    syncSelectionSummary,
    toggleSyncSlotSelection,
    type SyncPair,
} from './model';
import type {PCSaveLauncherInfo, PCSaveSyncPreview, PCSaveSyncResult, PCSaveSyncSlot} from './types';
import './pc-launchers.css';

type Props = {
    launchers: PCSaveLauncherInfo[];
    selected: string;
    bridged: boolean;
    onClose: () => void;
    /** Called once after a sync result is received, so the page can refresh the current library. */
    onSynced?: (target: string) => void | Promise<void>;
};

/**
 * Sync story saves from one launcher to another. The native backend always
 * writes a full target backup before modifying anything; this dialog only
 * previews, lets the user confirm, and displays the verified result.
 */
export function PCSaveSyncDialog({launchers, selected, bridged, onClose, onSynced}: Props) {
    const dialogRef = useRef<HTMLDialogElement>(null);
    const syncedRef = useRef(false);
    const actionLock = useRef(false);
    const [pair, setPair] = useState<SyncPair>(() => initialSyncPair(launchers, selected));
    const [preview, setPreview] = useState<PCSaveSyncPreview>();
    const [selectedSlots, setSelectedSlots] = useState<string[]>([]);
    const [previewing, setPreviewing] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [confirming, setConfirming] = useState(false);
    const [error, setError] = useState('');
    const [result, setResult] = useState<PCSaveSyncResult>();

    const busy = previewing || syncing || confirming;
    const sourceInfo = launchers.find(row => row.id === pair.source);
    const targetInfo = launchers.find(row => row.id === pair.target);
    const canPair = !!sourceInfo?.folder && !!targetInfo?.folder && pair.source !== pair.target;
    const slots = preview?.slots ?? [];
    const summary = syncSelectionSummary(slots, selectedSlots);
    const chosenSlots = selectedSyncSlotNames(slots, selectedSlots);
    const blocked = syncPreviewBlocked(preview);
    const nameFor = (id: string) => launchers.find(row => row.id === id)?.name || launcherNameForId(id, undefined, id || uiText('启动器'));
    const sourceName = sourceInfo?.name || preview?.sourceName || nameFor(pair.source);
    const targetName = targetInfo?.name || preview?.targetName || nameFor(pair.target);

    const sourceOptions = useMemo<SelectItem[]>(() => [
        {value: '', label: uiText('请选择来源启动器'), disabled: true},
        ...syncLauncherOptions(launchers, 'source', pair.target).map(option => ({
            ...option,
            detail: option.detail || uiText('未选择存档目录'),
        })),
    ], [launchers, pair.target]);

    const targetOptions = useMemo<SelectItem[]>(() => [
        {value: '', label: uiText('请选择目标启动器'), disabled: true},
        ...syncLauncherOptions(launchers, 'target', pair.source).map(option => ({
            ...option,
            detail: option.detail || uiText('未选择存档目录'),
        })),
    ], [launchers, pair.source]);

    useEffect(() => {
        const node = dialogRef.current;
        if (!node) return;
        if (!node.open) node.showModal();
        return () => {
            if (node.open) node.close();
        };
    }, []);

    useEffect(() => {
        if (!result || syncedRef.current) return;
        syncedRef.current = true;
        void Promise.resolve(onSynced?.(result.target)).catch(() => {});
    }, [result]);

    function clearReview() {
        setPreview(undefined);
        setSelectedSlots([]);
        setError('');
        setResult(undefined);
    }

    function changeSide(side: 'source' | 'target', id: string) {
        if (busy || !id) return;
        const next = syncPairSelection(pair, launchers, side, id);
        if (next.source === pair.source && next.target === pair.target) return;
        setPair(next);
        clearReview();
    }

    function swap() {
        if (busy || !pair.source || !pair.target) return;
        setPair(swapSyncPair(pair));
        clearReview();
    }

    async function readSlots() {
        if (!bridged || busy || !canPair || actionLock.current) return;
        actionLock.current = true;
        setPreviewing(true);
        setError('');
        setResult(undefined);
        try {
            const next = await backend.previewPCSaveSync(pair.source, pair.target);
            if (!next) throw Error(uiText('读取可同步槽位失败'));
            const rows = next.slots ?? [];
            setPreview({...next, slots: rows, warnings: next.warnings ?? []});
            setSelectedSlots(defaultSyncSlotSelection(rows));
            if (next.error) setError(cleanError(next.error));
        } catch (cause) {
            setPreview(undefined);
            setSelectedSlots([]);
            setError(cleanError(cause));
        } finally {
            actionLock.current = false;
            setPreviewing(false);
        }
    }

    function toggleSlot(slot: PCSaveSyncSlot, checked: boolean) {
        if (busy) return;
        setSelectedSlots(previous => toggleSyncSlotSelection(previous, slot.slot, checked));
    }

    function selectAll() {
        if (busy) return;
        setSelectedSlots(suggestedSyncSlotSelection(slots));
    }

    function clearAll() {
        if (busy) return;
        setSelectedSlots([]);
    }

    function close() {
        if (syncing) return;
        onClose();
    }

    async function startSync() {
        if (!bridged || busy || !preview || !canPair || blocked || actionLock.current) return;
        const chosen = selectedSyncSlotNames(slots, selectedSlots);
        if (!chosen.length) return;
        const counts = syncSelectionSummary(slots, chosen);
        actionLock.current = true;
        setConfirming(true);
        let confirmed = false;
        try {
            confirmed = await confirmAction({
                title: counts.conflicts ? uiText('确认覆盖冲突槽位并同步？') : uiText('确认同步启动器存档？'),
                tone: counts.conflicts ? 'danger' : 'warning',
                confirmText: counts.conflicts ? uiText('备份并覆盖同步') : uiText('备份并同步'),
                message: counts.conflicts
                    ? `${uiText('将把已选')} ${counts.selected} ${uiText('个槽位同步到')} ${targetName}${uiText('，其中')} ${counts.conflicts} ${uiText('个为冲突槽位，会覆盖目标中较新或相同的进度。同步前会自动完整备份目标存档，不会删除备份。')}`
                    : `${uiText('将把已选')} ${counts.selected} ${uiText('个槽位同步到')} ${targetName}${uiText('，无冲突槽位。同步前会自动完整备份目标存档，不会删除备份。')}`,
                detail: [
                    `${uiText('来源启动器：')}${sourceName}`,
                    `${uiText('目标启动器：')}${targetName}`,
                    `${uiText('已选槽位：')}${counts.selected}`,
                    `${uiText('冲突槽位：')}${counts.conflicts}`,
                    preview.backupDir ? `${uiText('预计备份位置：')}${preview.backupDir}` : '',
                ].filter(Boolean).join('\n'),
            });
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            setConfirming(false);
        }
        if (!confirmed) {
            actionLock.current = false;
            return;
        }
        setSyncing(true);
        setError('');
        try {
            const next = await backend.syncPCSaves(preview.source, preview.target, chosen);
            setResult({...next, completed: next.completed ?? [], pending: next.pending ?? []});
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            actionLock.current = false;
            setSyncing(false);
        }
    }

    const noLaunchers = !launchers.length;
    const content = (
        <dialog
            ref={dialogRef}
            className="pc-sync-dialog"
            aria-labelledby="pc-sync-title"
            aria-describedby="pc-sync-desc"
            aria-busy={busy || undefined}
            onCancel={event => {
                event.preventDefault();
                if (!syncing) onClose();
            }}
        >
            <header className="pc-sync-head">
                <div className="pc-sync-head-copy">
                    <div className="pc-sync-title-row">
                        <span className="pc-sync-title-icon" aria-hidden="true"><Icon name="compare" size={18}/></span>
                        <h2 id="pc-sync-title">{uiText('同步启动器存档')}</h2>
                    </div>
                    <p id="pc-sync-desc">{uiText('将来源启动器的剧情存档复制到目标启动器；写入前会自动完整备份目标存档。目标中较新的槽位会标记为冲突，较新或相同的槽位默认不选中。')}</p>
                </div>
                <button type="button" className="studio-icon-btn pc-sync-close" aria-label={uiText('关闭')} disabled={syncing} onClick={close}>
                    <Icon name="x" size={17}/>
                </button>
            </header>

            <div className="pc-sync-body">
                {noLaunchers ? (
                    <div className="pc-sync-empty" role="status">
                        <span className="pc-sync-empty-icon"><Icon name="layers" size={24}/></span>
                        <strong>{uiText('暂无可同步的启动器')}</strong>
                        <p>{uiText('请先在页面上方检测启动器并选择存档目录，再回来同步。')}</p>
                    </div>
                ) : result ? (
                    <PCSaveSyncResultView result={result} sourceName={preview?.sourceName || nameFor(result.source)} targetName={preview?.targetName || nameFor(result.target)}/>
                ) : (
                    <>
                        <div className="pc-sync-pair">
                            <div className="pc-sync-picker">
                                <label className="pc-sync-field">
                                    {uiText('来源启动器')}
                                    <Select
                                        label={uiText('来源启动器')}
                                        value={pair.source}
                                        options={sourceOptions}
                                        disabled={busy || !bridged}
                                        onChange={value => changeSide('source', value)}
                                    />
                                </label>
                                <p className={cx('pc-sync-folder', !sourceInfo?.folder && 'is-missing')} title={sourceInfo?.folder || undefined}>
                                    <Icon name="folder" size={13}/>
                                    <span>{sourceInfo?.folder || uiText('尚未选择存档目录')}</span>
                                </p>
                            </div>
                            <button
                                type="button"
                                className="btn sm pc-sync-swap"
                                disabled={busy || !pair.source || !pair.target}
                                aria-label={uiText('交换来源与目标')}
                                title={uiText('交换来源与目标')}
                                onClick={swap}
                            >
                                <Icon name="compare" size={15}/>
                            </button>
                            <div className="pc-sync-picker">
                                <label className="pc-sync-field">
                                    {uiText('目标启动器')}
                                    <Select
                                        label={uiText('目标启动器')}
                                        value={pair.target}
                                        options={targetOptions}
                                        disabled={busy || !bridged}
                                        onChange={value => changeSide('target', value)}
                                    />
                                </label>
                                <p className={cx('pc-sync-folder', !targetInfo?.folder && 'is-missing')} title={targetInfo?.folder || undefined}>
                                    <Icon name="folder" size={13}/>
                                    <span>{targetInfo?.folder || uiText('尚未选择存档目录')}</span>
                                </p>
                            </div>
                        </div>

                        {!canPair && (
                            <p className="pc-sync-hint" role="status">
                                <Icon name="info" size={16}/>
                                <span>
                                    {!sourceInfo?.folder
                                        ? uiText('当前启动器尚未选择存档目录，请先在页面上方选择目录。')
                                        : uiText('同步需要两个已选择存档目录的启动器。请先在页面上方的启动器卡片中为另一个启动器选择目录。')}
                                </span>
                            </p>
                        )}

                        <div className="pc-sync-preview-bar">
                            <button
                                type="button"
                                className="btn"
                                disabled={!bridged || busy || !canPair}
                                onClick={() => void readSlots()}
                            >
                                <Icon name={previewing ? 'refresh' : 'search'} size={15} className={previewing ? 'pc-spin' : undefined}/>
                                {previewing
                                    ? uiText('正在读取可同步槽位…')
                                    : preview ? uiText('重新读取可同步槽位') : uiText('读取可同步槽位')}
                            </button>
                            {preview && !blocked && (
                                <span className="pc-sync-preview-meta">{uiText('已选')} {summary.selected} / {slots.length}</span>
                            )}
                        </div>

                        {error && (
                            <p className="pc-sync-alert is-error" role="alert">
                                <Icon name="alert" size={16}/><span>{error}</span>
                            </p>
                        )}

                        {preview ? (
                            <PCSaveSyncReview
                                preview={preview}
                                selectedSlots={selectedSlots}
                                disabled={busy}
                                onToggle={toggleSlot}
                                onSelectAll={selectAll}
                                onClearAll={clearAll}
                            />
                        ) : previewing ? (
                            <div className="pc-sync-idle" role="status">
                                <span className="pc-sync-idle-icon"><Icon name="refresh" size={22} className="pc-spin"/></span>
                                <strong>{uiText('正在读取可同步槽位…')}</strong>
                                <p>{uiText('正在比对来源与目标的剧情存档，请稍候。')}</p>
                            </div>
                        ) : !error ? (
                            <div className="pc-sync-idle">
                                <span className="pc-sync-idle-icon"><Icon name="compare" size={22}/></span>
                                <strong>{uiText('先读取两个启动器的剧情槽位')}</strong>
                                <p>{uiText('读取后会列出可同步槽位、来源时间与目标状态，冲突槽位不会自动选中。')}</p>
                            </div>
                        ) : null}

                        {!preview && <PCSaveSyncBackupBanner/>}
                    </>
                )}
            </div>

            <footer className="pc-sync-foot">
                {result ? (
                    <>
                        <span className="pc-sync-foot-hint">{uiText('目标原始存档已备份，备份保留在上述位置。')}</span>
                        <button type="button" className="btn primary" onClick={onClose}>{uiText('关闭')}</button>
                    </>
                ) : noLaunchers ? (
                    <>
                        <span className="pc-sync-foot-hint">{uiText('请先在页面上方选择启动器存档目录。')}</span>
                        <button type="button" className="btn" onClick={onClose}>{uiText('关闭')}</button>
                    </>
                ) : (
                    <>
                        <span className="pc-sync-foot-hint">
                            {preview ? `${uiText('已选')} ${summary.selected} / ${slots.length} ${uiText('个槽位')}` : ''}
                            {preview && summary.conflicts > 0 ? ` · ${uiText('冲突槽位')} ${summary.conflicts}` : ''}
                        </span>
                        <button type="button" className="btn" disabled={syncing} onClick={close}>{uiText('取消')}</button>
                        <button
                            type="button"
                            className="btn primary"
                            disabled={!bridged || busy || !preview || !canPair || blocked || !chosenSlots.length}
                            onClick={() => void startSync()}
                        >
                            <Icon name={syncing ? 'refresh' : 'shield'} size={15} className={syncing ? 'pc-spin' : undefined}/>
                            {syncing
                                ? uiText('正在备份并同步…')
                                : preview ? `${uiText('备份并同步')} ${summary.selected} ${uiText('个槽位')}` : uiText('备份并同步')}
                        </button>
                    </>
                )}
            </footer>
        </dialog>
    );
    return typeof document === 'undefined' ? content : createPortal(content, document.body);
}

import {Icon} from '../../components/Icon';
import {uiText} from '../../i18n';
import {cx, formatDateTime, prettySize} from '../../lib/format';
import {
    launcherBlockReasonLabel,
    suggestedSyncSlotSelection,
    syncSelectionSummary,
    syncSlotStateLabel,
    syncSlotTone,
    slotIsConflict,
} from './model';
import type {PCSaveSyncPreview, PCSaveSyncSlot} from './types';

export function PCSaveSyncBackupBanner({backupDir, proposed = false}: {backupDir?: string; proposed?: boolean}) {
    return (
        <aside className="pc-sync-backup" aria-label={uiText('同步前自动备份')}>
            <Icon name="shield" size={18}/>
            <div>
                <strong>{uiText('同步前自动完整备份目标存档；不会删除备份')}</strong>
                {backupDir ? (
                    <>
                        <small>{uiText(proposed ? '预计备份位置' : '备份位置')}</small>
                        <code title={backupDir}>{backupDir}</code>
                    </>
                ) : (
                    <small>{uiText('读取槽位后显示预计备份位置。')}</small>
                )}
            </div>
        </aside>
    );
}

type ReviewProps = {
    preview: PCSaveSyncPreview;
    selectedSlots: readonly string[];
    disabled?: boolean;
    onToggle: (slot: PCSaveSyncSlot, checked: boolean) => void;
    onSelectAll: () => void;
    onClearAll: () => void;
};



/**
 * Review pane for a sync preview: warnings, mutable slot selection, conflict
 * warnings and the automatic-backup banner. Purely presentational so it can be
 * rendered (and tested) without the native bridge.
 */
export function PCSaveSyncReview({
    preview,
    selectedSlots,
    disabled = false,
    onToggle,
    onSelectAll,
    onClearAll,
}: ReviewProps) {
    const slots = preview.slots ?? [];
    const suggested = suggestedSyncSlotSelection(slots);
    const summary = syncSelectionSummary(slots, selectedSlots);
    const runningMessage = preview.running
        ? `${uiText('目标启动器或游戏正在运行，暂时无法同步。')}${preview.runningReason ? ` ${launcherBlockReasonLabel(preview.runningReason)}` : ''}`
        : launcherBlockReasonLabel(preview.runningReason);

    return (
        <div className="pc-sync-review">
            {runningMessage && (
                <p className="pc-sync-alert is-warn" role="alert">
                    <Icon name="alert" size={16}/><span>{runningMessage}</span>
                </p>
            )}
            {!!preview.warnings?.length && (
                <ul className="pc-sync-warnings">
                    {preview.warnings.map((warning, index) => (
                        <li key={index}>
                            <Icon name="info" size={15}/><span>{uiText(warning)}</span>
                        </li>
                    ))}
                </ul>
            )}

            <div className="pc-sync-slots-block">
                <div className="pc-sync-slots-head">
                    <div>
                        <h3>{uiText('可同步槽位')}</h3>
                        <p>{uiText('默认选中未保存或目标较旧的槽位；较新或相同的槽位需要手动勾选。')}</p>
                    </div>
                    <div className="pc-sync-slots-actions">
                        <span className="pc-sync-count">{uiText('已选')} {summary.selected} / {slots.length}</span>
                        <button
                            type="button"
                            className="btn sm soft"
                            disabled={disabled || !suggested.length}
                            title={uiText('全选建议同步的槽位，不包含冲突或相同内容的槽位')}
                            onClick={onSelectAll}
                        >
                            {uiText('全选')}
                        </button>
                        <button
                            type="button"
                            className="btn sm ghost"
                            disabled={disabled || !summary.selected}
                            onClick={onClearAll}
                        >
                            {uiText('取消全选')}
                        </button>
                    </div>
                </div>

                {slots.length ? (
                    <div className="pc-sync-slots" role="group" aria-label={uiText('可同步槽位')}>
                        {slots.map(slot => {
                            const conflict = slotIsConflict(slot);
                            const checked = selectedSlots.includes(slot.slot);
                            const stateLabel = syncSlotStateLabel(slot);
                            return (
                                <label
                                    key={slot.slot}
                                    className={cx('pc-sync-slot', conflict && 'is-conflict', checked && 'is-checked')}
                                    data-slot={slot.slot}
                                    data-state={slot.targetState}
                                    data-conflict={conflict ? 'true' : undefined}
                                    data-checked={checked ? 'true' : undefined}
                                >
                                    <input
                                        type="checkbox"
                                        checked={checked}
                                        disabled={disabled}
                                        aria-label={`${slot.slot}${slot.title ? ` · ${slot.title}` : ''} · ${uiText(stateLabel)}`}
                                        onChange={event => onToggle(slot, event.target.checked)}
                                    />
                                    <span className="pc-sync-slot-main">
                                        <span className="pc-sync-slot-title">
                                            <strong>{slot.slot}</strong>
                                            {slot.title && <span>{slot.title}</span>}
                                        </span>
                                        <span className="pc-sync-slot-meta">
                                            {uiText('来源')} {formatDateTime(slot.sourceTime)} · {prettySize(slot.sourceSize || 0)}
                                        </span>
                                    </span>
                                    <span className="pc-sync-slot-state">
                                        <em className={cx('pc-sync-state', `is-${syncSlotTone(slot)}`)}>{uiText(stateLabel)}</em>
                                        {slot.targetTime > 0 && (
                                            <small>{uiText('目标')} {formatDateTime(slot.targetTime)}</small>
                                        )}
                                    </span>
                                </label>
                            );
                        })}
                    </div>
                ) : (
                    <p className="pc-sync-empty-line" role="status">{uiText('没有找到可同步的剧情槽位。')}</p>
                )}
            </div>

            {summary.conflicts > 0 && (
                <p className="pc-sync-alert is-error" role="alert">
                    <Icon name="alert" size={16}/>
                    <span>{uiText('已选')} {summary.conflicts} {uiText('个冲突槽位：继续同步会覆盖目标中较新或相同的进度。')}</span>
                </p>
            )}

            <PCSaveSyncBackupBanner backupDir={preview.backupDir} proposed/>
        </div>
    );
}

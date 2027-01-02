import {Icon} from '../../components/Icon';
import {uiText} from '../../i18n';
import {cleanError, cx, formatDateTime} from '../../lib/format';
import {PCSaveSyncBackupBanner} from './PCSaveSyncReview';
import type {PCSaveSyncResult} from './types';

type Props = {
    result: PCSaveSyncResult;
    sourceName: string;
    targetName: string;
};

/** In-dialog summary of one finished sync attempt, including partial results. */
export function PCSaveSyncResultView({result, sourceName, targetName}: Props) {
    const completed = result.completed ?? [];
    const pending = result.pending ?? [];
    const total = completed.length + pending.length;
    const allDone = !result.failed && pending.length === 0 && completed.length > 0;
    const verified = Boolean(result.verified) && allDone;
    const heading = allDone
        ? (verified ? uiText('同步完成') : uiText('同步完成，但回读校验未通过'))
        : uiText('同步未全部完成');
    const summary = allDone
        ? `${uiText('已完成')} ${completed.length} ${uiText('个槽位')} · ${verified ? uiText('全部槽位已通过回读校验。') : uiText('回读校验未通过，请检查目标存档。')}`
        : `${uiText('已完成')} ${completed.length} / ${total} ${uiText('个槽位')} · ${uiText('其余槽位尚未完成，请查看原因。')}`;

    return (
        <div className="pc-sync-result">
            <div className="pc-sync-result-head">
                <span className={cx('pc-sync-result-icon', !(allDone && verified) && 'is-warn')}>
                    <Icon name={allDone && verified ? 'check-circle' : 'alert'} size={24}/>
                </span>
                <div>
                    <h3>{heading}</h3>
                    <p>{summary}</p>
                </div>
            </div>

            <dl className="pc-sync-result-facts">
                <div>
                    <dt>{uiText('来源启动器')}</dt>
                    <dd>{sourceName}</dd>
                </div>
                <div>
                    <dt>{uiText('目标启动器')}</dt>
                    <dd>{targetName}</dd>
                </div>
                <div>
                    <dt>{uiText('回读校验')}</dt>
                    <dd>{result.verified ? uiText('已通过') : uiText('未通过')}</dd>
                </div>
                {result.storageCopied && (
                    <div>
                        <dt>{uiText('配套存储')}</dt>
                        <dd>{uiText('已复制')}</dd>
                    </div>
                )}
            </dl>

            {(completed.length > 0 || pending.length > 0) && (
                <div className="pc-sync-result-entries" aria-label={uiText('同步槽位结果')}>
                    {completed.map(entry => (
                        <div key={`done-${entry.slot}`} className="is-done">
                            <strong>{entry.slot}</strong>
                            <span>{`v${entry.version}${entry.targetTime ? ` · ${formatDateTime(entry.targetTime)}` : ''}`}</span>
                        </div>
                    ))}
                    {pending.map(slot => (
                        <div key={`pending-${slot}`} className="is-pending">
                            <strong>{slot}</strong>
                            <span>{uiText('尚未完成')}</span>
                        </div>
                    ))}
                </div>
            )}

            {result.failed && (
                <p className="pc-sync-alert is-error" role="alert">
                    <Icon name="alert" size={16}/><span>{cleanError(result.failed)}</span>
                </p>
            )}

            {result.backupDir && <PCSaveSyncBackupBanner backupDir={result.backupDir}/>}
        </div>
    );
}

import {uiText} from '../../../i18n';
import type {PS5Backup} from '../../../types';
import {EMPTY_MODULE, moduleById} from '../../../game-modules';
import {ContentArtwork} from '../../../components/ContentArtwork';
import {formatDateTime, prettySize} from '../../../lib/format';
import {Icon} from '../../../components/Icon';

function shortDateTime(timestamp: number): string {
    if (!timestamp) return formatDateTime(timestamp);
    const date = new Date(timestamp < 1e10 ? timestamp * 1000 : timestamp);
    if (Number.isNaN(date.getTime())) return formatDateTime(timestamp);
    const pad = (value: number) => String(value).padStart(2, '0');
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function WorkbenchBackupsCard({
    backups,
    loading,
    error,
    canOpen,
    busyOpen,
    onOpenBackup,
    onRefresh,
}: {
    backups: PS5Backup[];
    loading: boolean;
    error: string;
    canOpen: boolean;
    busyOpen: boolean;
    onOpenBackup: (backup: PS5Backup) => void;
    onRefresh: () => void;
}) {
    const rows = backups.slice(0, 4);
    return (
        <section className="wb-backups-card">
            {error ? (
                <div className="studio-empty-inline wb-empty is-compact">
                    <p>{uiText("读取备份失败")}</p>
                    <span>{error}</span>
                    <button type="button" className="btn sm" onClick={onRefresh}>
                        <Icon name="refresh" size={13} />
                        {uiText("重试")}</button>
                </div>
            ) : loading && backups.length === 0 ? (
                <div className="wb-backup-skeleton" aria-label={uiText("正在读取备份")}>
                    <span />
                    <span />
                </div>
            ) : rows.length === 0 ? (
                <div className="studio-empty-inline wb-empty is-compact">
                    <span className="studio-state-icon">
                        <Icon name="inbox" size={19} />
                    </span>
                    <p>{uiText("还没有下载的存档备份")}</p>
                    <span>{uiText("在设备页配对 PS5 并下载后，最近备份会出现在这里。")}</span>
                </div>
            ) : (
                <div className="wb-backup-list">
                    <div className="wb-table-head">
                        <span>{uiText("游戏 / 存档")}</span>
                        <span>{uiText("平台")}</span>
                        <span>{uiText("大小")}</span>
                        <span>{uiText("备份时间")}</span>
                    </div>
                    {rows.map((backup) => {
                        const gameModule = moduleById(backup.gameId) || EMPTY_MODULE;
                        const slotCount = backup.slotCount || backup.slots.length;
                        const meta = [
                            slotCount > 0 ? `${slotCount}${uiText(" 个存档槽")}` : `${backup.images}${uiText(" 个镜像文件")}`,
                            backup.images > 0 && slotCount > 0 ? `${backup.images}${uiText(" 个镜像文件")}` : '',
                            !backup.hasImported && !backup.hasWorkspace ? uiText("待导入") : backup.titleId,
                            backup.slots.map(slot => slot.progress).filter(Boolean).slice(0, 2).join('、'),
                        ]
                            .filter(Boolean)
                            .join(' · ');
                        return (
                            <button
                                type="button"
                                className="wb-backup-row"
                                key={backup.id}
                                title={backup.importedPath || backup.downloadDir}
                                disabled={!canOpen || (!backup.hasImported && !backup.hasWorkspace)}
                                onClick={() => onOpenBackup(backup)}
                            >
                                <ContentArtwork
                                    className="wb-thumb"
                                    src={gameModule.cover}
                                    moduleId={backup.gameId}
                                    titleId={backup.titleId}
                                    title={backup.titleName || backup.titleId}
                                />
                                <span className="wb-backup-copy">
                                    <strong>{backup.titleName || gameModule.name}</strong>
                                    <small>{meta}</small>
                                </span>
                                <span className="wb-platform">PS5</span>
                                <span className="wb-size">{backup.size ? prettySize(backup.size) : '—'}</span>
                                <span className="wb-backup-time">{shortDateTime(backup.createdAt)}</span>
                                <Icon name="chevron-right" size={14} />
                            </button>
                        );
                    })}
                </div>
            )}
            {busyOpen && <span className="wb-backups-busy">{uiText("正在读取存档…")}</span>}
        </section>
    );
}

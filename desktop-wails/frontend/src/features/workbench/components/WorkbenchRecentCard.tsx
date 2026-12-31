import {uiText} from '../../../i18n';
import type {RecentSave} from '../../../hooks/useRecentSaves';
import type {PS5Backup} from '../../../types';
import {EMPTY_MODULE, moduleById, moduleShortName} from '../../../game-modules';
import {ContentArtwork} from '../../../components/ContentArtwork';
import {fileLeaf, relativeTime} from '../../../lib/format';
import {Icon} from '../../../components/Icon';

export function WorkbenchRecentCard({
    recent,
    backups = [],
    canOpen,
    onOpen,
    onOpenRecent,
}: {
    recent: RecentSave[];
    backups?: PS5Backup[];
    canOpen: boolean;
    onOpen: () => void;
    onOpenRecent: (entry: RecentSave) => void;
}) {
    return (
        <section className="wb-recent-card">
            {recent.length === 0 ? (
                <div className="studio-empty-inline wb-empty">
                    <span className="studio-state-icon">
                        <Icon name="inbox" size={20} />
                    </span>
                    <p>{uiText("还没有打开记录")}</p>
                    <span>{uiText("打开存档后，最近文件会出现在这里。")}</span>
                    <button type="button" className="btn sm" disabled={!canOpen} onClick={onOpen}>
                        {uiText("打开存档")}</button>
                </div>
            ) : (
                <div className="wb-recent-list">
                    {recent.slice(0, 4).map((entry) => {
                        const module = moduleById(entry.gameId) || EMPTY_MODULE;
                        const meta = [
                            entry.editorName || moduleShortName(entry.gameId),
                            entry.editorName ? entry.name : `${entry.slotCount}${uiText(" 个存档槽")}`,
                            entry.editorName ? entry.primaryProgress : fileLeaf(entry.path),
                        ].join(' · ');
                        return (
                            <button
                                type="button"
                                className="wb-recent-row"
                                key={entry.path}
                                title={entry.path}
                                disabled={!canOpen}
                                onClick={() => onOpenRecent(entry)}
                            >
                                <ContentArtwork
                                    className="wb-thumb"
                                    src={module.cover}
                                    moduleId={entry.gameId}
                                    titleId={backups.find((backup) => [backup.downloadDir, backup.importedPath, backup.workspacePath].some((path) => path && entry.path.replace(/\\/g, '/').toLowerCase().startsWith(path.replace(/\\/g, '/').toLowerCase())))?.titleId}
                                    title={entry.primaryLabel}
                                />
                                <span className="wb-recent-copy">
                                    <strong>{entry.primaryLabel || entry.name}</strong>
                                    <small>{meta}</small>
                                </span>
                                <span className="wb-recent-time">{relativeTime(entry.openedAt)}</span>
                                <Icon name="chevron-right" size={14} />
                            </button>
                        );
                    })}
                </div>
            )}
        </section>
    );
}

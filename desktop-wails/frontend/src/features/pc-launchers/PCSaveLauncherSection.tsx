import {Icon} from '../../components/Icon';
import {uiText} from '../../i18n';
import {cx} from '../../lib/format';
import {launcherBadges, launcherBlockReasonLabel, launcherIcon, selectedLauncherInfo} from './model';
import type {PCSaveLauncherInfo, PCSaveLaunchersState} from './types';
import './pc-launchers.css';

type Props = {
    state?: PCSaveLaunchersState;
    loading: boolean;
    busy: boolean;
    bridged: boolean;
    error?: string;
    /** Launcher currently being selected or assigned a folder (shows a card spinner). */
    pendingId?: string;
    onSelect: (id: string) => void;
    onChooseFolder: (info: PCSaveLauncherInfo) => void;
    onRetry: () => void;
    onOpenSync: () => void;
};

const SKELETON_CARDS = [0, 1, 2, 3, 4];

function LauncherCard({
    info,
    selected,
    pending,
    locked,
    onSelect,
    onChooseFolder,
}: {
    info: PCSaveLauncherInfo;
    selected: boolean;
    pending: boolean;
    locked: boolean;
    onSelect: (id: string) => void;
    onChooseFolder: (info: PCSaveLauncherInfo) => void;
}) {
    const folderAction = info.folder ? uiText('更改目录') : uiText('选择目录');
    return (
        <article
            className={cx(
                'pc-launcher-card',
                selected && 'is-selected',
                info.running && 'is-running',
                !info.folder && 'is-missing',
                pending && 'is-pending',
                locked && 'is-locked',
            )}
            data-launcher={info.id}
            data-selected={selected ? 'true' : undefined}
            data-pending={pending ? 'true' : undefined}
            onClick={locked ? undefined : () => onSelect(info.id)}
        >
            <button
                type="button"
                className="pc-launcher-pick"
                aria-pressed={selected}
                disabled={locked}
                onClick={event => {
                    event.stopPropagation();
                    onSelect(info.id);
                }}
            >
                <span className="pc-launcher-head">
                    <span className="pc-launcher-icon" aria-hidden="true">
                        <Icon name={launcherIcon(info.id)} size={20}/>
                    </span>
                    <span className="pc-launcher-title">
                        <strong>{info.name}</strong>
                        {info.detail && <small className="pc-launcher-detail" title={uiText(info.detail)}>{uiText(info.detail)}</small>}
                    </span>
                    <span className="pc-launcher-check" aria-hidden="true">
                        {pending
                            ? <Icon name="refresh" size={12} className="pc-spin"/>
                            : selected && <Icon name="check" size={13} strokeWidth={2.4}/>}
                    </span>
                </span>
                <span className="pc-launcher-badges">
                    {launcherBadges(info).map(badge => (
                        <em
                            key={badge.label}
                            className={cx('pc-launcher-badge', `is-${badge.tone}`)}
                            title={badge.reason ? launcherBlockReasonLabel(badge.reason) : undefined}
                        >
                            {uiText(badge.label)}
                        </em>
                    ))}
                </span>
                <span className={cx('pc-launcher-folder', !info.folder && 'is-empty')} title={info.folder || undefined}>
                    <Icon name="folder" size={13}/>
                    <span className="pc-launcher-folder-path">{info.folder || uiText('尚未选择存档目录')}</span>
                </span>
            </button>
            <footer className="pc-launcher-foot">
                <span className="pc-launcher-slots">{info.slots || 0} {uiText('个槽位')}</span>
                <button
                    type="button"
                    className="btn sm pc-launcher-folder-btn"
                    disabled={locked}
                    aria-label={`${folderAction} · ${info.name}`}
                    title={`${folderAction} · ${info.name}`}
                    onClick={event => {
                        event.stopPropagation();
                        onChooseFolder(info);
                    }}
                >
                    <Icon name={info.folder ? 'folder' : 'folder-open'} size={14}/>
                    {folderAction}
                </button>
            </footer>
        </article>
    );
}

export function PCSaveLauncherSection({
    state,
    loading,
    busy,
    bridged,
    error,
    pendingId,
    onSelect,
    onChooseFolder,
    onRetry,
    onOpenSync,
}: Props) {
    const launchers = state?.launchers ?? [];
    const selectedInfo = selectedLauncherInfo(state);
    const selectedId = state?.selected || selectedInfo?.id || '';
    const locked = loading || busy || !bridged;
    const syncDisabled = !bridged || busy || loading || (!state && !!error);

    return (
        <section
            className={cx('studio-card pc-launcher-section', (loading || busy) && 'is-busy')}
            aria-labelledby="pc-launcher-heading"
            aria-busy={loading || busy || !!pendingId || undefined}
        >
            {pendingId && <span className="sr-only" role="status">{uiText('正在更新启动器与存档列表…')}</span>}
            <div className="pc-launcher-section-head">
                <div className="pc-launcher-section-copy">
                    <h2 id="pc-launcher-heading">{uiText('选择启动器')}</h2>
                    <p>{uiText('先选择要管理的启动器；需要迁移进度时，可以同步到另一个启动器，写入前会自动完整备份目标存档。')}</p>
                </div>
                <button type="button" className="btn primary pc-sync-open" disabled={syncDisabled} onClick={onOpenSync}>
                    <Icon name="compare" size={16}/>
                    {uiText('同步到其他启动器')}
                </button>
            </div>

            {!state ? (
                loading ? (
                    <div className="pc-launcher-grid pc-launcher-grid-skeleton" role="status" aria-label={uiText('正在检测启动器…')}>
                        {SKELETON_CARDS.map(index => <span key={index} className="pc-launcher-skeleton" aria-hidden="true"/>)}
                        <span className="sr-only">{uiText('正在检测启动器…')}</span>
                    </div>
                ) : !bridged ? (
                    <div className="pc-launcher-empty" role="status">
                        <span className="pc-launcher-empty-icon"><Icon name="monitor" size={24}/></span>
                        <strong>{uiText('启动器检测不可用')}</strong>
                        <p>{uiText('连接桌面端后会自动检测 VODKA、Tequila、LarpCity、Darner 与 CNF Launcher。')}</p>
                    </div>
                ) : error ? (
                    <div className="pc-launcher-empty is-error" role="alert">
                        <span className="pc-launcher-empty-icon"><Icon name="alert" size={24}/></span>
                        <strong>{uiText('无法读取启动器列表')}</strong>
                        <p>{error}</p>
                        <button type="button" className="btn sm" disabled={busy} onClick={onRetry}>
                            <Icon name="refresh" size={14}/>{uiText('重试')}
                        </button>
                    </div>
                ) : (
                    <div className="pc-launcher-empty" role="status">
                        <span className="pc-launcher-empty-icon"><Icon name="layers" size={24}/></span>
                        <strong>{uiText('尚未读取启动器')}</strong>
                        <p>{uiText('点击「重新检测」读取本机启动器与存档目录。')}</p>
                        <button type="button" className="btn sm" disabled={busy} onClick={onRetry}>
                            <Icon name="refresh" size={14}/>{uiText('重新检测')}
                        </button>
                    </div>
                )
            ) : (
                <>
                    {error && (
                        <p className="pc-launcher-alert" role="alert">
                            <Icon name="alert" size={16}/>
                            <span>{error}</span>
                            <button type="button" className="btn sm" disabled={busy} onClick={onRetry}>
                                <Icon name="refresh" size={14}/>{uiText('重新检测')}
                            </button>
                        </p>
                    )}
                    {launchers.length ? (
                        <div className="pc-launcher-grid" role="group" aria-label={uiText('启动器')}>
                            {launchers.map(info => (
                                <LauncherCard
                                    key={info.id}
                                    info={info}
                                    selected={info.id === selectedId}
                                    pending={info.id === pendingId}
                                    locked={locked}
                                    onSelect={onSelect}
                                    onChooseFolder={onChooseFolder}
                                />
                            ))}
                        </div>
                    ) : (
                        <div className="pc-launcher-empty" role="status">
                            <span className="pc-launcher-empty-icon"><Icon name="layers" size={24}/></span>
                            <strong>{uiText('未检测到可用启动器')}</strong>
                            <p>{uiText('请确认已安装受支持的 GTA VI 存档启动器，然后重新检测。')}</p>
                            <button type="button" className="btn sm" disabled={busy} onClick={onRetry}>
                                <Icon name="refresh" size={14}/>{uiText('重新检测')}
                            </button>
                        </div>
                    )}
                    {selectedInfo && !selectedInfo.folder && (
                        <p className="pc-launcher-notice" role="status">
                            <Icon name="info" size={16}/>
                            <span>{uiText('未找到存档目录，请选择该启动器的 data / 存档目录。')}</span>
                        </p>
                    )}
                    {!!state.warnings?.length && (
                        <div className="pc-launcher-warnings">
                            {state.warnings.map((warning, index) => (
                                <p className="pc-launcher-warning" role="status" key={index}>
                                    <Icon name="alert" size={15}/>
                                    <span>{uiText(warning)}</span>
                                </p>
                            ))}
                        </div>
                    )}
                </>
            )}
        </section>
    );
}

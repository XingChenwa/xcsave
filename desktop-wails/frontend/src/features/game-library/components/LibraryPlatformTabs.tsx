import {uiText} from '../../../i18n';
import {
    PLATFORMS,
    type LibraryPlatformFilter,
} from '../../../game-modules';
import {PlatformIcon} from '../../../components/PlatformBadge';
import type {ExternalModuleInfo} from '../../../types';
import {installedCount} from '../../../game-modules/installed';

/**
 * v0.4 segmented platform control (replaces the old oversized pill tabs).
 */
export function LibraryPlatformTabs({
    catalog,
    platform,
    onChange,
}: {
    catalog: ExternalModuleInfo[];
    platform: LibraryPlatformFilter;
    onChange: (next: LibraryPlatformFilter) => void;
}) {
    return (
        <div className="lib-segments-row">
            <div className="lib-segments" role="tablist" aria-label={uiText("平台分区")}>
                <button
                    type="button"
                    role="tab"
                    aria-selected={platform === 'all'}
                    className={platform === 'all' ? 'is-active' : ''}
                    onClick={() => onChange('all')}
                >
                    <span className="lib-segment-label">{uiText("全部")}</span>
                    <span className="lib-segment-count">{installedCount(catalog)}</span>
                </button>
                {PLATFORMS.map((item) => (
                    <button
                        type="button"
                        role="tab"
                        key={item.id}
                        aria-selected={platform === item.id}
                        className={platform === item.id ? 'is-active' : ''}
                        onClick={() => onChange(item.id)}
                    >
                        <PlatformIcon platform={item.id} size={15}/>
                        <span className="lib-segment-label">{item.label}</span>
                        <span className="lib-segment-count">{installedCount(catalog, item.id)}</span>
                    </button>
                ))}
            </div>
            <span className="lib-segments-hint">{uiText("平台分区 · 游戏模块按所属平台归档")}</span>
        </div>
    );
}

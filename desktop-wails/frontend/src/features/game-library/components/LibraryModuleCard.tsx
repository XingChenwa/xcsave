import {uiText} from '../../../i18n';
import type {OpenResult} from '../../../types';
import type {RecentSave} from '../../../hooks/useRecentSaves';
import type {ModuleDef} from '../../../game-modules';
import {Icon} from '../../../components/Icon';
import {ContentArtwork} from '../../../components/ContentArtwork';
import {ModuleAuthors} from '../../../components/ModuleAuthors';
import {PlatformTag} from '../../../components/PlatformBadge';
import {recentCountForModule} from '../model';

/**
 * v0.4 compact module card (376x300 at 1440): 124px artwork + 3 stats + actions.
 * Replaces the 766x532 feature card and its large 448px side column.
 */
export function LibraryModuleCard({
    module,
    opened,
    activeGameId,
    recent,
    canOpen,
    onOpen,
    onOpenEditor,
    onOpenWorkspace,
}: {
    module: ModuleDef;
    opened: OpenResult | null;
    activeGameId: string;
    recent: RecentSave[];
    canOpen: boolean;
    onOpen: (gameId: string) => void;
    onOpenEditor: (gameId: string) => void;
    onOpenWorkspace: (gameId: string) => void;
}) {
    const openedMatches = Boolean(opened && activeGameId === module.id);
    const recentCount = recentCountForModule(module, recent);
    const categories = openedMatches ? opened?.sections.length ?? module.categoryCount : module.categoryCount;
    const slots = openedMatches ? opened?.slots.length ?? 0 : null;
    return (
        <article className="studio-card lib-module-card">
            <div className="lib-module-art">
                <span className="lib-module-glow" aria-hidden="true"/>
                <span className="lib-module-tags">
                    <span className="lib-art-tag">{uiText("已安装模块")}</span>
                    {module.platforms.map((platform) => (
                        <PlatformTag key={platform} platform={platform} muted/>
                    ))}
                </span>
                <ContentArtwork className="lib-module-logo" src={module.cover} moduleId={module.id} kind="editor"/>
            </div>
            <div className="lib-module-body">
                <div className="lib-module-title-row">
                    <h2>{module.name}</h2>
                    <span className="studio-pill">{module.shortName}</span>
                </div>
                <ModuleAuthors authors={module.authors} language={module.language}/>
                <p className="lib-module-sub">{module.subtitle}</p>
                <div className="lib-module-stats">
                    <div>
                        <strong>{recentCount}</strong>
                        <span>{uiText("最近打开")}</span>
                    </div>
                    <div>
                        <strong>{categories}</strong>
                        <span>{uiText("编辑分类")}</span>
                    </div>
                    <div>
                        <strong>{slots === null ? '—' : slots}</strong>
                        <span>{uiText("存档槽")}</span>
                    </div>
                </div>
                <div className="lib-module-actions">
                    <button
                        type="button"
                        className="btn primary sm"
                        onClick={() => onOpenWorkspace(module.id)}
                    >
                        <Icon name="arrow-right" size={14}/>
                        {uiText("打开工作区")}</button>
                    {openedMatches ? (
                        <button type="button" className="btn sm" onClick={() => onOpenEditor(module.id)}>
                            <Icon name="pencil" size={13}/>
                            {uiText("继续编辑")}</button>
                    ) : (
                        <button
                            type="button"
                            className="btn sm"
                            disabled={!canOpen}
                            onClick={() => onOpen(module.id)}
                        >
                            <Icon name="folder-open" size={13}/>
                            {uiText("打开存档")}</button>
                    )}
                    <button
                        type="button"
                        className="btn icon-only lib-more-btn"
                        title={uiText("更多模块操作（即将支持）")}
                        aria-label={uiText("更多模块操作")}
                        disabled
                    >
                        <Icon name="more-horizontal" size={17}/>
                    </button>
                </div>
            </div>
        </article>
    );
}

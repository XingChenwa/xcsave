import {uiText} from '../../../i18n';
import type {ExternalModuleInfo, OpenResult} from '../../../types';
import {needsBackupPicker} from '../../../game-modules/workspaces';
import {definitionForInstalled, platformLabelForModule} from '../../../game-modules';
import {Icon} from '../../../components/Icon';
import {ContentArtwork} from '../../../components/ContentArtwork';
import {ModuleAuthors} from '../../../components/ModuleAuthors';

/**
 * Compact "my games" card: one 336x110 module tile per installed module plus
 * the dashed add-module row. Replaces the old 540x260 featured artwork card.
 */
export function WorkbenchGamesCard({
    catalog,
    bridged,
    onLaunchModule,
    onOpenDocs,
    opened,
    activeGameId,
    canOpen,
    onOpenWorkspace,
    onOpenGame,
    onContinue,
    onOpenLibrary,
}: {
    catalog: ExternalModuleInfo[];
    bridged: boolean;
    onLaunchModule: (id: string) => void;
    onOpenDocs: () => void;
    opened: OpenResult | null;
    activeGameId: string;
    canOpen: boolean;
    onOpenWorkspace: (gameId: string) => void;
    onOpenGame: (gameId: string) => void;
    onContinue: () => void;
    onOpenLibrary: () => void;
}) {
    return (
        <section className="studio-card wb-card wb-games-card">
            <div className="studio-section-head">
                <h2>{uiText("我的编辑器")}</h2>
                <button type="button" className="studio-text-link" onClick={onOpenLibrary}>
                    {uiText("游戏库")}<Icon name="arrow-right" size={14} />
                </button>
            </div>

            <div className="wb-module-list">
                {catalog
                    .filter((entry) => entry.compatible)
                    .map((entry) => {
                        const module = definitionForInstalled(entry);
                        const openedMatches = Boolean(opened && activeGameId === module.id);
                        const meta = openedMatches
                            ? `${opened?.slots.length ?? 0}${uiText(" 个存档槽 · ")}${opened?.sections.length ?? 0}${uiText(" 个编辑分类")}`
                            : `${entry.kind === 'external' ? uiText("外部编辑器") : `${module.categoryCount}${uiText(" 个编辑分类")}`} · ${platformLabelForModule(module)}`;
                        return (
                            <div className="wb-module-entry" key={module.id}>
                                <article className="wb-module">
                                    <ContentArtwork
                                        className="wb-module-logo"
                                        src={module.cover}
                                        moduleId={module.id}
                                        kind="editor"
                                    />
                                    <div className="wb-module-copy">
                                        <span className="wb-installed-pill">{uiText("已安装")}</span>
                                        <h3>{module.name}</h3>
                                        <ModuleAuthors authors={entry.authors} language={entry.language} />
                                        <p>{module.subtitle}</p>
                                        <small>{meta}</small>
                                    </div>
                                </article>
                                <div className="wb-module-actions">
                                    <button
                                        type="button"
                                        className="btn primary sm"
                                        disabled={
                                            entry.kind === 'external' &&
                                            (!bridged ||
                                                entry.status === 'starting' ||
                                                (entry.status === 'error' && entry.running))
                                        }
                                        onClick={() =>
                                            entry.kind === 'external'
                                                ? onLaunchModule(module.id)
                                                : onOpenWorkspace(module.id)
                                        }
                                    >
                                        <Icon name="arrow-right" size={14} />
                                        {entry.kind === 'external'
                                            ? entry.running
                                                ? uiText("打开编辑器")
                                                : needsBackupPicker(entry) ? uiText("选择存档") : uiText("启动编辑器")
                                            : uiText("打开工作区")}
                                    </button>
                                    {entry.kind === 'external' ? null : openedMatches ? (
                                        <button type="button" className="btn sm" onClick={onContinue}>
                                            <Icon name="pencil" size={13} />
                                            {uiText("继续编辑")}</button>
                                    ) : (
                                        <button
                                            type="button"
                                            className="btn sm"
                                            disabled={!canOpen}
                                            onClick={() => onOpenGame(module.id)}
                                        >
                                            <Icon name="folder-open" size={13} />
                                            {uiText("打开存档")}</button>
                                    )}
                                </div>
                            </div>
                        );
                    })}
            </div>

            {catalog.every((entry) => !entry.compatible) && (
                <p className="wb-device-note">
                    {uiText("还没有可用的编辑器。可以先下载备份，需要编辑时再安装游戏模块。")}</p>
            )}
            <button type="button" className="wb-add-module" onClick={onOpenDocs}>
                <Icon name="plus" size={16} />
                <strong>{uiText("安装编辑器")}</strong>
                <span>{uiText("查看安装与使用指南")}</span>
            </button>
        </section>
    );
}

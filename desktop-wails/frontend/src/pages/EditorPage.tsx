import {UpdateDownloadHelp,isUpdateDownloadFailure,updateDownloadFailureText} from '../features/module-store/UpdateDownloadHelp';
import {uiText} from '../i18n';
import {useEffect, useMemo, useState} from 'react';
import type {useSaveWorkspace} from '../hooks/useSaveWorkspace';
import type {ModuleDef} from '../game-modules';
import {cleanError, isImportedPS5Pack} from '../lib/format';
import {Callout} from '../components/Callout';
import {EditorDocBar} from '../components/EditorDocBar';
import {EditorInspector} from '../components/EditorInspector';
import {FilterBar} from '../components/FilterBar';
import {Sidebar} from '../components/Sidebar';
import {UploadDialog} from '../components/UploadDialog';
import {ViewContent} from '../components/ViewContent';
import {ViewHeader} from '../components/ViewHeader';

export function EditorPage({
    ws,
    module,
    gameLabel,
    onBackToWorkspace,
    onOpenAnother,
}: {
    ws: ReturnType<typeof useSaveWorkspace>;
    module: ModuleDef;
    gameLabel: string;
    onBackToWorkspace: () => void;
    onOpenAnother: () => void;
}) {
    const {opened, slot, sectionId, view} = ws;
    const [uploadOpen, setUploadOpen] = useState(false);
    const canReturnToPS5 = useMemo(() => isImportedPS5Pack(opened?.path), [opened?.path]);
    useEffect(() => {
        setUploadOpen(false);
    }, [opened?.path]);
    const activeSlot = useMemo(
        () => opened?.slots.find((item) => item.file === slot),
        [opened, slot],
    );
    const exportName = useMemo(() => {
        const source = activeSlot?.inner || activeSlot?.name || activeSlot?.file || opened?.name || '';
        return source.split('/').pop() || uiText('存档');
    }, [activeSlot, opened]);
    const sectionMap = useMemo(
        () => new Map((opened?.sections || []).map((section) => [section.id, section])),
        [opened],
    );
    const activeSection = sectionMap.get(sectionId);
    const activeGroup = useMemo(
        () => opened?.groups.find((group) => group.sections.includes(sectionId)),
        [opened, sectionId],
    );
    const effectiveModifiedSlots = useMemo(() => {
        const next = {...ws.modifiedSlots};
        for (const draft of ws.drafts) next[draft.slot] = true;
        return next;
    }, [ws.drafts, ws.modifiedSlots]);
    if (!opened) return null;

    const sectionTitle = activeSection?.zh || sectionId;
    const progressLine = view?.progress || activeSlot?.progress || opened.name || '';

    return (
        <div className="editor-page">
            <EditorDocBar
                module={module}
                gameLabel={gameLabel}
                slots={opened.slots}
                activeSlot={activeSlot}
                slot={slot}
                modifiedSlots={effectiveModifiedSlots}
                undoCount={ws.undoCount}
                undoing={ws.undoing}
                redoCount={ws.redoCount}
                redoing={ws.redoing}
                pendingCount={ws.pendingCount}
                draftRedoCount={ws.draftRedoCount}
                savingAll={ws.savingAll}
                exporting={ws.exporting}
                exportName={exportName}
                showReturn={canReturnToPS5}
                onBack={onBackToWorkspace}
                onUndo={() => void ws.undoLast()}
                onRedo={() => void ws.redoLast()}
                onSaveAll={() => void ws.saveAll()}
                onExport={() => void ws.exportSave()}
                onReturn={() => setUploadOpen(true)}
                onSwitchSlot={ws.switchSlot}
            />

            {ws.error && (
                <div className="editor-notice">
                    <Callout tone="danger" title={uiText("操作没有完成")} onDismiss={ws.dismissError}>
                        {updateDownloadFailureText(cleanError(ws.error))}
                                        {isUpdateDownloadFailure(ws.error)&&<UpdateDownloadHelp bridged={ws.bridged}/>}
                    </Callout>
                </div>
            )}

            <div className="editor-layout">
                <Sidebar
                    key={opened.path}
                    groups={opened.groups}
                    sections={opened.sections}
                    pendingSections={opened.pendingSections}
                    activeId={sectionId}
                    gameLabel={gameLabel}
                    onSelect={ws.selectSection}
                />
                <main className="editor-main">
                    <ViewHeader
                        title={sectionTitle}
                        en={activeSection?.en}
                        icon={activeSection?.icon}
                        groupLabel={activeGroup?.zh}
                        subtitle={progressLine}
                        tools={view?.tools || []}
                        onTool={(tool) => void ws.runAction(tool, sectionTitle)}
                    />
                    <div className="main-scroll" aria-busy={ws.viewLoading || undefined}>
                        <div className="main-scroll-inner">
                            {view && (
                                <FilterBar
                                    view={view}
                                    q={ws.q}
                                    qInput={ws.qInput}
                                    category={ws.category}
                                    loading={ws.viewLoading}
                                    onQInputChange={ws.setQInput}
                                    onSearch={ws.applySearch}
                                    onClearSearch={ws.clearSearch}
                                    onPickCategory={ws.pickCategory}
                                    onRefresh={() => void ws.reload()}
                                />
                            )}
                            <ViewContent
                                view={view}
                                sectionId={sectionId}
                                loading={ws.viewLoading}
                                error={ws.error}
                                q={ws.q}
                                category={ws.category}
                                offset={ws.offset}
                                onAction={(action, title, subtitle) => void ws.runAction(action, title, subtitle)}
                                onApplyMetric={ws.applyMetric}
                                onResetFilters={ws.resetFilters}
                                onRetry={() => void ws.reload()}
                                onPage={ws.goToPage}
                            />
                        </div>
                    </div>
                </main>
                <EditorInspector
                    module={module}
                    gameLabel={gameLabel}
                    opened={opened}
                    slots={opened.slots}
                    activeSlot={activeSlot}
                    slot={slot}
                    modifiedSlots={effectiveModifiedSlots}
                    undoCount={ws.undoCount}
                    redoCount={ws.redoCount}
                    drafts={ws.drafts}
                    exporting={ws.exporting}
                    sectionTitle={sectionTitle}
                    onSwitchSlot={ws.switchSlot}
                    onSelectSection={ws.selectSection}
                    onRemoveDraft={ws.removeDraft}
                    onExport={() => void ws.exportSave()}
                    onOpenSave={onOpenAnother}
                    onBackToWorkspace={onBackToWorkspace}
                />
            </div>

            <UploadDialog
                open={uploadOpen && Boolean(opened)}
                packPath={opened?.path || ''}
                onClose={() => setUploadOpen(false)}
                onNotice={ws.notify}
            />
        </div>
    );
}

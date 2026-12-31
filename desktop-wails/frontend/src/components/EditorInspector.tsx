import {uiText} from '../i18n';
import {shortcutKey, shiftKey} from '../lib/platform';
import {Select} from './Select';
import type {OpenResult, SlotDef} from '../types';
import type {PendingEdit} from '../hooks/useSaveWorkspace';
import type {ModuleDef} from '../game-modules';
import {prettySize} from '../lib/format';
import {slotDisplayNameForModule, slotLabelForModule, slotProgressText, slotRawName} from '../lib/slots';
import {Icon} from './Icon';

export function EditorInspector({
    module,
    gameLabel,
    opened,
    slots,
    activeSlot,
    slot,
    modifiedSlots,
    undoCount,
    redoCount,
    drafts,
    exporting,
    sectionTitle,
    onSwitchSlot,
    onSelectSection,
    onRemoveDraft,
    onExport,
    onOpenSave,
    onBackToWorkspace,
}: {
    module: ModuleDef;
    gameLabel: string;
    opened: OpenResult;
    slots: SlotDef[];
    activeSlot?: SlotDef;
    slot: string;
    modifiedSlots: Record<string, boolean>;
    undoCount: number;
    redoCount: number;
    drafts: PendingEdit[];
    exporting: boolean;
    sectionTitle: string;
    onSwitchSlot: (file: string) => void;
    onSelectSection: (id: string) => void;
    onRemoveDraft: (id: number) => void;
    onExport: () => void;
    onOpenSave: () => void;
    onBackToWorkspace: () => void;
}) {
    const dirtySlots = Object.entries(modifiedSlots).filter(([, dirty]) => dirty);
    return (
        <aside className="inspector" aria-label={uiText("存档检查器")}>
            <div className="inspector-scroll">
                <section className="inspector-block">
                    <div className="inspector-label">{uiText("当前存档")}</div>
                    <h2 className="inspector-save-title">
                        {slotDisplayNameForModule(module, activeSlot || slot) || activeSlot?.saveTitle || activeSlot?.name || activeSlot?.file || opened.name}
                    </h2>
                    <p className="inspector-path" title={opened.path}>{opened.path}</p>
                    <div className="inspector-meta-row">
                        <span>{slots.length} {uiText("个存档槽")}</span>
                        <span>{opened.sections.length} {uiText("个分类")}</span>
                        <span>{sectionTitle}</span>
                    </div>
                    <label className="inspector-field">
                        <span>{uiText("切换存档槽")}</span>
                        <Select className="form-select" label={uiText("切换存档槽")} value={slot}
                            disabled={slots.length <= 1} onChange={onSwitchSlot} search="搜索存档槽或文件名"
                            options={slots.map((item, index) => {
                                const label = slotDisplayNameForModule(module, item) || item.file;
                                const raw = slotRawName(item);
                                return {
                                    value: item.file, label, number: index + 1,
                                    detail: [raw && raw !== label ? raw : '', slotProgressText(item.progress)].filter(Boolean).join(' · '),
                                };
                            })}/>
                    </label>
                    {activeSlot && (
                        <div className="inspector-file-line">
                            <Icon name="file" size={14}/>
                            <span>{slotRawName(activeSlot) || activeSlot.inner || activeSlot.name || activeSlot.file}</span>
                            {typeof activeSlot.size === 'number' && <em>{prettySize(activeSlot.size)}</em>}
                        </div>
                    )}
                </section>

                <section className="inspector-block">
                    <div className="inspector-label-row">
                        <span>{uiText("待保存修改")}</span>
                        <span className={`studio-pill ${drafts.length > 0 ? 'is-blue' : ''}`}>{drafts.length}</span>
                    </div>
                    {drafts.length === 0 ? (
                        <p className="inspector-hint">{uiText("当前没有待保存修改。字段编辑会先进入这里。")}</p>
                    ) : (
                        <>
                            <div className="pending-list">
                                {drafts.map((draft) => (
                                    <div className="pending-row" key={draft.id}>
                                        <span>
                                            <strong>{draft.context}</strong>
                                            <small>{draft.detail}</small>
                                        </span>
                                        <button
                                            type="button"
                                            aria-label={`${uiText("移除待保存修改 ")}${draft.detail}`}
                                            title={uiText("移除此条待保存修改")}
                                            onClick={() => onRemoveDraft(draft.id)}
                                        >
                                            <Icon name="x" size={13}/>
                                        </button>
                                    </div>
                                ))}
                            </div>
                            <p className="inspector-note">
                                <Icon name="info" size={14}/>
                                {uiText("修改会先进入草稿，保存全部后统一提交。")}</p>
                        </>
                    )}
                </section>

                <section className="inspector-block">
                    <div className="inspector-label">{uiText("本次会话")}</div>
                    <div className="inspector-stat-grid">
                        <div>
                            <strong>{undoCount}</strong>
                            <span>{uiText("可撤销步骤")}</span>
                        </div>
                        <div>
                            <strong>{redoCount}</strong>
                            <span>{uiText("可重做步骤")}</span>
                        </div>
                    </div>
                    {dirtySlots.length > 0 ? (
                        <div className="inspector-dirty-list">
                            {dirtySlots.map(([file]) => {
                                const item = slots.find((entry) => entry.file === file);
                                return (
                                    <span className="studio-pill is-blue" key={file}>
                                        {item ? slotDisplayNameForModule(module, item) : slotLabelForModule(module, file)}
                                    </span>
                                );
                            })}
                        </div>
                    ) : (
                        <p className="inspector-hint">{uiText("当前会话还没有修改。选择分类并执行编辑操作。")}</p>
                    )}
                    <p className="inspector-note">
                        <Icon name="shield" size={14}/>
                        {uiText("修改保存在当前会话的内存工作副本中，导出时写入文件。")}</p>
                </section>

                <section className="inspector-block">
                    <div className="inspector-label">{uiText("快捷操作")}</div>
                    <div className="inspector-actions">
                        <button type="button" onClick={onBackToWorkspace}>
                            <span><Icon name="gamepad" size={16}/> {uiText("返回")} {gameLabel} {uiText("工作区")}</span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button type="button" onClick={() => onSelectSection('sfo')}>
                            <span><Icon name="file" size={16}/> {uiText("存档详情与 SFO")}</span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button type="button" disabled={exporting} onClick={onExport}>
                            <span><Icon name="download" size={16}/> {exporting ? uiText("导出中…") : uiText("导出当前槽位")}</span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                        <button type="button" onClick={onOpenSave}>
                            <span><Icon name="folder-open" size={16}/> {uiText("打开其他存档")}</span>
                            <Icon name="chevron-right" size={14}/>
                        </button>
                    </div>
                </section>

                <section className="inspector-block">
                    <div className="inspector-label">{uiText("快捷键")}</div>
                    <dl className="inspector-shortcuts">
                        <div><dt>{uiText("打开存档")}</dt><dd><kbd>{shortcutKey}</kbd><kbd>O</kbd></dd></div>
                        <div><dt>{uiText("撤销上一次修改")}</dt><dd><kbd>{shortcutKey}</kbd><kbd>Z</kbd></dd></div>
                        <div><dt>{uiText("重做")}</dt><dd><kbd>{shortcutKey}</kbd><kbd>{shiftKey}</kbd><kbd>Z</kbd></dd></div>
                        <div><dt>{uiText("筛选分类")}</dt><dd><kbd>{shortcutKey}</kbd><kbd>K</kbd></dd></div>
                    </dl>
                </section>
            </div>
        </aside>
    );
}

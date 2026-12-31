import {uiText} from '../i18n';
import {useEffect, useRef, useState} from 'react';
import type {SlotDef} from '../types';
import type {ModuleDef} from '../game-modules';
import {prettySize} from '../lib/format';
import {slotDisplayNameForModule, slotDisplayWithRaw, slotProgressText, slotRawName} from '../lib/slots';
import {Icon} from './Icon';

export function EditorDocBar({
    module,
    gameLabel,
    slots,
    activeSlot,
    slot,
    modifiedSlots,
    undoCount,
    undoing,
    redoCount,
    redoing,
    pendingCount,
    draftRedoCount,
    savingAll,
    exporting,
    exportName,
    showReturn,
    onBack,
    onUndo,
    onRedo,
    onSaveAll,
    onExport,
    onReturn,
    onSwitchSlot,
}: {
    module: ModuleDef;
    gameLabel: string;
    slots: SlotDef[];
    activeSlot?: SlotDef;
    slot: string;
    modifiedSlots: Record<string, boolean>;
    undoCount: number;
    undoing: boolean;
    redoCount: number;
    redoing: boolean;
    pendingCount: number;
    draftRedoCount: number;
    savingAll: boolean;
    exporting: boolean;
    exportName: string;
    showReturn?: boolean;
    onBack: () => void;
    onUndo: () => void;
    onRedo: () => void;
    onSaveAll: () => void;
    onExport: () => void;
    onReturn?: () => void;
    onSwitchSlot: (file: string) => void;
}) {
    const [menuOpen, setMenuOpen] = useState(false);
    const switcherRef = useRef<HTMLDivElement>(null);
    const multiSlot = slots.length > 1;
    const dirty = Boolean(activeSlot && modifiedSlots[activeSlot.file]);
    const activeName = slotDisplayNameForModule(module, activeSlot || slot) || activeSlot?.saveTitle || uiText('未选择槽位');

    useEffect(() => {
        setMenuOpen(false);
    }, [slot]);

    useEffect(() => {
        if (!menuOpen) return;
        const onPointerDown = (event: PointerEvent) => {
            if (!switcherRef.current?.contains(event.target as Node)) setMenuOpen(false);
        };
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') setMenuOpen(false);
        };
        document.addEventListener('pointerdown', onPointerDown);
        document.addEventListener('keydown', onKeyDown);
        return () => {
            document.removeEventListener('pointerdown', onPointerDown);
            document.removeEventListener('keydown', onKeyDown);
        };
    }, [menuOpen]);

    return (
        <div className="docbar">
            <div className="docbar-start">
                <button
                    type="button"
                    className="docbar-back"
                    title={`${uiText("返回 ")}${gameLabel}${uiText(" 工作区")}`}
                    aria-label={`${uiText("返回 ")}${gameLabel}${uiText(" 工作区")}`}
                    onClick={onBack}
                >
                    <Icon name="arrow-left" size={17}/>
                </button>
                <span className="game-pill">{gameLabel}</span>
                <div className="docbar-title">
                    <strong>{activeName}</strong>
                    <span>
                        {[slotProgressText(activeSlot?.progress), slots.length ? `${slots.length}${uiText(" 个存档槽")}` : '', dirty ? uiText("已修改") : uiText("未修改")]
                            .filter(Boolean)
                            .join(' · ')}
                    </span>
                </div>

                <div className="slot-switch" ref={switcherRef}>
                    <button
                        type="button"
                        className={`slot-chip ${dirty ? 'is-dirty' : ''}`}
                        disabled={!multiSlot}
                        title={activeSlot
                            ? [
                                slotDisplayWithRaw(module, activeSlot),
                                slotProgressText(activeSlot.progress),
                                dirty ? uiText("已修改") : uiText("未修改"),
                                multiSlot ? uiText("点击切换存档槽") : '',
                            ].filter(Boolean).join(' · ')
                            : uiText("当前存档槽")}
                        aria-haspopup={multiSlot ? 'menu' : undefined}
                        aria-expanded={multiSlot ? menuOpen : undefined}
                        onClick={() => multiSlot && setMenuOpen((open) => !open)}
                    >
                        <Icon name="file" size={14}/>
                        <span>{slotDisplayNameForModule(module, activeSlot || slot) || activeName}</span>
                        {multiSlot && (
                            <Icon
                                name="chevron-down"
                                size={13}
                                className={`slot-caret ${menuOpen ? 'is-open' : ''}`}
                            />
                        )}
                    </button>

                    {menuOpen && multiSlot && (
                        <div className="slot-menu" role="menu" aria-label={uiText("切换存档槽")}>
                            <div className="slot-menu-head">
                                <span>{uiText("切换存档槽")}</span>
                                <span className="badge muted">{slots.length}</span>
                            </div>
                            <div className="slot-menu-list">
                                {slots.map((item) => {
                                    const active = item.file === slot;
                                    const itemDirty = Boolean(modifiedSlots[item.file]);
                                    const label = slotDisplayNameForModule(module, item) || item.file;
                                    const raw = slotRawName(item);
                                    const metaLine = [
                                        raw && raw !== label ? raw : '',
                                        slotProgressText(item.progress),
                                        typeof item.size === 'number' ? prettySize(item.size) : '',
                                        itemDirty ? uiText("已修改") : '',
                                    ].filter(Boolean).join(' · ');
                                    return (
                                        <button
                                            type="button"
                                            key={item.file}
                                            role="menuitemradio"
                                            aria-checked={active}
                                            className={`slot-menu-item ${active ? 'is-active' : ''}`}
                                            onClick={() => {
                                                setMenuOpen(false);
                                                onSwitchSlot(item.file);
                                            }}
                                        >
                                            <span className="slot-menu-copy">
                                                <span className="slot-menu-title">{label}</span>
                                                {metaLine && <span className="slot-menu-sub">{metaLine}</span>}
                                            </span>
                                            {active && <Icon name="check" size={16}/>}
                                        </button>
                                    );
                                })}
                            </div>
                            <div className="slot-menu-foot">
                                {uiText("修改只作用于当前导出文件，不会自动覆盖原存档。")}</div>
                        </div>
                    )}
                </div>
            </div>

            <div className="docbar-actions">
                <button
                    type="button"
                    className="docbar-icon-btn"
                    onClick={onUndo}
                    disabled={undoing || (pendingCount <= 0 && undoCount <= 0)}
                    title={pendingCount > 0
                        ? `${uiText("撤销最后一条待保存修改（还有 ")}${pendingCount}${uiText(" 条待保存）")}`
                        : undoCount > 0
                            ? `${uiText("撤销上一次修改（Ctrl+Z，还剩 ")}${undoCount}${uiText(" 步）")}`
                            : uiText("没有可撤销的修改")}
                    aria-label={uiText("撤销")}
                >
                    <Icon name="undo" size={17}/>
                </button>
                <button
                    type="button"
                    className="docbar-icon-btn"
                    onClick={onRedo}
                    disabled={redoing || (draftRedoCount <= 0 && redoCount <= 0)}
                    title={draftRedoCount > 0
                        ? `${uiText("重做上一条草稿撤销（还有 ")}${draftRedoCount}${uiText(" 条）")}`
                        : redoCount > 0
                            ? `${uiText("重做上一次撤销（Ctrl+Shift+Z，还剩 ")}${redoCount}${uiText(" 步）")}`
                            : uiText("没有可重做的修改")}
                    aria-label={uiText("重做")}
                >
                    <Icon name="redo" size={17}/>
                </button>
                <span className="docbar-divider"/>
                <button
                    type="button"
                    className="btn"
                    onClick={onExport}
                    disabled={exporting || pendingCount > 0}
                    title={pendingCount > 0
                        ? uiText("还有待保存修改，请先保存全部")
                        : `${uiText("导出当前槽位文件 ")}${exportName}${uiText("（保持原文件名与格式）")}`}
                >
                    <Icon name="download" size={15}/>
                    {exporting ? uiText("导出中…") : uiText("导出")}
                </button>
                <button
                    type="button"
                    className="btn primary"
                    onClick={onSaveAll}
                    disabled={savingAll || pendingCount <= 0}
                    title={pendingCount > 0 ? uiText("提交全部待保存修改") : uiText("没有待保存修改")}
                >
                    <Icon name="save" size={15}/>
                    {savingAll ? uiText("保存中…") : `${uiText("保存全部 (")}${pendingCount})`}
                </button>
                {showReturn && (
                    <button
                        type="button"
                        className="btn"
                        onClick={onReturn}
                        disabled={savingAll || pendingCount > 0}
                        title={pendingCount > 0
                            ? uiText("还有待保存修改，请先保存全部后再传回 PS5")
                            : uiText("重新加密修改的镜像并传回这台 PS5")}
                    >
                        <Icon name="upload" size={15}/>
                        {uiText("传回 PS5")}</button>
                )}
                <button
                    type="button"
                    className="docbar-icon-btn"
                    disabled
                    title={uiText("更多操作（后续接入）")}
                    aria-label={uiText("更多操作")}
                >
                    <Icon name="more-horizontal" size={18}/>
                </button>
            </div>
        </div>
    );
}

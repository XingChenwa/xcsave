import {uiText} from '../i18n';
import {useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import type {
    ActionDef,
    AppMeta,
    ConditionMetric,
    DialogState,
    OpenResult,
    ToastState,
    ViewDef,
} from '../types';
import {cleanError, fmtNum, isCancelled, prettySize, tx} from '../lib/format';
import {initialValues, buildOperation, describeAction} from '../lib/operation';

type ViewRequest = {
    q?: string;
    category?: string;
    offset?: number;
    extra?: Record<string, string>;
};

export type PendingEdit = {
    id: number;
    slot: string;
    sectionId: string;
    context: string;
    detail: string;
    op: Record<string, any>;
};

/**
 * The whole save-editing workflow lives here: bridge handshake, opening a save,
 * navigation, filtering, mutations, undo, export and dialogs. UI components stay
 * presentational and the async request ordering is guarded in one place.
 */
export function useSaveWorkspace() {
    const [meta, setMeta] = useState<AppMeta | null>(null);
    const [bridged, setBridged] = useState(false);
    const [bridgeChecked, setBridgeChecked] = useState(false);

    const [opened, setOpened] = useState<OpenResult | null>(null);
    const [slot, setSlot] = useState('');
    const [sectionId, setSectionId] = useState('home');
    const [sectionParams, setSectionParams] = useState<Record<string, string>>({});

    const [view, setView] = useState<ViewDef | null>(null);
    const [viewLoading, setViewLoading] = useState(false);
    const [error, setError] = useState('');

    const [toast, setToast] = useState<ToastState>(null);
    const [busyOpen, setBusyOpen] = useState(false);
    const [exporting, setExporting] = useState(false);
    const [undoing, setUndoing] = useState(false);
    const [redoing, setRedoing] = useState(false);
    const [savingAll, setSavingAll] = useState(false);
    const [undoCounts, setUndoCounts] = useState<Record<string, number>>({});
    const [redoCounts, setRedoCounts] = useState<Record<string, number>>({});
    const [modifiedSlots, setModifiedSlots] = useState<Record<string, boolean>>({});
    const [drafts, setDrafts] = useState<PendingEdit[]>([]);
    const [draftRedo, setDraftRedo] = useState<PendingEdit[]>([]);

    const [q, setQ] = useState('');
    const [qInput, setQInput] = useState('');
    const [category, setCategory] = useState('');
    const [offset, setOffset] = useState(0);

    const [dialog, setDialog] = useState<DialogState>(null);

    const requestSeq = useRef(0);
    const toastSeq = useRef(0);
    const draftSeq = useRef(0);

    const notify = useCallback((kind: 'ok' | 'error', text: string) => {
        toastSeq.current += 1;
        setToast({id: toastSeq.current, kind, text});
    }, []);

    /* ---------- bootstrap ---------- */

    useEffect(() => {
        let cancelled = false;
        (async () => {
            try {
                const info = await backend.appInfo();
                if (cancelled) return;
                setMeta(info);
                setBridged(true);
            } catch {
                if (!cancelled) setBridged(false);
            } finally {
                if (!cancelled) setBridgeChecked(true);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, []);

    useEffect(() => {
        if (!toast) return;
        const timer = window.setTimeout(() => setToast(null), toast.kind === 'error' ? 6000 : 4200);
        return () => window.clearTimeout(timer);
    }, [toast]);

    /* ---------- view loading ---------- */

    const loadView = useCallback(async (section: string, slotFile: string, params: ViewRequest, clear = false) => {
        const seq = ++requestSeq.current;
        if (clear) setView(null);
        setViewLoading(true);
        try {
            const query: Record<string, string> = {};
            if (params.q) query.q = params.q;
            if (params.category) query.category = params.category;
            if (params.offset) query.offset = String(params.offset);
            if (params.extra) {
                for (const [key, value] of Object.entries(params.extra)) query[key] = value;
            }
            const result = await backend.view(slotFile, section, query);
            if (seq !== requestSeq.current) return;
            setView(result || {});
            setError('');
        } catch (cause) {
            if (seq !== requestSeq.current) return;
            setView(null);
            setError(cleanError(cause));
        } finally {
            if (seq === requestSeq.current) setViewLoading(false);
        }
    }, []);

    const addDraft = useCallback((op: Record<string, any>, context: string, detail: string) => {
        draftSeq.current += 1;
        const draft: PendingEdit = {
            id: draftSeq.current,
            slot: String(op.slot || slot),
            sectionId,
            context: context || uiText('当前条目'),
            detail: detail || tx(op.action, uiText("修改")),
            op,
        };
        setDrafts((prev) => [...prev, draft]);
        setDraftRedo([]);
        notify('ok', uiText("已加入待保存修改"));
    }, [notify, sectionId, slot]);

    /* ---------- open / navigation ---------- */

    const adoptOpened = useCallback(async (result: OpenResult) => {
        const firstSlot = result.slots[0]?.file || '';
        requestSeq.current += 1;
        setOpened(result);
        setSlot(firstSlot);
        setSectionId('home');
        setSectionParams({});
        setQ('');
        setQInput('');
        setCategory('');
        setOffset(0);
        setUndoCounts({});
        setRedoCounts({});
        setModifiedSlots({});
        setDrafts([]);
        setDraftRedo([]);
        setDialog(null);
        setError('');
        await loadView('home', firstSlot, {}, true);
        return result;
    }, [loadView]);

    const open = useCallback(async (): Promise<OpenResult | null> => {
        if (drafts.length > 0) {
            notify('error', uiText("还有待保存修改，请先保存全部或撤销后再打开其他存档"));
            return null;
        }
        if (!bridged || busyOpen) return null;
        setBusyOpen(true);
        try {
            const result = await backend.openSave();
            return await adoptOpened(result);
        } catch (cause) {
            const message = cleanError(cause);
            if (!isCancelled(message)) setError(message);
            return null;
        } finally {
            setBusyOpen(false);
        }
    }, [adoptOpened, bridged, busyOpen, drafts.length, notify]);

    const openByPath = useCallback(async (path: string): Promise<OpenResult | null> => {
        if (drafts.length > 0) {
            notify('error', uiText("还有待保存修改，请先保存全部或撤销后再打开其他存档"));
            return null;
        }
        if (!bridged || busyOpen) return null;
        setBusyOpen(true);
        try {
            const result = await backend.openPath(path);
            return await adoptOpened(result);
        } catch (cause) {
            const message = cleanError(cause);
            if (!isCancelled(message)) setError(message);
            return null;
        } finally {
            setBusyOpen(false);
        }
    }, [adoptOpened, bridged, busyOpen, drafts.length, notify]);

    const selectSection = useCallback(
        (id: string) => {
            setSectionId(id);
            setSectionParams({});
            setQ('');
            setQInput('');
            setCategory('');
            setOffset(0);
            setError('');
            void loadView(id, slot, {}, true);
        },
        [loadView, slot],
    );

    const switchSlot = useCallback(
        (file: string) => {
            if (file === slot) return;
            setSlot(file);
            setOffset(0);
            setError('');
            void loadView(sectionId, file, {q, category, extra: sectionParams}, true);
        },
        [category, loadView, q, sectionId, sectionParams, slot],
    );

    const reload = useCallback(
        async (overrideOffset?: number) => {
            await loadView(sectionId, slot, {q, category, offset: overrideOffset ?? offset, extra: sectionParams});
        },
        [category, loadView, offset, q, sectionId, sectionParams, slot],
    );

    const goToPage = useCallback(
        (next: number) => {
            const nextOffset = Math.max(0, next);
            setOffset(nextOffset);
            void loadView(sectionId, slot, {q, category, offset: nextOffset, extra: sectionParams});
        },
        [category, loadView, q, sectionId, sectionParams, slot],
    );

    /* ---------- filters ---------- */

    const applySearch = useCallback(() => {
        const next = qInput.trim();
        setQ(next);
        setQInput(next);
        setOffset(0);
        void loadView(sectionId, slot, {q: next, category, offset: 0, extra: sectionParams});
    }, [category, loadView, qInput, sectionId, sectionParams, slot]);

    const clearSearch = useCallback(() => {
        setQ('');
        setQInput('');
        setOffset(0);
        void loadView(sectionId, slot, {category, extra: sectionParams});
    }, [category, loadView, sectionId, sectionParams, slot]);

    const pickCategory = useCallback(
        (next: string) => {
            const value = next !== '' && next === category ? '' : next;
            setCategory(value);
            setOffset(0);
            void loadView(sectionId, slot, {q, category: value, offset: 0, extra: sectionParams});
        },
        [category, loadView, q, sectionId, sectionParams, slot],
    );

    const resetFilters = useCallback(() => {
        setQ('');
        setQInput('');
        setCategory('');
        setOffset(0);
        setError('');
        void loadView(sectionId, slot, {extra: sectionParams}, true);
    }, [loadView, sectionId, sectionParams, slot]);

    /* ---------- mutations ---------- */

    const runAction = useCallback(
        async (action: ActionDef, title: string, subtitle?: string) => {
            if (action.go) {
                const extra: Record<string, string> = {};
                for (const [key, value] of Object.entries(action.body || {})) extra[key] = String(value);
                setSectionId(action.go);
                setSectionParams(extra);
                setQ('');
                setQInput('');
                setCategory('');
                setOffset(0);
                setError('');
                await loadView(action.go, slot, {extra}, true);
                return;
            }

            const fields = action.fields || [];
            if (fields.length > 0) {
                setDialog({action, title, subtitle, values: initialValues(fields)});
                return;
            }

            addDraft(
                {...(action.body || {}), slot, action: action.action},
                title,
                tx(action.label, uiText("修改")),
            );
        },
        [addDraft, loadView, slot],
    );

    const closeDialog = useCallback(() => {
        setDialog((current) => (current?.busy ? current : null));
    }, []);

    const updateDialogValue = useCallback((key: string, value: string) => {
        setDialog((prev) =>
            prev ? {...prev, values: {...prev.values, [key]: value}, error: undefined} : prev,
        );
    }, []);

    const submitDialog = useCallback(async () => {
        if (!dialog || dialog.busy) return;
        const {op, error: buildError} = buildOperation(slot, dialog.action, dialog.values);
        if (!op) {
            setDialog({...dialog, error: buildError || uiText('输入无效')});
            return;
        }
        const detail = describeAction(dialog.action, dialog.values) || tx(dialog.action.label, uiText("修改"));
        const context = [dialog.title, dialog.subtitle].filter(Boolean).join(' · ');
        addDraft(op, context || uiText('当前条目'), detail);
        setDialog(null);
    }, [addDraft, dialog, slot]);

    const applyMetric = useCallback(
        async (metric: ConditionMetric, value: number): Promise<boolean> => {
            if (!metric.character || !metric.key) return false;
            addDraft(
                {
                    slot,
                    action: 'condition',
                    name: metric.character,
                    key: metric.key,
                    value,
                },
                metric.character,
                `${metric.key} ${fmtNum(metric.value)} → ${fmtNum(value)}`,
            );
            return true;
        },
        [addDraft, slot],
    );

    const undoLast = useCallback(async () => {
        if (undoing) return;
        if (drafts.length > 0) {
            const draft = drafts[drafts.length - 1];
            setUndoing(true);
            try {
                setDrafts((prev) => prev.slice(0, -1));
                setDraftRedo((prev) => [...prev, draft]);
                notify('ok', `${uiText("已撤销待保存修改：")}${draft.detail}`);
                await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
            } finally {
                setUndoing(false);
            }
            return;
        }
        const depth = undoCounts[slot] || 0;
        if (!slot || depth <= 0) return;
        setUndoing(true);
        try {
            const result = await backend.undo(slot);
            if (result?.reverted === false) {
                setUndoCounts((prev) => ({...prev, [slot]: 0}));
                setModifiedSlots((prev) => ({...prev, [slot]: false}));
                notify('error', uiText("没有可撤销的修改"));
            } else {
                const nextDepth = Math.max(0, depth - 1);
                setUndoCounts((prev) => ({...prev, [slot]: nextDepth}));
                setRedoCounts((prev) => ({...prev, [slot]: (prev[slot] || 0) + 1}));
                if (nextDepth === 0) setModifiedSlots((prev) => ({...prev, [slot]: false}));
                notify('ok', uiText("已撤销上一次修改"));
            }
            await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
        } catch (cause) {
            notify('error', cleanError(cause));
        } finally {
            setUndoing(false);
        }
    }, [
        category,
        loadView,
        notify,
        offset,
        q,
        sectionId,
        sectionParams,
        slot,
        undoCounts,
        undoing,
        drafts,
    ]);

    const redoLast = useCallback(async () => {
        if (redoing) return;
        if (draftRedo.length > 0) {
            const draft = draftRedo[draftRedo.length - 1];
            setRedoing(true);
            try {
                setDraftRedo((prev) => prev.slice(0, -1));
                setDrafts((prev) => [...prev, draft]);
                notify('ok', `${uiText("已重做待保存修改：")}${draft.detail}`);
                await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
            } finally {
                setRedoing(false);
            }
            return;
        }
        const depth = redoCounts[slot] || 0;
        if (!slot || depth <= 0) return;
        setRedoing(true);
        try {
            const result = await backend.redo(slot);
            if (result?.redone === false) {
                setRedoCounts((prev) => ({...prev, [slot]: 0}));
                notify('error', uiText("没有可重做的修改"));
            } else {
                setRedoCounts((prev) => ({...prev, [slot]: Math.max(0, depth - 1)}));
                setUndoCounts((prev) => ({...prev, [slot]: (prev[slot] || 0) + 1}));
                setModifiedSlots((prev) => ({...prev, [slot]: true}));
                notify('ok', uiText("已重做上一次撤销"));
            }
            await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
        } catch (cause) {
            notify('error', cleanError(cause));
        } finally {
            setRedoing(false);
        }
    }, [
        category,
        loadView,
        notify,
        offset,
        q,
        redoCounts,
        redoing,
        sectionId,
        sectionParams,
        slot,
        draftRedo,
    ]);

    const removeDraft = useCallback((id: number) => {
        setDrafts((prev) => prev.filter((draft) => draft.id !== id));
    }, []);

    const saveAll = useCallback(async () => {
        if (savingAll || drafts.length === 0) return;
        setSavingAll(true);
        const groups = new Map<string, PendingEdit[]>();
        for (const draft of drafts) {
            const items = groups.get(draft.slot) || [];
            items.push(draft);
            groups.set(draft.slot, items);
        }
        const applied: string[] = [];
        try {
            for (const [slotFile, items] of groups) {
                await backend.apply(slotFile, items.map((item) => item.op));
                applied.push(slotFile);
            }
            setDrafts([]);
            setDraftRedo([]);
            setUndoCounts((prev) => {
                const next = {...prev};
                for (const slotFile of applied) next[slotFile] = (next[slotFile] || 0) + 1;
                return next;
            });
            setRedoCounts((prev) => {
                const next = {...prev};
                for (const slotFile of applied) next[slotFile] = 0;
                return next;
            });
            setModifiedSlots((prev) => {
                const next = {...prev};
                for (const slotFile of applied) next[slotFile] = true;
                return next;
            });
            setError('');
            notify('ok', `${uiText("已保存全部修改（")}${drafts.length}${uiText(" 项）")}`);
            await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
        } catch (cause) {
            let rollbackError = '';
            for (const slotFile of [...applied].reverse()) {
                try {
                    await backend.undo(slotFile);
                } catch (rollback) {
                    rollbackError = cleanError(rollback);
                }
            }
            await loadView(sectionId, slot, {q, category, offset, extra: sectionParams});
            notify(
                'error',
                rollbackError
                    ? `${uiText("保存失败，且部分槽位回退失败：")}${cleanError(cause)} / ${rollbackError}`
                    : `${uiText("保存失败，已回退本次已应用的槽位：")}${cleanError(cause)}`,
            );
        } finally {
            setSavingAll(false);
        }
    }, [category, drafts, loadView, notify, offset, q, savingAll, sectionId, sectionParams, slot]);

    const exportSave = useCallback(async () => {
        if (!slot) return;
        if (drafts.length > 0) {
            notify('error', uiText("还有待保存修改，请先点击「保存全部」"));
            return;
        }
        setExporting(true);
        try {
            const result = await backend.exportSave(slot);
            notify('ok', `${uiText("已导出：")}${result.path}（${prettySize(result.bytes)}）`);
        } catch (cause) {
            const message = cleanError(cause);
            if (!isCancelled(message)) notify('error', `${uiText("导出失败：")}${message}`);
        } finally {
            setExporting(false);
        }
    }, [drafts.length, notify, slot]);

    return {
        meta,
        bridged,
        bridgeChecked,
        opened,
        slot,
        sectionId,
        view,
        viewLoading,
        error,
        toast,
        busyOpen,
        exporting,
        undoing,
        redoing,
        undoCount: undoCounts[slot] || 0,
        redoCount: redoCounts[slot] || 0,
        drafts,
        pendingCount: drafts.length,
        draftRedoCount: draftRedo.length,
        savingAll,
        modifiedSlots,
        q,
        qInput,
        category,
        offset,
        dialog,
        setQInput,
        open,
        openByPath,
        selectSection,
        switchSlot,
        reload,
        goToPage,
        applySearch,
        clearSearch,
        pickCategory,
        resetFilters,
        runAction,
        closeDialog,
        updateDialogValue,
        submitDialog,
        applyMetric,
        undoLast,
        redoLast,
        removeDraft,
        saveAll,
        exportSave,
        notify,
        dismissError: () => setError(''),
        dismissToast: () => setToast(null),
    };
}

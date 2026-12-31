import {uiText} from '../../i18n';
import {editingText, hasShortcutModifier, isMac, shortcutKey} from '../../lib/platform';
import {Select} from '../../components/Select';
import {confirmAction} from '../../lib/desktopDialogs';
import {useEffect, useMemo, useRef, useState} from 'react';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {Sidebar} from '../../components/Sidebar';
import {UploadDialog} from '../../components/UploadDialog';
import {ViewHeader} from '../../components/ViewHeader';
import {cleanError} from '../../lib/format';
import {problem, syncTargets, shown, activeField, dependentDraft} from './fields';
import {SectionTree, fieldText} from './SectionTree';
import {ModuleFormFields} from './ModuleFormFields';
import type {EditorCategory, ModuleFormDocument, ModuleFormValue, ModuleUIPresentation} from './types';
import './standard-editor.css';

type Values = Record<string, ModuleFormValue>;
type Props = {
    presentation: ModuleUIPresentation;
    document: ModuleFormDocument;
    values: Values;
    baseline: Values;
    saving: boolean;
    message: string;
    error: string;
    onChange: (next: Values) => void;
    onSimple?: () => void;
    onSave: () => Promise<void>;
};
const slotOf = (category: EditorCategory) => category.slot || uiText('默认存档');
export default function StandardEditor({
    presentation,
    document,
    values,
    baseline,
    saving,
    message,
    error,
    onSave,
    onSimple,
    onChange,
}: Props) {
    const categories = document.categories || [];
    const [selected, setSelected] = useState('');
    const [mobilePanel, setMobilePanel] = useState('');
    const scroll = useRef<HTMLDivElement>(null);
    const searchBox = useRef<HTMLInputElement>(null);
    const siblings = useMemo(() => syncTargets(categories), [categories]);
    const changes = useMemo(() => categories.flatMap((category) =>
        category.fields
            .filter((field) => values[field.id] !== baseline[field.id])
            .map((field) => ({field, category})),
    ), [categories, values, baseline]);
    const invalid = useMemo(() => categories.flatMap((category) =>
        category.fields
            .filter((field) => activeField(field, values) && problem(field, values[field.id]))
            .map((field) => ({field, category})),
    ), [categories, values]);
    const [page, setPage] = useState(0);
    const size = 64;
    const [section, filterSection] = useState('');
    const [changedOnly, setChangedOnly] = useState(false);
    const [search, setSearch] = useState('');
    const [past, setPast] = useState<Values[]>([]);
    const [future, setFuture] = useState<Values[]>([]);
    const [notice, setNotice] = useState('');
    const [busy, setBusy] = useState(false);
    const [upload, setUpload] = useState('');
    const actionRequest=useRef<AbortController|null>(null);
    useEffect(() => {
        actionRequest.current?.abort();
        setPast([]);
        setFuture([]);
        setChangedOnly(false);
        setPage(0);
        setNotice('');
    }, [document]);
    useEffect(()=>()=>actionRequest.current?.abort(),[]);
    const active = categories.find((item) => item.id === selected) || categories[0];
    if (!active) return <p role="alert">{uiText("模块没有提供分类。")}</p>;
    const slot = slotOf(active);
    const slots = [...new Set(categories.map(slotOf))];
    const visible = categories.filter((item) => slotOf(item) === slot);
    const groupNames = [...new Set(visible.map((item) => item.group || uiText('分类')))];
    const groups = groupNames.map((name, i) => ({
        id: 'module-group-' + i,
        zh: name,
        en: '',
        sections: visible.filter((item) => (item.group || uiText('分类')) === name).map((item) => item.id),
    }));
    const sections = visible.map((item) => ({
        id: item.id,
        zh: item.name,
        en: item.id,
        icon: item.icon || 'dashboard',
    }));
    const query = search.trim().toLowerCase();
    const branches = [
        ...new Set(
            active.fields
                .filter((f) => shown(f, values))
                .map((f) => f.section)
                .filter(Boolean),
        ),
    ] as string[];
    const sectionFilter = branches.some((b) => b === section || b.startsWith(section + '/')) ? section : '';
    const fields = active.fields.filter(
        (field) =>
            shown(field, values) &&
            (!sectionFilter ||
                sectionFilter === field.section ||
                field.section?.startsWith(sectionFilter + '/')) &&
            (!changedOnly || values[field.id] !== baseline[field.id]) &&
            [field.label, field.id, field.help, field.section].join(' ').toLowerCase().includes(query),
    );
    const pageIndex = Math.min(page, Math.max(0, Math.ceil(fields.length / size) - 1));
    const locked = saving || busy || Boolean(upload);
    const select = (id: string) => {
        setSelected(id);
        filterSection('');
        setPage(0);
        setChangedOnly(false);
        setSearch('');
    };
    const reveal = (category: EditorCategory, id: string) => {
        select(category.id);
        setPage(
            Math.floor(category.fields.filter((f) => shown(f, values)).findIndex((f) => f.id === id) / size),
        );
        requestAnimationFrame(() => {
            const node = scroll.current?.querySelector<HTMLElement>('[data-field="' + id + '"]');
            node?.scrollIntoView({block: 'center'});
            node?.querySelector<HTMLElement>('input:not([type=range]),select,textarea,button')?.focus({
                preventScroll: true,
            });
        });
    };
    const edit = (patch: Values) => {
        if (locked || !Object.keys(patch).some((id) => values[id] !== patch[id])) return;
        setNotice('');
        setPast((stack) => [...stack.slice(-59), values]);
        setFuture([]);
        onChange(dependentDraft(document.fields, baseline, {...values, ...patch}));
    };
    const step = (redo: boolean) => {
        const source = redo ? future : past;
        if (locked || !source.length) return;
        setNotice('');
        (redo ? setPast : setFuture)((stack) => [...stack, values]);
        (redo ? setFuture : setPast)(source.slice(0, -1));
        onChange(source[source.length - 1]);
    };
    const run = async (action: 'export' | 'upload') => {
        if (locked) return;
        setBusy(true);
        setNotice('');
        try {
            if (action === 'export') {
                if (await backend.exportModuleValues(presentation.id, presentation.sessionId, values))
                    setNotice(uiText("已导出全部字段的 JSON 快照。"));
            } else {
                if (changes.length) await onSave();
                const workspaces = await backend.ps5RawWorkspaces();
                const target = workspaces.find((item) => item.id === presentation.workspaceId);
                if (!target?.workspaceDir) throw new Error(uiText("当前工作区不可用，请重新打开存档。"));
                if (target.localOnly) throw new Error(uiText("这份导入的存档没有关联主机。请选择「导入到自己的 PS5」，连接主机并选择目标用户后再传回。不必先备份主机存档。"));
                setUpload(target.workspaceDir);
            }
        } catch (cause) {
            setNotice(cleanError(cause));
        } finally {
            setBusy(false);
        }
    };
    const actions = active.actions || [];
    return (
        <div
            className="standard-editor"
            data-mobile-panel={mobilePanel}
            onKeyDown={(e) => {
                if (e.defaultPrevented || !hasShortcutModifier(e) || e.nativeEvent.isComposing || busy || upload)
                    return;
                const key = e.key.toLowerCase();
                if (key === 'f') {
                    e.preventDefault();
                    searchBox.current?.focus();
                    searchBox.current?.select();
                }
                if (key === 's') {
                    e.preventDefault();
                    if (!locked && changes.length && !invalid.length) {
                        setNotice('');
                        void onSave().catch(cause=>setNotice(cleanError(cause)));
                    }
                }
                if (
                    (key === 'z' || (!isMac && key === 'y')) &&
                    !(isMac && editingText(e.target)) &&
                    e.target !== searchBox.current &&
                    !(e.target as HTMLElement).closest('.sidebar-search')
                ) {
                    e.preventDefault();
                    step(key === 'y' || e.shiftKey);
                }
            }}
        >
            <div className="standard-bar">
                {onSimple && (
                    <button type="button" className="btn sm" disabled={locked} onClick={onSimple}>
                        {uiText("返回表单")}</button>
                )}
                <strong title={document.title}>{document.title}</strong>
                <Select label={uiText("切换存档槽")} className="form-input" value={slot} disabled={locked}
                    onChange={next => select(categories.find(item => slotOf(item) === next)!.id)}
                    options={slots.map(item => ({value: item, label: item}))}/>
                <button
                    className="btn ghost"
                    aria-label={uiText("撤销")}
                    title={uiText("撤销 (Ctrl+Z)")}
                    disabled={locked || !past.length}
                    onClick={() => step(false)}
                >
                    <Icon name="undo" size={16} />
                </button>
                <button
                    className="btn ghost"
                    aria-label={uiText("重做")}
                    title={uiText("重做 (Ctrl+Shift+Z)")}
                    disabled={locked || !future.length}
                    onClick={() => step(true)}
                >
                    <Icon name="redo" size={16} />
                </button>
                <button
                    className="btn"
                    disabled={locked}
                    onClick={() => void run('export')}
                    title={uiText("导出各存档槽的 JSON 字段快照")}
                >
                    <Icon name="download" size={15} />
                    {uiText("导出字段")}</button>
                <button
                    className="btn primary"
                    title={uiText("保存全部 (Ctrl+S)")}
                    disabled={locked || !changes.length || invalid.length > 0}
                    onClick={() => {
                        setNotice('');
                        void onSave().catch(cause=>setNotice(cleanError(cause)));
                    }}
                >
                    <Icon name="save" size={15} />
                    {saving ? uiText("正在保存…") : uiText("保存全部 (") + changes.length + ')'}
                </button>
                {presentation.workspaceId?.startsWith('pc-') ? (
                    <small>{uiText("保存后到「PC 存档」查看副本。")}</small>
                ) : presentation.workspaceId && (
                    <button
                        className="btn"
                        disabled={locked || invalid.length > 0}
                        title={uiText("保存修改，预览并确认传回")}
                        onClick={() => void run('upload')}
                    >
                        <Icon name="upload" size={15} />
                        {changes.length ? uiText("保存并传回 PS5") : uiText("传回 PS5")}
                    </button>
                )}
            </div>
            <p className="standard-notice">
                {uiText("当前编辑槽位：")} <strong>{slot}</strong>
                {' · '}{uiText("切换槽位会保留修改；保存全部和传回会包含所有已修改的槽位。")}
            </p>
            {(error || notice || message) && (
                <div className="standard-notice" role={error ? 'alert' : 'status'}>
                    {error || notice || message}
                </div>
            )}
            {invalid.length > 0 && (
                <button
                    type="button"
                    className="native-invalid"
                    onClick={() => reveal(invalid[0].category, invalid[0].field.id)}
                >
                    {uiText("有")} {invalid.length} {uiText("项需要修正，前往「")} {slotOf(invalid[0].category)} ·{' '}
                    {invalid[0].field.label}」<Icon name="chevron-right" size={14} />
                </button>
            )}
            <div className="mobile-editor-panels"><button type="button" className="btn" aria-expanded={mobilePanel === 'categories'} onClick={() => setMobilePanel(mobilePanel === 'categories' ? '' : 'categories')}>选择分类</button><button type="button" className="btn" aria-expanded={mobilePanel === 'history'} onClick={() => setMobilePanel(mobilePanel === 'history' ? '' : 'history')}>修改记录</button></div>
            <div className="editor-layout">
                <Sidebar
                    key={slot}
                    moduleEditor
                    groups={groups}
                    sections={sections}
                    activeId={active.id}
                    gameLabel="编辑分类"
                    onSelect={id => {select(id); setMobilePanel('');}}
                />
                <main className="editor-main">
                    <ViewHeader
                        title={active.name}
                        groupLabel={active.group || slot}
                        icon={active.icon}
                        subtitle={active.description || document.description}
                        tools={
                            locked
                                ? []
                                : actions.map((action, i) => ({label: action.label, action: String(i)}))
                        }
                        onTool={async (tool) => {
                            const a = actions[Number(tool.action)];
                            if (!a || locked) return;
                            const request=new AbortController();actionRequest.current=request;
                            setBusy(true);
                            try {
                                if (!a.confirm || await confirmAction({title:a.label,message:a.confirm,confirmText:uiText("应用到工作副本"),signal:request.signal})) {
                                    if (!request.signal.aborted) edit(a.set);
                                }
                            } finally {setBusy(false);if(actionRequest.current===request)actionRequest.current=null;}
                        }}
                    />
                    <div ref={scroll} className="standard-scroll" key={active.id}>
                        <label className="standard-filter">
                            <Icon name="search" size={16} />
                            <input
                                type="search"
                                ref={searchBox}
                                placeholder={uiText("搜索当前分类 (Ctrl+F)")}
                                aria-label={uiText("搜索当前分类")}
                                value={search}
                                onChange={(e) => {
                                    setSearch(e.target.value);
                                    setPage(0);
                                }}
                            />
                            <span>{uiText("共")} {fields.length} {uiText("项")}</span>
                        </label>
                        {!!active.summary?.length && (
                            <div className="xc-summary">
                                {active.summary.map((id) => {
                                    const f = active.fields.find((field) => field.id === id);
                                    if (!f || !shown(f, values)) return null;
                                    return (
                                        <button key={id} onClick={() => reveal(active, id)}>
                                            <small>{f.label}</small>
                                            <strong>{fieldText(f, values[id])}</strong>
                                        </button>
                                    );
                                })}
                            </div>
                        )}
                        {branches.length > 1 && (
                            <SectionTree
                                paths={branches}
                                current={sectionFilter}
                                choose={(v) => {
                                    filterSection(v);
                                    setPage(0);
                                }}
                            />
                        )}
                        <div className="native-filter-actions">
                            <button
                                type="button"
                                aria-pressed={changedOnly}
                                onClick={() => {
                                    setPage(0);
                                    setChangedOnly(!changedOnly);
                                }}
                            >
                                {uiText("仅看修改")}</button>
                            <button
                                type="button"
                                disabled={locked || !changes.some((c) => c.category.id === active.id)}
                                onClick={() =>
                                    edit(
                                        Object.fromEntries(
                                            active.fields
                                                .filter((f) => !f.readOnly)
                                                .map((f) => [f.id, baseline[f.id]]),
                                        ),
                                    )
                                }
                            >
                                {uiText("还原此分类")}</button>
                            {fields.length > size && (
                                <>
                                    <button
                                        disabled={!pageIndex}
                                        onClick={() => {
                                            setPage(pageIndex - 1);
                                            scroll.current?.scrollTo(0, 0);
                                        }}
                                    >
                                        {uiText("上一页")}</button>
                                    <span>
                                        {pageIndex + 1} / {Math.ceil(fields.length / size)}
                                    </span>
                                    <button
                                        disabled={(pageIndex + 1) * size >= fields.length}
                                        onClick={() => {
                                            setPage(pageIndex + 1);
                                            scroll.current?.scrollTo(0, 0);
                                        }}
                                    >
                                        {uiText("下一页")}</button>
                                </>
                            )}
                        </div>
                        {fields.length ? (
                            <ModuleFormFields
                                fields={fields.slice(pageIndex * size, (pageIndex + 1) * size)}
                                layout={active.layout || 'rows'}
                                baseline={baseline}
                                siblings={siblings}
                                onPatch={edit}
                                values={values}
                                busy={locked}
                                onChange={(id, value) => edit({[id]: value})}
                            />
                        ) : (
                            <p>{uiText("当前分类中没有匹配的字段。")}</p>
                        )}
                    </div>
                </main>
                <aside className="standard-side" aria-label={uiText("存档和修改记录")}>
                    <p>{uiText("当前存档槽")}</p>
                    <h3>{slot}</h3>
                    <p>
                        {slots.length} {uiText("个存档槽 ·")} {visible.length} {uiText("个分类")}</p>
                    <h4>
                        {uiText("待保存修改")}<span>{changes.length}</span>
                    </h4>
                    {!changes.length && <p>{uiText("暂无修改。编辑后的字段会列在这里。")}</p>}
                    {changes.map(({field, category}) => (
                        <button
                            key={field.id}
                            className="standard-change"
                            onClick={() => reveal(category, field.id)}
                        >
                            <small>
                                {slotOf(category)} · {category.name}
                            </small>
                            <b>{field.label}</b>
                            <span>
                                {fieldText(field, baseline[field.id])} → {fieldText(field, values[field.id])}
                            </span>
                        </button>
                    ))}
                    <h4>{uiText("本次编辑")}</h4>
                    <div className="standard-counts">
                        <div>
                            <b>{past.length}</b>{uiText("可撤销")}</div>
                        <div>
                            <b>{future.length}</b>{uiText("可重做")}</div>
                    </div>
                    <p>{uiText("切换分类或槽位会保留草稿，保存时一起提交。")}</p>
                    <div className="native-shortcuts">
                        <span>
                            {uiText("保存全部")}<kbd>{shortcutKey} S</kbd>
                        </span>
                        <span>
                            {uiText("查找字段")}<kbd>{shortcutKey} F</kbd>
                        </span>
                        <span>
                            {uiText("撤销修改")}<kbd>{shortcutKey} Z</kbd>
                        </span>
                        <span>
                            {uiText("重做修改")}<kbd>{isMac ? '⇧⌘ Z' : 'Ctrl Y'}</kbd>
                        </span>
                    </div>
                </aside>
            </div>
            {upload && <UploadDialog open packPath={upload} onClose={() => setUpload('')} />}
        </div>
    );
}

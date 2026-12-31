import {uiText} from '../../i18n';
import {editingText, hasShortcutModifier, isMac, shortcutKey} from '../../lib/platform';
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { backend } from "../../api";
import { Icon } from "../../components/Icon";
import { Select } from "../../components/Select";
import { UploadDialog } from "../../components/UploadDialog";
import { confirmAction } from "../../lib/desktopDialogs";
import { cleanError } from "../../lib/format";
import { ModuleFormFields } from "./ModuleFormFields";
import { problem } from "./fields";
import { formSessions } from "./sessionState";
import {useReadFeedback} from './useReadFeedback';
import {ReadFeedback} from './ReadFeedback';
import type {
  ModuleFormDocument,
  ModuleUIPresentation,
  EditorState,
  EditorPage,
  EditorQuery,
  EditorCommand,
  EditorInvocation,
  EditorParameter,
  ModuleFormValue,
  EditorOptions,
} from "./types";
import "./standard-editor.css";
import "./paged-editor.css";

type Props = {
  presentation: ModuleUIPresentation;
  document: ModuleFormDocument;
};
type Values = Record<string, ModuleFormValue>;

function CatalogPicker({
  field,
  invocation,
  presentation,
  value,
  busy,
  onChange,
}: {
  field: EditorParameter;
  invocation: EditorInvocation;
  presentation: ModuleUIPresentation;
  value: ModuleFormValue;
  busy: boolean;
  onChange: (v: string) => void;
}) {
  const [search, setSearch] = useState(""),
    [query, setQuery] = useState(""),
    [offset, setOffset] = useState(0),
    [data, setData] = useState<EditorOptions | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [selected, setSelected] = useState(field.help || uiText("请选择"));
  useEffect(() => {
    const timer = setTimeout(() => {
      setQuery(search);
      setOffset(0);
    }, 220);
    return () => clearTimeout(timer);
  }, [search]);
  useEffect(() => {
    let gone = false;
    setLoading(true);
    setError("");
    backend
      .moduleEditorOptions(presentation.id, presentation.sessionId, {
        ...invocation,
        fieldId: field.id,
        search: query,
        offset,
      })
      .then((v) => {
        if (!gone) setData(v);
      })
      .catch((e) => {
        if (!gone) setError(cleanError(e));
      })
      .finally(() => {
        if (!gone) setLoading(false);
      });
    return () => {
      gone = true;
    };
  }, [
    query,
    offset,
    field.id,
    presentation.id,
    presentation.sessionId,
    invocation.revision,
  ]);
  return (
    <div className="editor-catalog">
      <label>{field.label}</label>
      <small>{selected}</small>
      <input
        aria-label={uiText("搜索") + field.label}
        placeholder={uiText("搜索目录…")}
        value={search}
        disabled={busy}
        onChange={(e) => setSearch(e.target.value)}
      />
      {error && <p role="alert">{error}</p>}
      <div
        className="editor-catalog-list"
        role="listbox"
        aria-label={field.label}
        aria-busy={loading}
      >
        {data?.options.map((o, i) => (
          <button
            type="button"
            role="option"
            aria-selected={value === o.value}
            tabIndex={
              value === o.value ||
              (!data.options.some((item) => item.value === value) && i === 0)
                ? 0
                : -1
            }
            onKeyDown={(e) => {
              if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key))
                return;
              e.preventDefault();
              const options = [
                ...(e.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>(
                  'button[role="option"]',
                ) || []),
              ];
              const n = options.indexOf(e.currentTarget);
              options[
                e.key === "Home"
                  ? 0
                  : e.key === "End"
                    ? options.length - 1
                    : (n + (e.key === "ArrowDown" ? 1 : -1) + options.length) %
                      options.length
              ]?.focus();
            }}
            key={o.value}
            disabled={busy || loading}
            onClick={() => {
              onChange(o.value);
              setSelected(o.label);
            }}
          >
            {o.label}
            {value === o.value && <Icon name="check" size={14} />}
          </button>
        ))}
        {loading && <span role="status">{uiText("正在搜索…")}</span>}
        {!loading && data?.options.length === 0 && <span>{uiText("没有匹配的选项")}</span>}
      </div>
      <div className="editor-paging">
        <button
          type="button"
          className="btn sm"
          disabled={busy || loading || offset === 0}
          onClick={() => setOffset(Math.max(0, offset - 100))}
        >
          {uiText("上一页")}</button>
        <small>{uiText("共")} {data?.total ?? 0} {uiText("项")}</small>
        <button
          type="button"
          className="btn sm"
          disabled={
            busy ||
            loading ||
            offset + (data?.options.length || 0) >= (data?.total || 0)
          }
          onClick={() => setOffset(offset + 100)}
        >
          {uiText("下一页")}</button>
      </div>
    </div>
  );
}

function ActionParameters({
  command,
  invocation,
  presentation,
  busy,
  error,
  onClose,
  onApply,
  onDraft,
}: {
  command: EditorCommand;
  invocation: EditorInvocation;
  presentation: ModuleUIPresentation;
  busy: boolean;
  error: string;
  onClose: () => void;
  onApply: (values: Values) => Promise<void>;
  onDraft: (dirty: boolean, picking: boolean) => void;
}) {
  const [values, setValues] = useState<Values>({ ...command.values }),
    [pickError, setPickError] = useState(""),
    [picking, setPicking] = useState(false);
  const panel = useRef<HTMLFormElement>(null);
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    panel.current
      ?.querySelector<HTMLElement>("input:not([readonly]),button")
      ?.focus();
    return () => previous?.focus({ preventScroll: true });
  }, []);
  useEffect(() => {
    onDraft(JSON.stringify(values) !== JSON.stringify(command.values), picking);
  }, [values, picking]);
  const invalid = command.fields.some((f) =>
    f.picker
      ? (f.picker === "catalog" || f.required) && !values[f.id]
      : Boolean(problem(f, values[f.id])),
  );
  const pick = async (f: EditorParameter) => {
    setPickError("");
    setPicking(true);
    try {
      const path = await backend.pickModuleEditorPath(
        presentation.id,
        presentation.sessionId,
        { ...invocation, fieldId: f.id },
      );
      if (path) setValues((v) => ({ ...v, [f.id]: path }));
    } catch (e) {
      setPickError(cleanError(e));
    } finally {
      setPicking(false);
    }
  };
  return (
    <div
      className="editor-command-overlay"
      onKeyDown={(e) => {
        if (e.key === "Escape" && !busy && !picking) {
          e.preventDefault();
          e.stopPropagation();
          onClose();
        }
        if (e.key === "Tab") {
          const controls = [
            ...(panel.current?.querySelectorAll<HTMLElement>(
              'button:not([disabled]),input:not([disabled]),textarea:not([disabled]),[tabindex="0"]',
            ) || []),
          ].filter((el) => el.offsetParent !== null && el.tabIndex >= 0);
          const first = controls[0],
            last = controls[controls.length - 1];
          if (e.shiftKey && document.activeElement === first) {
            e.preventDefault();
            last?.focus();
          } else if (!e.shiftKey && document.activeElement === last) {
            e.preventDefault();
            first?.focus();
          }
        }
      }}
    >
      <form
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-label={command.label}
        className="editor-command-panel"
        onSubmit={(e) => {
          e.preventDefault();
          if (!invalid && !busy && !picking) void onApply(values);
        }}
      >
        <header>
          <h2>{command.label}</h2>
          <button
            type="button"
            className="btn ghost sm"
            disabled={busy || picking}
            onClick={onClose}
            aria-label={uiText("关闭操作")}
          >
            <Icon name="x" size={18} />
          </button>
        </header>
        <div className="editor-command-fields">
          {command.confirm && (
            <p className="settings-hint">{command.confirm}</p>
          )}
          {command.fields.map((field) =>
            field.picker === "catalog" ? (
              <CatalogPicker
                key={field.id}
                field={field}
                invocation={invocation}
                presentation={presentation}
                value={values[field.id]}
                busy={busy || picking}
                onChange={(v) =>
                  setValues((old) => ({ ...old, [field.id]: v }))
                }
              />
            ) : field.picker ? (
              <div className="editor-file-picker" key={field.id}>
                <label>{field.label}</label>
                <input
                  readOnly
                  value={String(values[field.id] || "")}
                  placeholder={uiText("尚未选择")}
                />
                <button
                  type="button"
                  className="btn"
                  disabled={busy || picking}
                  onClick={() => void pick(field)}
                >
                  <Icon name="folder" size={15} />
                  {picking
                    ? uiText("正在选择…")
                    : uiText("选择") +
                      (field.picker === "directory" ? uiText("文件夹") : uiText("文件"))}
                </button>
              </div>
            ) : (
              <ModuleFormFields
                key={field.id}
                fields={[field]}
                values={values}
                busy={busy || picking}
                onChange={(id, v) => setValues((old) => ({ ...old, [id]: v }))}
              />
            ),
          )}
          {(error || pickError) && (
            <p role="alert" className="module-store-error">
              {error || pickError}
            </p>
          )}
        </div>
        <footer>
          <span>
            {command.mutates
              ? uiText("应用后暂存，保存时写入文件")
              : uiText("此操作不会修改存档内容")}
          </span>
          <button
            type="button"
            className="btn"
            disabled={busy || picking}
            onClick={onClose}
          >
            {uiText("取消")}</button>
          <button className="btn primary" disabled={busy || picking || invalid}>
            {busy ? uiText("正在执行…") : uiText("应用操作")}
          </button>
        </footer>
      </form>
    </div>
  );
}

export default function PagedStandardEditor({ presentation, document }: Props) {
  const [mobilePanel, setMobilePanel] = useState("");
  const [jumpPage, setJumpPage] = useState("");
  const [parameterDirty, setParameterDirty] = useState(false),
    [pickingPath, setPickingPath] = useState(false);
  const categories = document.categories || [],
    [state, setState] = useState<EditorState>(document.state!),
    [query, setQuery] = useState<EditorQuery>({
      categoryId: categories[0]?.id || "",
      offset: 0,
      limit: 40,
    }),
    [page, setPage] = useState<EditorPage | null>(null),
    [search, setSearch] = useState(""),
    [categorySearch, setCategorySearch] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [upload, setUpload] = useState(""),
    [command, setCommand] = useState<{
      action: EditorCommand;
      row: string;
    } | null>(null),
    [refresh, setRefresh] = useState(0);
  const searchRef = useRef<HTMLInputElement>(null),
    current = categories.find((c) => c.id === query.categoryId),
    [slot, setSlot] = useState(categories[0]?.slot || uiText("默认存档"));
  const slots = [...new Set(categories.map((c) => c.slot || uiText("默认存档")))];
  const visible = useMemo(
    () =>
      categories.filter(
        (c) =>
          (c.slot || uiText("默认存档")) === slot &&
          (!categorySearch ||
            [c.name, c.group]
              .join(" ")
              .toLowerCase()
              .includes(categorySearch.toLowerCase())),
      ),
    [categories, slot, categorySearch],
  );
  useEffect(() => {
    const t = setTimeout(
      () =>
        setQuery((q) =>
          q.search === search ? q : { ...q, search, offset: 0 },
        ),
      220,
    );
    return () => clearTimeout(t);
  }, [search]);
  const read = useReadFeedback(useCallback(() => backend.moduleEditorPage(presentation.id, presentation.sessionId, query), [presentation.id, presentation.sessionId, query, refresh]));
  const loading = read.loading;
  const currentError = error || read.error;
  useEffect(() => {
    if (read.status === 'ready' && read.data) {
      setPage(read.data);
      setState(read.data.state);
      setError('');
    }
  }, [read.data, read.status]);
  const save = async () => {
    if (read.status !== 'ready' || currentError) throw Error('当前读取状态尚未确认，请先检查错误提示。');
    if (busy) throw Error(uiText("操作正在进行，请稍后保存"));
    setBusy(true);
    setError("");
    try {
      const next = await backend.saveModuleEditor(
        presentation.id,
        presentation.sessionId,
        state.revision,
      );
      setState(next);
      setNotice(next.message || uiText("修改已保存"));
      setRefresh((v) => v + 1);
      return next;
    } catch (e) {
      setError(cleanError(e));
      throw e;
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    const key = presentation.id + ":" + presentation.sessionId;
    formSessions.set(key, {
      dirty: state.dirty || parameterDirty,
      saving: busy || pickingPath,
      save: async () => {
        if (parameterDirty)
          throw Error(uiText("请先应用或取消当前操作，再保存编辑器。"));
        await save();
      },
    });
    return () => {
      formSessions.delete(key);
    };
  });
  const locked = busy || read.pending || read.status !== 'ready' || Boolean(currentError) || Boolean(upload);
  const invocation = (
    row: string,
    action: EditorCommand,
  ): EditorInvocation => ({
    workspaceId: presentation.workspaceId || "",
    revision: state.revision,
    query,
    rowId: row,
    actionId: action.id,
    values: {},
  });
  const apply = async (action: EditorCommand, row: string, values: Values) => {
    setBusy(true);
    setError("");
    try {
      const next = await backend.moduleEditorAction(
        presentation.id,
        presentation.sessionId,
        { ...invocation(row, action), values },
      );
      setState(next);
      setNotice(next.message || uiText("操作已应用"));
      setCommand(null);
      setParameterDirty(false);
      setRefresh((v) => v + 1);
    } catch (e) {
      setError(cleanError(e));
    } finally {
      setBusy(false);
    }
  };
  const open = async (action: EditorCommand, row = "") => {
    if (locked || action.disabled) return;
    if (action.target) {
      setQuery(action.target);
      setSearch(action.target.search || "");
      const c = categories.find((c) => c.id === action.target!.categoryId);
      if (c) setSlot(c.slot || uiText("默认存档"));
      return;
    }
    setError("");
    if (action.fields.length) {
      setCommand({ action, row });
      return;
    }
    if (
      action.confirm &&
      !(await confirmAction({
        title: action.label,
        message: action.confirm,
        confirmText: uiText("应用操作"),
        key: "editor-action:" + presentation.id + action.id,
      }))
    )
      return;
    await apply(action, row, {});
  };
  const history = async (operation: string) => {
    if (locked) return;
    setBusy(true);
    setError("");
    try {
      const next = await backend.moduleEditorHistory(
        presentation.id,
        presentation.sessionId,
        state.revision,
        operation,
      );
      setState(next);
      setRefresh((v) => v + 1);
    } catch (e) {
      setError(cleanError(e));
    } finally {
      setBusy(false);
    }
  };
  const returnToPS5 = async () => {
    if (locked) return;
    try {
      if (state.dirty) await save();
      setBusy(true);
      setUpload(
        await backend.prepareModuleEditorReturn(
          presentation.id,
          presentation.sessionId,
        ),
      );
    } catch (e) {
      setError(cleanError(e));
    } finally {
      setBusy(false);
    }
  };
  const actions = (items: EditorCommand[], row = "") => (
    <div className="editor-row-actions">
      {items.map((a) => (
        <button
          type="button"
          key={a.id}
          className="btn sm"
          title={a.disabled || a.confirm || a.label}
          disabled={locked || Boolean(a.disabled)}
          onClick={() => void open(a, row)}
        >
          {a.target && <Icon name="arrow-right" size={14} />} {a.label}
        </button>
      ))}
    </div>
  );
  return (
    <div
      className="paged-standard-editor"
      data-mobile-panel={mobilePanel}
      onKeyDown={(e) => {
        if (
          e.defaultPrevented ||
          !hasShortcutModifier(e) ||
          e.nativeEvent.isComposing ||
          command ||
          upload
        )
          return;
        const key = e.key.toLowerCase();
        if (key === "s") {
          e.preventDefault();
          if (!locked && state.dirty) void save().catch(() => {});
        }
        if (key === "f") {
          e.preventDefault();
          searchRef.current?.focus();
        }
        if (key === "z" && !locked && !(isMac && editingText(e.target))) {
          e.preventDefault();
          void history(e.shiftKey ? "redo" : "undo");
        }
      }}
    >
      <header className="paged-editor-toolbar">
        <div>
          <strong>{document.title}</strong>
          <small>{current?.slot || slot}</small>
        </div>
        <div className="editor-toolbar-actions">
          <button
            type="button"
            className="btn ghost sm"
            aria-label={uiText("撤销")}
            disabled={locked || !state.undoCount}
            onClick={() => void history("undo")}
          >
            <Icon name="undo" size={16} />
          </button>
          <button
            type="button"
            className="btn ghost sm"
            aria-label={uiText("重做")}
            disabled={locked || !state.redoCount}
            onClick={() => void history("redo")}
          >
            <Icon name="redo" size={16} />
          </button>
          <button
            type="button"
            className="btn primary sm"
            disabled={locked || !state.dirty}
            onClick={() => void save().catch(() => {})}
          >
            <Icon name="save" size={15} />
            {uiText("保存全部")} {state.dirty ? " (" + state.changeCount + ")" : ""}
          </button>
          {presentation.workspaceId && !presentation.workspaceId.startsWith('pc-') && (
            <button
              type="button"
              className="btn sm"
              disabled={locked}
              onClick={() => void returnToPS5()}
            >
              <Icon name="upload" size={15} />
              {state.dirty ? uiText("保存并传回 PS5") : uiText("传回 PS5")}
            </button>
          )}
        </div>
      </header>
      <div className="mobile-editor-panels"><button type="button" className="btn" aria-expanded={mobilePanel === 'categories'} onClick={() => setMobilePanel(mobilePanel === 'categories' ? '' : 'categories')}>选择分类</button><button type="button" className="btn" aria-expanded={mobilePanel === 'history'} onClick={() => setMobilePanel(mobilePanel === 'history' ? '' : 'history')}>修改记录</button></div>
      <div className="paged-editor-body">
        <aside className="paged-editor-sidebar">
          <label>{uiText("存档槽")}</label>
          <Select
            label={uiText("切换存档槽")}
            options={slots.map((s) => ({ value: s, label: s }))}
            value={slot}
            disabled={locked}
            onChange={(s) => {
              setSlot(s);
              setCategorySearch("");
              const suffix = query.categoryId.split(".").pop();
              const next =
                categories.find(
                  (c) =>
                    (c.slot || uiText("默认存档")) === s && c.id.endsWith("." + suffix),
                ) || categories.find((c) => (c.slot || uiText("默认存档")) === s);
              if (next) {
                setQuery({ categoryId: next.id, offset: 0, limit: 40 });
                setSearch("");
              }
            }}
          />
          <p className="transfer-empty">{uiText("切换槽位会保留修改；保存全部和传回会包含所有已修改的槽位。")}</p>
          <input
            aria-label={uiText("筛选分类")}
            placeholder={uiText("筛选分类…")}
            value={categorySearch}
            onChange={(e) => setCategorySearch(e.target.value)}
          />
          <nav aria-label={uiText("编辑分类")}>
            {visible.map((c, i) => (
              <div key={c.id}>
                {c.group !== visible[i - 1]?.group && (
                  <h3>{c.group || uiText("分类")}</h3>
                )}
                <button
                  type="button"
                  aria-current={c.id === query.categoryId ? "page" : undefined}
                  disabled={busy || read.pending}
                  onClick={() => {
                    setMobilePanel('');
                    setQuery({ categoryId: c.id, offset: 0, limit: 40 });
                    setSearch("");
                    setCommand(null);
                  }}
                >
                  <Icon name="sliders" size={15} />
                  {c.name}
                </button>
              </div>
            ))}
          </nav>
          <small>
            {uiText("数据由模块按页提供")}<br />
            {uiText("修改在保存后写入工作副本")}</small>
        </aside>
        <main className="paged-editor-content" aria-busy={loading}>
          <div className="paged-editor-heading">
            <div>
              <small>{current?.group || uiText("编辑分类")}</small>
              <h2>{current?.name}</h2>
            </div>
            <span>{read.status === 'ready' && !currentError ? page?.total ?? '—' : '—'} {uiText("项")}</span>
          </div>
          <div className="paged-editor-search">
            <Icon name="search" size={17} />
            <input
              ref={searchRef}
              aria-label={uiText("搜索当前分类")}
              placeholder={uiText("搜索当前分类…")}
              disabled={read.pending || busy}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            {page?.filters?.length ? (
              <Select
                label={uiText("分类筛选")}
                options={[{ value: "", label: uiText("全部分组") }, ...page.filters]}
                value={query.filter || ""}
                disabled={busy}
                onChange={(filter) =>
                  setQuery((q) => ({ ...q, filter, offset: 0 }))
                }
              />
            ) : null}
            <button
              type="button"
              className="btn ghost sm"
              disabled={locked}
              aria-label={uiText("刷新当前页")}
              onClick={() => setRefresh((v) => v + 1)}
            >
              <Icon name="refresh" size={16} />
            </button>
          </div>
          <ReadFeedback loading={loading} error={currentError} pending={read.pending} onCancel={read.cancel} onRetry={() => {setError(''); setNotice(''); read.retry();}}/>
          {notice && !currentError && read.status === 'ready' && (
            <p role="status" className="settings-hint">
              {notice}
            </p>
          )}
          {busy && (
            <p className="paged-editor-loading" role="status">
              {uiText("正在执行模块操作，请稍候…")}</p>
          )}
          {page && read.status === 'ready' && !currentError && (
            <div
              className={
                loading
                  ? "paged-editor-results is-loading"
                  : "paged-editor-results"
              }
            >
              {page.note && <p className="settings-hint">{page.note}</p>}
              {actions(page.actions)}
              {page.rows.map((row) => (
                <article key={row.id} className="paged-editor-row">
                  <div>
                    <h3>{row.title}</h3>
                    {row.description && <p>{row.description}</p>}
                    {row.properties?.map((v) => (
                      <dl key={v.label}>
                        <dt>{v.label}</dt>
                        <dd>{v.value}</dd>
                      </dl>
                    ))}
                  </div>
                  {actions(row.actions, row.id)}
                </article>
              ))}
              {!page.rows.length && (
                <p className="paged-editor-empty">{uiText("当前分类没有匹配的数据。")}</p>
              )}
              <div className="editor-paging">
                <button
                  type="button"
                  className="btn sm"
                  disabled={locked || query.offset === 0}
                  onClick={() =>
                    setQuery((q) => ({
                      ...q,
                      offset: Math.max(0, q.offset - page.limit),
                    }))
                  }
                >
                  {uiText("上一页")}</button>
                <span>
                  {page.total ? query.offset + 1 : 0}–
                  {Math.min(query.offset + page.rows.length, page.total)} /{" "}
                  {page.total}
                </span>
                <form
                  className="editor-page-jump"
                  onSubmit={(e) => {
                    e.preventDefault();
                    const n = Number(jumpPage);
                    if (
                      !locked &&
                      Number.isInteger(n) &&
                      n >= 1 &&
                      n <= Math.ceil(page.total / page.limit)
                    ) {
                      setQuery((q) => ({ ...q, offset: (n - 1) * page.limit }));
                      setJumpPage("");
                    }
                  }}
                >
                  <label htmlFor={"page-" + presentation.sessionId}>{uiText("页码")}</label>
                  <input
                    id={"page-" + presentation.sessionId}
                    aria-label={uiText("跳转页码")}
                    type="number"
                    min={1}
                    max={Math.ceil(page.total / page.limit) || 1}
                    placeholder={String(
                      Math.floor(query.offset / page.limit) + 1,
                    )}
                    value={jumpPage}
                    disabled={locked}
                    onChange={(e) => setJumpPage(e.target.value)}
                  />
                  <button className="btn sm" disabled={locked || !jumpPage}>
                    {uiText("跳转")}</button>
                  <small>/ {Math.ceil(page.total / page.limit) || 1}</small>
                </form>
                <button
                  type="button"
                  className="btn sm"
                  disabled={
                    locked || query.offset + page.rows.length >= page.total
                  }
                  onClick={() =>
                    setQuery((q) => ({ ...q, offset: q.offset + page.limit }))
                  }
                >
                  {uiText("下一页")}</button>
              </div>
            </div>
          )}
        </main>
        <aside className="paged-editor-inspector">
          <small>{uiText("当前工作副本")}</small>
          <h3>{current?.slot || slot}</h3>
          <p>
            {currentError || read.status !== 'ready'
              ? loading ? '正在确认数据和保存状态…' : '保存状态尚未确认'
              : state.dirty
              ? uiText("待保存修改：") + state.changeCount
              : uiText("所有修改已保存")}
          </p>
          <div className="editor-history-count">
            <span>
              <strong>{read.status === 'ready' && !currentError ? state.undoCount : '—'}</strong>{uiText("可撤销")}</span>
            <span>
              <strong>{read.status === 'ready' && !currentError ? state.redoCount : '—'}</strong>{uiText("可重做")}</span>
          </div>
          <p>
            {presentation.workspaceId?.startsWith('pc-')
              ? uiText("保存后到「PC 存档」查看副本。")
              : uiText("切换分类或翻页会保留已应用的操作。完成修改后，可直接保存并传回 PS5。")}</p>
          <div className="editor-shortcuts">
            <span>
              {uiText("保存全部")}<kbd>{shortcutKey} S</kbd>
            </span>
            <span>
              {uiText("查找数据")}<kbd>{shortcutKey} F</kbd>
            </span>
            <span>
              {uiText("撤销")}<kbd>{shortcutKey} Z</kbd>
            </span>
            <span>
              {uiText("重做")}<kbd>{isMac ? '⇧⌘ Z' : 'Ctrl Shift Z'}</kbd>
            </span>
          </div>
        </aside>
      </div>
      {command && (
        <ActionParameters
          command={command.action}
          invocation={invocation(command.row, command.action)}
          presentation={presentation}
          busy={busy}
          error={error}
          onClose={() => {
            setCommand(null);
            setParameterDirty(false);
            setPickingPath(false);
            setError("");
          }}
          onDraft={(dirty, picking) => {
            setParameterDirty(dirty);
            setPickingPath(picking);
          }}
          onApply={(values) => apply(command.action, command.row, values)}
        />
      )}
      {upload && (
        <UploadDialog open packPath={upload} onClose={() => setUpload("")} />
      )}
    </div>
  );
}

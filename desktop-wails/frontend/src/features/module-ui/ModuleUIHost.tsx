import {uiText} from '../../i18n';
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { formSessions } from "./sessionState";
import { backend } from "../../api";
import { Icon } from "../../components/Icon";
import { cleanError } from "../../lib/format";
import type { StudioRoute } from "../../lib/routes";
import { moduleSessionKey } from "./useModuleUI";
import type {
  ModuleFormDocument,
  ModuleFormValue,
  ModuleUIPresentation,
} from "./types";
import { activeField, dependentDraft, problem } from "./fields";
import { ModuleFormFields } from "./ModuleFormFields";
import {useReadFeedback} from './useReadFeedback';
import {ReadFeedback} from './ReadFeedback';
export { ModuleFormFields };
import "./module-ui.css";
const loadStandardEditor = () => import("./StandardEditor");
const loadPagedEditor = () => import("./PagedStandardEditor");
const StandardEditor = lazy(loadStandardEditor);
const PagedStandardEditor = lazy(loadPagedEditor);

export const MODULE_FRAME_SANDBOX =
  "allow-scripts allow-same-origin allow-forms allow-downloads";

/** Popups, top navigation and external protocol launches remain sandboxed. */
export function ModuleWebFrame({
  presentation,
}: {
  presentation: ModuleUIPresentation;
}) {
  const [pageLoaded, setPageLoaded] = useState(false);
  useEffect(() => setPageLoaded(false), [presentation.url]);
  let url: URL | undefined;
  try {
    url = new URL(presentation.url || "");
  } catch {
    // Invalid addresses must never be resolved relative to the desktop shell.
  }
  if (
    !url ||
    !["http:", "https:"].includes(url.protocol) ||
    url.username ||
    url.password ||
    (typeof window !== "undefined" && url.origin === window.location.origin)
  )
    return <p role="alert">{uiText("模块界面地址无效。")}</p>;
  return (
    <div className="module-web-panel">
    <p className="module-web-status" role="status">{pageLoaded ? '网页已载入；模块内部数据的加载状态由网页提供。' : '正在加载网页…若长时间无响应，可使用顶部按钮结束会话。'}</p>
    <iframe
      className="module-web-frame"
      title={`${presentation.name}${uiText("编辑器")}`}
      src={url.href}
      sandbox={MODULE_FRAME_SANDBOX}
      referrerPolicy="no-referrer"
      onLoad={() => setPageLoaded(true)}
    />
    </div>
  );
}

function initialValues(document: ModuleFormDocument) {
  const values = { ...document.values };
  for (const field of document.fields || [])
    if (
      !field.visibleWhen &&
      !field.enabledWhen &&
      !field.readOnly &&
      !Object.prototype.hasOwnProperty.call(values, field.id)
    )
      values[field.id] =
        field.control === "multiselect"
          ? "[]"
          : field.type === "boolean"
            ? false
            : field.type !== "text"
              ? null
              : "";
  return values;
}
export function ModuleNativeForm({
  presentation,
}: {
  presentation: ModuleUIPresentation;
}) {
  const [document, setDocument] = useState<ModuleFormDocument | null>(null);
  const [values, setValues] = useState<Record<string, ModuleFormValue>>({});
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const read = useReadFeedback(useCallback(() => backend.moduleForm(presentation.id, presentation.sessionId), [presentation.id, presentation.sessionId]));
  const baseline = useMemo(() => document ? initialValues(document) : {}, [document]);
  useEffect(() => {
    // Fetch editor code while the native bridge reads the document.
    if (presentation.mode === 'editor') {
      void loadStandardEditor().catch(() => {});
      void loadPagedEditor().catch(() => {});
    }
  }, [presentation.id, presentation.sessionId]);
  useEffect(() => {
    if (!read.data || read.status !== 'ready') return;
    setDocument(read.data);
    setValues(initialValues(read.data));
    setError('');
  }, [read.data, read.status]);
  const invalid = useMemo(() => document?.fields?.some(
    (field) => activeField(field, values) && problem(field, values[field.id]),
  ), [document, values]);
  const dirty = useMemo(() => Boolean(
    document &&
    (Object.keys(values).length !== Object.keys(baseline).length ||
      Object.keys(values).some(key => values[key] !== baseline[key])),
  ), [document, values, baseline]);
  const save = async (forUpdate = false) => {
    if (!document || saving || invalid || read.status !== 'ready') return;
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const next = await backend.saveModuleForm(
        presentation.id,
        presentation.sessionId,
        values,
      );
      setDocument(next);
      setValues(initialValues(next));
      setMessage(next.message || uiText("已保存到本机工作副本"));
    } catch (cause) {
      setError(cleanError(cause));
      if (forUpdate) throw cause;
    } finally {
      setSaving(false);
    }
  };
  useEffect(() => {
    const key = presentation.id + ":" + presentation.sessionId;
    if (document?.schemaVersion === 2) return;
    formSessions.set(key, {
      dirty,
      saving,
      save: async () => {
        if (invalid) throw Error(uiText("有字段未通过校验，无法保存模块修改。"));
        await save(true);
      },
    });
    return () => {
      formSessions.delete(key);
    };
  });
  if (read.status === 'ready' && presentation.mode === "editor" && document?.schemaVersion === 2)
    return (
      <Suspense fallback={<p role="status">{uiText("正在加载标准编辑器…")}</p>}>
        <PagedStandardEditor presentation={presentation} document={document} />
      </Suspense>
    );
  if (read.status === 'ready' && presentation.mode === "editor" && document) {
    return (
      <Suspense fallback={<p role="status">{uiText("正在加载标准编辑器…")}</p>}>
        <StandardEditor
          presentation={presentation}
          document={document}
          baseline={baseline}
          values={values}
          saving={saving}
          error={error}
          message={message}
          onChange={(next) => {
            setValues(next);
            setMessage("");
            setError("");
          }}
          onSave={() => save(true)}
        />
      </Suspense>
    );
  }
  return (
    <div className="module-native-form">
      <ReadFeedback loading={read.loading} error={read.error} pending={read.pending} onCancel={read.cancel} onRetry={read.retry}/>
      {error && (
        <p className="module-store-error" role="alert">
          {error}
        </p>
      )}
      {read.status === 'ready' && document && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <div className="native-form-heading">
            <h2>{document.title}</h2>
          </div>
          {document.description && (
            <p className="settings-hint">{document.description}</p>
          )}
          <ModuleFormFields
            fields={document.fields}
            values={values}
            busy={saving}
            onChange={(id, value) => {
              setValues((current) =>
                dependentDraft(document.fields, baseline, {
                  ...current,
                  [id]: value,
                }),
              );
              setMessage("");
            }}
          />
          <div className="module-form-actions">
            <span>{dirty ? uiText("有未保存的修改") : uiText("修改已同步")}</span>
            <button
              type="button"
              className="btn"
              disabled={saving || !dirty}
              onClick={() => {
                setValues(initialValues(document));
                setMessage("");
              }}
            >
              {uiText("撤销未保存修改")}</button>
            <button
              className="btn primary"
              disabled={saving || !dirty || invalid}
            >
              <Icon name="save" size={15} />
              {saving ? uiText("正在保存…") : uiText("保存修改")}
            </button>
          </div>
          {message && (
            <p role="status" className="settings-hint">
              {message}
            </p>
          )}
        </form>
      )}
    </div>
  );
}

export function ModuleWorkspaceTabs({
  sessions,
  route,
  onOpen,
}: {
  sessions: ModuleUIPresentation[];
  route: StudioRoute;
  onOpen: (item: ModuleUIPresentation) => void;
}) {
  sessions = sessions.filter((item) => item.mode === "editor");
  if (!sessions.length) return null;
  return (
    <nav className="module-workspace-tabs" aria-label={uiText("正在编辑")}>
      <span>{uiText("正在编辑")}</span>
      {sessions.map((item) => (
        <button
          type="button"
          key={moduleSessionKey(item)}
          aria-pressed={
            route.name === "module-editor" &&
            route.moduleId === item.id &&
            route.sessionId === item.sessionId
          }
          onClick={() => onOpen(item)}
          title={item.name}
        >
          <Icon name={item.mode === "web" ? "code" : "sliders"} size={14} />
          <span>{item.name}</span>
        </button>
      ))}
    </nav>
  );
}

/** Mounted in app-content, never a modal. Hidden sessions retain their drafts. */
export function ModuleUIHost({
  sessions,
  route,
  loading,
  loadError,
  onChanged,
  onBack,
  browserSession,
  onBrowserClose,
}: {
  sessions: ModuleUIPresentation[];
  route: StudioRoute;
  loading: boolean;
  loadError: string;
  onChanged: () => Promise<void>;
  onBack: () => void;
  browserSession: string;
  onBrowserClose: () => void;
}) {
  const [error, setError] = useState("");
  const [stopping, setStopping] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const visible = route.name === "module-editor";
  const current = visible
    ? sessions.find(
        (item) =>
          item.mode === "editor" &&
          item.id === route.moduleId &&
          item.sessionId === route.sessionId,
      )
    : undefined;
  const browserCurrent = sessions.find(
    (item) =>
      item.mode !== "editor" && moduleSessionKey(item) === browserSession,
  );
  const currentKey = current ? moduleSessionKey(current) : "";
  useEffect(() => {
    setError("");
    if (visible) heading.current?.focus({ preventScroll: true });
  }, [visible, currentKey]);
  useEffect(() => {
    const protect = (event: BeforeUnloadEvent) => {
      if (
        [...formSessions.values()].some((state) => state.dirty || state.saving)
      )
        event.preventDefault();
    };
    window.addEventListener("beforeunload", protect);
    return () => window.removeEventListener("beforeunload", protect);
  }, []);
  const stop = async () => {
    const target = browserCurrent || current;
    if (!target || stopping) return;
    setStopping(true);
    setError("");
    try {
      if (await backend.stopExternalModule(target.id)) await onChanged();
    } catch (cause) {
      setError(cleanError(cause));
    } finally {
      setStopping(false);
    }
  };
  return (
    <>
      <section
        hidden={!visible}
        className="module-workspace"
        aria-label={current?.name || uiText("模块编辑器")}
      >
        <header className="module-ui-toolbar">
          <div>
            <button
              className="btn ghost sm"
              type="button"
              onClick={onBack}
              title={uiText("返回，保留编辑草稿")}
            >
              <Icon name="arrow-left" size={16} />
              <span>{uiText("返回")}</span>
            </button>
            <h1 ref={heading} tabIndex={-1}>
              {current?.name || (loading ? uiText("正在打开编辑器…") : uiText("编辑器已停止"))}
            </h1>
            {current && (
              <small>
                {current.mode === "web"
                  ? uiText("内嵌网页")
                  : current.mode === "form"
                    ? uiText("内置表单")
                    : uiText("标准编辑器")}
              </small>
            )}
          </div>
          <div className="module-ui-actions">
            {current && (
              <button
                className="btn sm"
                type="button"
                disabled={stopping}
                onClick={() => void stop()}
              >
                {stopping ? uiText("正在停止…") : uiText("停止编辑器")}
              </button>
            )}
          </div>
        </header>
        {(error || loadError) && (
          <p className="module-store-error" role="alert">
            {error || loadError}
          </p>
        )}
        {visible && !current && (
          <div className="module-workspace-empty" role="status">
            {loading ? (
              <p>{uiText("正在读取运行中的编辑器…")}</p>
            ) : (
              <>
                <Icon name="sliders" size={32} />
                <h2>{uiText("当前编辑会话已结束")}</h2>
                <p>{uiText("可以从存档库或游戏库重新选择存档并打开编辑器。")}</p>
                <button type="button" className="btn" onClick={onBack}>
                  {uiText("返回工作区")}</button>
              </>
            )}
          </div>
        )}
        <div className="module-ui-pages">
          {sessions
            .filter((item) => item.mode === "editor")
            .map((item) => {
              const key = moduleSessionKey(item);
              return (
                <section
                  key={key}
                  hidden={!visible || currentKey !== key}
                  className="module-ui-page"
                  aria-label={item.name}
                >
                  {item.mode !== "web" ? (
                    <ModuleNativeForm presentation={item} />
                  ) : (
                    <ModuleWebFrame presentation={item} />
                  )}
                </section>
              );
            })}
        </div>
      </section>
      <div className="module-browser-overlay" hidden={!browserCurrent}>
        <section
          className="module-browser-window"
          role="dialog"
          aria-modal="true"
          aria-label={browserCurrent?.name || uiText("内置浏览器")}
        >
          <header className="module-ui-toolbar">
            <div>
              <Icon name="code" size={18} />
              <h1>{browserCurrent?.name}</h1>
              <small>
                {browserCurrent?.mode === "form" ? uiText("内置表单") : uiText("内置浏览器")}
              </small>
            </div>
            <div className="module-ui-actions">
              <button
                type="button"
                className="btn sm"
                disabled={stopping}
                onClick={() => void stop()}
              >
                {uiText("停止模块")}</button>
              <button type="button" className="btn sm" onClick={onBrowserClose}>
                <Icon name="x" size={15} />
                {uiText("收起")}</button>
            </div>
          </header>
          {error && (
            <p role="alert" className="module-store-error">
              {error}
            </p>
          )}
          <div className="module-ui-pages">
            {sessions
              .filter((item) => item.mode !== "editor")
              .map((item) => (
                <section
                  key={moduleSessionKey(item)}
                  hidden={moduleSessionKey(item) !== browserSession}
                  className="module-ui-page"
                >
                  {item.mode === "web" ? (
                    <ModuleWebFrame presentation={item} />
                  ) : (
                    <ModuleNativeForm presentation={item} />
                  )}
                </section>
              ))}
          </div>
        </section>
      </div>
    </>
  );
}

import {pcSavesEnabled} from '../../lib/platform';
import {uiText} from '../../i18n';
import {useEffect, useState} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../../api';
import {confirmAction} from '../../lib/desktopDialogs';
import {cleanError} from '../../lib/format';
import type {ExternalModuleInfo} from '../../types';
import {Panel} from './Tools';
import {trackTask} from './tasks';

export function ModuleManager({
    catalog,
    refresh,
    close,
    launch,
    onPC,
    store,
    bridged,
}: {
    catalog: ExternalModuleInfo[];
    refresh: () => Promise<void>;
    close: () => void;
    launch: (id: string) => void;
    onPC: () => void;
    store: () => void;
    bridged: boolean;
}) {
    const [selected, select] = useState(''),
        [busy, setBusy] = useState(false),
        [error, setError] = useState(''),
        [notice, setNotice] = useState('');
    const [meta, setMeta] = useState<Awaited<ReturnType<typeof backend.moduleManagement>>>();
    const [preview, setPreview] = useState<Awaited<ReturnType<typeof backend.inspectLocalModule>>>();
    const [revision, bump] = useState(0),
        [config, setConfig] = useState('{}'),
        [keep, setKeep] = useState(true),
        [remove, ask] = useState(false),
        [filter, setFilter] = useState('');
    const items = catalog.filter(
        (v) => v.kind === 'external' && (v.name + v.id).toLowerCase().includes(filter.trim().toLowerCase()),
    );
    const m = items.find((v) => v.id === selected) || items[0];
    useEffect(() => {
        let live = true;
        setMeta(undefined);
        ask(false);
        setKeep(true);
        setConfig('{}');
        if (m && bridged && !m.id.includes(':'))
            void backend
                .moduleManagement(m.id)
                .then((r) => {
                    if (live) {
                        setMeta(r);
                        setConfig(r.preferences.config || '{}');
                    }
                })
                .catch((e) => live && setError(cleanError(e)));
        return () => {
            live = false;
        };
    }, [m?.id, m?.version, bridged, revision]);
    async function run(fn: () => Promise<void>) {
        if (busy) return;
        setBusy(true);
        setError('');
        setNotice('');
        try {
            await fn();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    function pick(path = '') {
        void run(async () => {
            setPreview(undefined);
            const item = await backend.inspectLocalModule(path);
            if (item.id) setPreview(item);
        });
    }
    useEffect(() => {
        if (!bridged || busy || preview) return;
        return Events.On('module-drop', (e) => {
            const files = e.data as string[];
            if (files?.length === 1) pick(files[0]);
            else setError(uiText("每次只能选择一个 ZIP"));
        });
    }, [bridged, busy, preview]);
    function manage(key: string, value = '') {
        void run(async () => {
            if (key === 'stop') await backend.stopExternalModule(m.id);
            else await backend.manageModule(m.id, key, value);
            if (key !== 'folder' && key !== 'logs') {
                await refresh();
                bump((n) => n + 1);
                setNotice(key === 'config' ? uiText("设置已保存，下次启动生效") : uiText("模块状态已更新"));
            }
        });
    }
    return (
        <Panel
            title={uiText("模块管理")}
            wide
            sub="左侧选择模块。启动、停用、锁定版本和卸载都在右侧。本地 ZIP 只用来检查开发包。"
            busy={busy}
            close={close}
        >
            <div className="xc-split">
                <aside>
                    {pcSavesEnabled && <button className="btn sm" disabled={busy} onClick={onPC}>{uiText("PC 存档")}</button>}
                    <input
                        type="search"
                        placeholder={uiText("查找模块")}
                        value={filter}
                        onChange={(e) => setFilter(e.target.value)}
                    />
                    {items.map((v) => (
                        <button
                            disabled={busy}
                            key={v.id}
                            className="xc-entry"
                            aria-pressed={v.id === m?.id && !preview}
                            onClick={() => {
                                select(v.id);
                                setPreview(undefined);
                                setError('');
                                setNotice('');
                            }}
                        >
                            <strong>{v.name}</strong>
                            <small>
                                v{v.version} ·{' '}
                                {v.disabled
                                    ? uiText("已停用")
                                    : v.running
                                      ? uiText("运行中")
                                      : v.compatible
                                        ? uiText("可使用")
                                        : uiText("需检查")}
                                {v.pinned ? uiText(" · 已锁定") : ''}
                            </small>
                        </button>
                    ))}
                    {!items.length && <p>{uiText("没有匹配的外部模块")}</p>}
                    <button className="btn sm" disabled={busy} onClick={store}>
                        {uiText("浏览模块商店")}</button>
                </aside>
                <main>
                    <button
                        id="module-drop"
                        data-file-drop-target
                        className="xc-drop"
                        disabled={!bridged || busy}
                        onClick={() => pick()}
                    >
                        {uiText("＋ 选择或拖入本地模块 ZIP，检查接入格式")}</button>
                    {error && <p role="alert">{error}</p>}
                    {notice && <p role="status">{notice}</p>}
                    {preview ? (
                        <>
                            <h3>
                                {preview.name} · v{preview.version}
                            </h3>
                            <p>
                                {preview.id} {uiText("· 声明的权限")} {preview.permissions?.join('、') || uiText('未声明')}
                            </p>
                            <div className="xc-box">
                                <code>SHA-256　{preview.digest}</code>
                            </div>
                            <p>
                                {uiText("本地开发包未经商店审核。模块将在此电脑上以当前用户权限运行，只安装可信来源的文件。同\n                                ID 的旧版本将归档。")}</p>
                            <div className="xc-line">
                                <button className="btn" disabled={busy} onClick={() => setPreview(undefined)}>
                                    {uiText("取消")}</button>
                                <button
                                    className="btn primary"
                                    disabled={busy}
                                    onClick={() =>
                                        void run(async () => {
                                            await trackTask(uiText("安装 ") + preview.name, () =>
                                                backend.installLocalModule(preview.path, preview.digest),
                                            );
                                            setPreview(undefined);
                                            setFilter('');
                                            select(preview.id);
                                            await refresh();
                                            bump((n) => n + 1);
                                            setNotice(uiText("安装完成，尚未启动"));
                                        })
                                    }
                                >
                                    {uiText("确认安装到本机")}</button>
                            </div>
                        </>
                    ) : m ? (
                        <>
                            <h3>{m.name}</h3>
                            <small>
                                {m.id}　·　v{m.version}　·　{m.authors?.map((a) => a.name).join('、')}
                            </small>
                            {m.error && <p role={m.disabled ? 'status' : 'alert'}>{m.error}</p>}
                            <div className="xc-line">
                                <button
                                    className="btn primary"
                                    disabled={busy || !m.compatible}
                                    onClick={() => launch(m.id)}
                                >
                                    {m.running ? uiText("回到模块") : uiText("启动模块")}
                                </button>
                                {m.running && (
                                    <button className="btn" onClick={() => manage('stop')} disabled={busy}>
                                        {uiText("停止模块")}</button>
                                )}
                                <button
                                    className="btn"
                                    onClick={() => manage(m.disabled ? 'enable' : 'disable')}
                                    disabled={busy || m.running || !meta}
                                >
                                    {m.disabled ? uiText("启用") : uiText("停用")}
                                </button>
                                <button
                                    className="btn"
                                    onClick={() => manage(m.pinned ? 'unpin' : 'pin')}
                                    disabled={busy || m.running || !meta}
                                >
                                    {m.pinned ? uiText("解锁版本") : uiText("锁定版本")}
                                </button>
                            </div>
                            <div className="xc-box">
                                {uiText("声明的能力")} {m.capabilities
                                    ?.map(
                                        (k) =>
                                            new Map([
                                                ['edit', uiText("编辑")],
                                                ['inspect', uiText("查看")],
                                                ['files', uiText("文件管理")],
                                                ['convert', uiText("格式转换")],
                                                ['verify', uiText("校验")],
                                                ['device', uiText("设备")],
                                                ['utility', uiText("辅助工具")],
                                            ]).get(k) || k,
                                    )
                                    .join('、') || uiText('未声明')}
                                <br />
                                {uiText("声明的权限")} {m.permissions?.join('、') || uiText('未声明')}
                                <br />
                                {uiText("运行方式")} {m.ui === 'editor'
                                    ? uiText("标准编辑器")
                                    : m.ui === 'form'
                                      ? uiText("内置表单")
                                      : uiText("内嵌网页")}{' '}
                                · {m.language || uiText('未知语言')}
                                <p>{uiText("这些声明用于说明用途，系统不会据此限制本地进程的权限。")}</p>
                            </div>
                            <h3>{uiText("本机历史版本")}</h3>
                            {!meta?.revisions?.length ? (
                                <p>{uiText("更新后，旧版本将在这里保留。")}</p>
                            ) : (
                                meta.revisions.map((v) => (
                                    <div className="xc-line" key={v.key}>
                                        <span>v{v.version}</span>
                                        <button
                                            className="btn sm"
                                            disabled={busy || m.pinned || m.running}
                                            onClick={async () => {
                                                if (await confirmAction({title:uiText("切换模块版本？"),message:uiText("切换到 v")+v.version+uiText("。当前版本也会保留，模块数据继续共用。"),confirmText:uiText("切换版本")}))
                                                    void manage('rollback', v.key);
                                            }}
                                        >
                                            {uiText("切换版本")}</button>
                                    </div>
                                ))
                            )}
                            <details>
                                <summary>{uiText("独立设置与开发调试")}</summary>
                                <p>
                                    {uiText("模块可通过 XCSAVE_MODULE_CONFIG 读取以下\n                                    JSON，留空对象表示默认配置。请勿填写密码或密钥。")}</p>
                                <textarea
                                    rows={4}
                                    value={config}
                                    onChange={(e) => setConfig(e.target.value)}
                                    spellCheck={false}
                                />
                                <div className="xc-line">
                                    <button
                                        className="btn sm"
                                        disabled={busy || m.running || !meta}
                                        onClick={() => manage('config', config)}
                                    >
                                        {uiText("保存设置")}</button>
                                    <button
                                        className="btn sm"
                                        disabled={busy}
                                        onClick={() => manage('folder')}
                                    >
                                        {uiText("打开模块目录")}</button>
                                    <button className="btn sm" disabled={busy} onClick={() => window.dispatchEvent(new Event('xc:logs'))}>
                                        {uiText("查看运行日志")}</button>
                                </div>
                            </details>
                            {remove ? (
                                <div className="xc-box">
                                    <p>{uiText("将移除模块和全部本机历史版本，游戏备份会保留。")}</p>
                                    <label>
                                        <input
                                            type="checkbox"
                                            checked={keep}
                                            onChange={(e) => setKeep(e.target.checked)}
                                        />{' '}
                                        {uiText("保留此模块的数据和设置")}</label>
                                    <div className="xc-line">
                                        <button disabled={busy} className="btn sm" onClick={() => ask(false)}>
                                            {uiText("取消")}</button>
                                        <button
                                            disabled={busy || m.running || m.pinned}
                                            className="btn sm"
                                            onClick={() => manage('uninstall', keep ? 'keep' : 'clean')}
                                        >
                                            {uiText("确认卸载")}</button>
                                    </div>
                                </div>
                            ) : (
                                <button
                                    className="btn sm"
                                    disabled={busy || m.pinned || m.running || !meta}
                                    onClick={() => ask(true)}
                                >
                                    {uiText("卸载模块")}</button>
                            )}
                        </>
                    ) : (
                        <div className="xc-empty">{uiText("安装模块后可管理权限说明、版本和设置。")}</div>
                    )}
                </main>
            </div>
        </Panel>
    );
}

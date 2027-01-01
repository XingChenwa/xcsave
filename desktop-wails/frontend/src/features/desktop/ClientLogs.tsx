import {language, uiText} from '../../i18n';
import {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {Select} from '../../components/Select';
import {SearchHighlight} from '../../components/SearchHighlight';
import {cleanError} from '../../lib/format';
import {Panel} from './Tools';
import './client-logs.css';

export type ClientLogEntry = {
    time: string; version: string; build: string;
    platform?: string; arch?: string;
    level: string; source: string; message: string; detail: string; category?:string; provider?:string; durationMs?:number; httpStatus?:number; event?:string;
};
export type ClientLogSnapshot = {
    saving: boolean; warning: string; revision: number; entries: ClientLogEntry[];
};
export const logSources: Record<string, string> = {
    get network(){return uiText('局域网访问');},
    get app() { return uiText("客户端异常"); }, get pair() { return uiText("主机配对"); }, get download() { return uiText("存档下载"); }, get decrypt() { return uiText("存档解密"); },
    get service() { return uiText("存档服务"); }, get library() { return uiText("存档库"); }, get workspace() { return uiText("工作区"); }, get module() { return uiText("模块"); }, get return() { return uiText("传回主机"); }, get update() { return uiText("软件更新"); },
};
const levels: Record<string, string> = {get info() { return uiText("信息"); }, get warn() { return uiText("提醒"); }, get error() { return uiText("错误"); }};

export function filterClientLogs(entries: ClientLogEntry[], query: string, level: string, source: string) {
    const words = query.normalize('NFKC').toLowerCase().trim().split(/\s+/).filter(Boolean);
    return entries.filter(e => (!level || e.level === level) && (!source || e.source === source) &&
        words.every(word => [e.message, e.detail, e.version, e.build, e.time, e.source, e.category||'', e.provider||'']
            .join(' ').normalize('NFKC').toLowerCase().includes(word))).slice().reverse();
}

function useClientLogs(bridged: boolean, live: boolean) {
    const [snapshot, setSnapshot] = useState<ClientLogSnapshot | null>(null);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(bridged);
    const revision = useRef(0);
    const pending = useRef<Promise<void> | null>(null);
    const alive = useRef(false);
    const refresh = useCallback(async () => {
        if (!bridged || !alive.current) return;
        while (pending.current) await pending.current;
        if (!alive.current) return;
        const request = (async () => {
            try {
                const value = await backend.clientLogs(revision.current);
                if (alive.current) {
                    if (value) {
                        revision.current = value.revision;
                        setSnapshot({...value, entries: value.entries ?? []});
                    }
                    setError('');
                }
            } catch (e) {
                if (alive.current) setError(cleanError(e));
            } finally {
                if (alive.current) setLoading(false);
            }
        })();
        pending.current = request;
        try {await request;}
        finally {if (pending.current === request) pending.current = null;}
    }, [bridged]);
    useEffect(() => {
        alive.current = true;
        void refresh();
        const changed = () => void refresh();
        window.addEventListener('xc:log-settings', changed);
        const timer = live ? window.setInterval(() => {if (!document.hidden) void refresh();}, 1500) : undefined;
        return () => {
            alive.current = false;
            window.clearInterval(timer);
            window.removeEventListener('xc:log-settings', changed);
        };
    }, [refresh, live]);
    return {snapshot, error, loading, refresh};
}

function SavingControl({saving, disabled, change}: {saving: boolean; disabled: boolean; change: (save: boolean) => Promise<void>}) {
    const [wanted, setWanted] = useState<boolean | null>(null);
    return <div className="xc-log-consent">
        <label>
            <input type="checkbox" checked={wanted ?? saving} disabled={disabled || wanted !== null} onChange={e => {
                const next = e.target.checked;
                setWanted(next);
                void change(next).finally(() => setWanted(null));
            }}/>
            <span>{uiText("保存日志到本机")}</span>
        </label>
        <p>{wanted !== null ? uiText("正在保存日志偏好…") : saving ? uiText("已开启。日志自动轮换，重新打开应用也能查看。") :
            uiText("未开启。本次记录仅保留在内存中，退出后清除。之前保存的日志可手动清空。")}</p>
    </div>;
}

export function ClientLogSettings({bridged}: {bridged: boolean}) {
    const {snapshot, error, refresh} = useClientLogs(bridged, false);
    const [busy, setBusy] = useState(false);
    const [actionError, setError] = useState('');
    async function change(save: boolean) {
        setBusy(true); setError('');
        try {
            await backend.setSaveLogs(save);
            await refresh();
            window.dispatchEvent(new Event('xc:log-settings'));
        } catch (e) {setError(cleanError(e));}
        finally {setBusy(false);}
    }
    return <section className="studio-card settings-card xc-log-settings">
        <div className="studio-section-head"><h2>{uiText("客户端日志")}</h2><Icon name="file" size={19}/></div>
        <p className="settings-hint">{uiText("查看配对、下载、解密、模块和更新的处理记录，导出日志以协助排查问题。")}</p>
        <SavingControl saving={snapshot?.saving ?? false} disabled={!snapshot || busy} change={change}/>
        <button type="button" className="btn soft" disabled={!bridged}
            onClick={() => window.dispatchEvent(new Event('xc:logs'))}>
            <Icon name="list" size={16}/>{uiText("查看日志")}</button>
        {!bridged && <p className="settings-hint">{uiText("请在桌面客户端查看日志。")}</p>}
        {(actionError || error || snapshot?.warning) && <p className="xc-log-warning" role="alert">{actionError || error || snapshot?.warning}</p>}
    </section>;
}

export function ClientLogs({bridged, close}: {bridged: boolean; close: () => void}) {
    const [live, setLive] = useState(true);
    const {snapshot, error, loading, refresh} = useClientLogs(bridged, live);
    const [query, setQuery] = useState('');
    const [level, setLevel] = useState('');
    const [source, setSource] = useState('');
    const [category,setCategory]=useState('');
    const [provider,setProvider]=useState('');
    const [limit, setLimit] = useState(80);
    const [busy, setBusy] = useState(false);
    const [confirm, setConfirm] = useState(false);
    const [notice, setNotice] = useState('');
    const [actionError, setActionError] = useState('');
    const entries = snapshot?.entries ?? [];
    const filtered = useMemo(() => filterClientLogs(entries, query, level, source).filter(e=>(!category||e.category===category)&&(!provider||e.provider===provider)), [entries, query, level, source,category,provider]);
    useEffect(() => {setLimit(80);}, [query, level, source,category,provider]);
    async function run(action: () => Promise<string>) {
        if (busy) return;
        setBusy(true); setNotice(''); setActionError('');
        try {
            setNotice(await action());
            await refresh();
            window.dispatchEvent(new Event('xc:log-settings'));
        } catch (e) {setActionError(cleanError(e));}
        finally {setBusy(false);}
    }
    return <Panel title={uiText("客户端日志")} sub="本机运行记录与诊断信息" wide busy={busy} close={close}>
        <div className="xc-logs">
            <div className="xc-log-top">
                <span className={'xc-log-status' + (live ? ' is-live' : '')}>
                    <i/>{live ? uiText("实时记录") : uiText("已暂停刷新")}
                </span>
                <span className="xc-log-count">{uiText("最近")} {entries.length.toLocaleString()} {uiText("条")}</span>
                <div className="xc-log-actions">
                    <button type="button" className="btn sm" onClick={() => setLive(!live)} disabled={!bridged}>
                        {live ? uiText("暂停刷新") : uiText("继续刷新")}
                    </button>
                    <button type="button" className="btn sm" disabled={!bridged || busy} aria-label={uiText("刷新日志")} onClick={() => void refresh()}>
                        <Icon name="refresh" size={15}/>
                    </button>
                    <button type="button" className="btn sm" disabled={!filtered.length || busy}
                        onClick={() => void run(async () => (await backend.exportFilteredClientLogs({category,provider,source,level,query})) ? uiText("诊断日志已导出") : '')}>
                        <Icon name="download" size={15}/>{uiText("导出日志")}</button>
                    <button type="button" className="btn sm" disabled={!snapshot || busy} onClick={() => setConfirm(!confirm)}>{uiText("清空")}</button>
                </div>
            </div>
            <div className="xc-log-filters">
                <div className="xc-log-search">
                    <Icon name="search" size={17}/>
                    <input aria-label={uiText("搜索日志")} placeholder={uiText("搜索记录、诊断编号或版本…")} value={query}
                        onChange={e => setQuery(e.target.value)} autoComplete="off" spellCheck={false}/>
                    {query && <button type="button" aria-label={uiText("清除搜索")} onClick={() => setQuery('')}><Icon name="x" size={14}/></button>}
                </div>
                <Select label={uiText('问题分类')} value={category} onChange={value=>{setCategory(value);setSource('');setProvider('');}} options={[
                    {value:'',label:uiText('全部问题')},{value:'save-service',label:uiText('存档服务问题')},{value:'client',label:uiText('客户端问题')},{value:'transfer',label:uiText('PS5 传输问题')},{value:'workspace',label:uiText('存档与模块问题')},
                ]}/>
                <Select label={uiText('存档服务')} value={provider} onChange={setProvider} disabled={!!category&&category!=='save-service'} options={[{value:'',label:uiText('全部服务')},{value:'moon',label:'SaveNexus(CN)'},{value:'garlic',label:'GarlicSaves'}]}/>
                <Select label={uiText("日志类型")} value={level} onChange={setLevel} options={[
                    {value: '', label: uiText("全部类型")}, ...Object.entries(levels).map(([value, label]) => ({value, label})),
                ]}/>
                <Select label={uiText("日志来源")} value={source} onChange={setSource} options={[
                    {value: '', label: uiText("全部来源")}, ...Object.entries(logSources).map(([value, label]) => ({value, label})),
                ]}/>
            </div>
            {confirm && <div className="xc-log-confirm" role="alert">
                <span>{uiText("清空当前记录及本机已保存的日志？之后产生的新记录会继续显示。")}</span>
                <button type="button" className="btn sm" disabled={busy} onClick={() => setConfirm(false)}>{uiText("取消")}</button>
                <button type="button" className="btn sm primary" disabled={busy} onClick={() => void run(async () => {
                    await backend.clearClientLogs(); setConfirm(false); return uiText("当前记录及本机日志已清空");
                })}>{uiText("确认清空")}</button>
            </div>}
            {(actionError || error || snapshot?.warning) && <p role="alert" className="xc-log-warning">{actionError || error || snapshot?.warning}</p>}
            {notice && <p role="status" className="xc-log-notice">{notice}</p>}
            <div className="xc-log-table-head" aria-hidden="true"><span>{uiText("时间 / 版本")}</span><span>{uiText("来源")}</span><span>{uiText("记录")}</span></div>
            <div className="xc-log-list" aria-label={uiText("日志记录")} aria-busy={loading}>
                {filtered.slice(0, limit).map(entry => <article className="xc-log-entry"
                    key={entry.time + entry.source + entry.message} data-level={entry.level}>
                    <div className="xc-log-time"><time dateTime={entry.time}>{new Date(entry.time).toLocaleString(language, {
                        month:'2-digit', day:'2-digit', hour:'2-digit', minute:'2-digit', second:'2-digit', hour12:false,
                    })}</time><small>v{entry.version} · {entry.build}</small></div>
                    <span className="xc-log-source">{logSources[entry.source] || entry.source}</span>
                    <div className="xc-log-message">
                        <div><span className="xc-log-level">{levels[entry.level] || entry.level}</span>
                            <SearchHighlight text={entry.message} tokens={query.trim().split(/\s+/).filter(Boolean)}/></div>
                        {entry.detail && <p className="xc-log-detail"><SearchHighlight text={entry.detail} tokens={query.trim().split(/\s+/).filter(Boolean)}/></p>}
                    </div>
                </article>)}
                {!filtered.length && <div className="xc-log-empty"><Icon name="file" size={28}/>
                    <strong>{loading ? uiText("正在读取日志…") : entries.length ? uiText("没有匹配的记录") : uiText("暂无诊断记录")}</strong>
                    <span>{entries.length ? uiText("试试调整关键词或筛选条件。") : uiText("操作失败或需要诊断时，相关记录会显示在这里。")}</span>
                </div>}
                {filtered.length > limit && <button type="button" className="xc-log-more" onClick={() => setLimit(n => n + 80)}>
                    {uiText("加载更多 · 还有")} {filtered.length - limit} {uiText("条")}</button>}
            </div>
            <div className="xc-log-bottom">
                <SavingControl saving={snapshot?.saving ?? false} disabled={!snapshot || busy}
                    change={save => run(async () => {await backend.setSaveLogs(save); return save ? uiText("已开始保存此后产生的日志") : uiText("已停止保存新日志");})}/>
                <p><Icon name="shield" size={14}/>{uiText("最多显示最近 1,000 条。导出仅包含当前筛选的记录。日志不自动上传。")}</p>
            </div>
        </div>
    </Panel>;
}

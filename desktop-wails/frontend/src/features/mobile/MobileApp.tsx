import {lazy, Suspense, useCallback, useEffect, useRef, useState} from 'react';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {useAccount} from '../../hooks/useAccount';
import {HostStateProvider} from '../../hooks/HostStateProvider';
import {usePS5Backups} from '../../hooks/usePS5Backups';
import {useTheme} from '../../hooks/useTheme';
import {cleanError, prettySize, formatDateTime} from '../../lib/format';
import {openLink, website} from '../../lib/links';
import {platform} from '../../lib/platform';
import {AccountAccess, useAccess} from '../../pages/LoginPage';
import type {AppMeta, MobileDocument, PS5Backup} from '../../types';
import {MobileAuthDialog, MobileSheet} from './MobileAuthDialog';
import {MobileModulesPage} from './MobileModulesPage';
import './mobile-app.css';

const DevicesPage = lazy(async () => ({default:(await import('../../pages/DevicesPage')).DevicesPage}));
type Tab = 'home' | 'saves' | 'modules' | 'devices' | 'account';
type Entry = {id: string; name: string; size: number; createdAt: number; document?: MobileDocument; backup?: PS5Backup};
const tabs = [{id:'home', name:'首页', icon:'home'}, {id:'saves', name:'存档', icon:'folder'}, {id:'modules', name:'模块', icon:'sliders'}, {id:'devices', name:'设备', icon:'console'}, {id:'account', name:'我的', icon:'user'}] as const;
const titles: Record<Tab, string> = {home:'随身存档库', saves:'我的存档', modules:'游戏模块', devices:'连接设备', account:'我的'};
const agreementKey = 'xcsave:mobile:agreement:2026-12-25';

export default function MobileApp() {
    const [bridge, setBridge] = useState(false);
    const [meta, setMeta] = useState<AppMeta>();
    const [accepted, setAccepted] = useState<boolean>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const theme = useTheme();
    useEffect(() => {
        let stop = false;
        void (async () => {
            try {
                const [info, agreed] = await Promise.all([backend.appInfo(), backend.agreementAccepted()]);
                if (!stop) {setBridge(true); setMeta(info); setAccepted(agreed);}
            } catch (e) {
                if (stop) return;
                if ((window as Window & {_wails?: {environment?: unknown}})._wails?.environment) {
                    setError('无法打开应用，请重新启动：' + cleanError(e));
                } else {
                    try {setAccepted(localStorage.getItem(agreementKey) === 'accepted');} catch {setAccepted(false);}
                }
            }
        })();
        return () => {stop = true;};
    }, []);
    async function accept() {
        setBusy(true); setError('');
        try {
            if (bridge) await backend.acceptAgreement();
            else {try {localStorage.setItem(agreementKey, 'accepted');} catch { /* Preview may be ephemeral. */ }}
            setAccepted(true);
        } catch (e) {setError(cleanError(e));}
        finally {setBusy(false);}
    }
    if (accepted === undefined) return <div className="m-boot" role={error ? 'alert' : 'status'}><img src="/brand-icon.png" alt=""/><strong>xcsave</strong><p>{error || '正在打开存档库…'}</p></div>;
    if (!accepted) return <div className="m-welcome">
        <div className="m-welcome-brand"><img src="/brand-icon.png" alt=""/><b>xcsave</b><span>{platform === 'ios' ? 'iOS' : 'Android'}</span></div>
        <div className="m-welcome-art" aria-hidden="true"><Icon name="folder" size={78}/><span><Icon name="check" size={23}/></span></div>
        <small>YOUR PROGRESS, WITH YOU.</small><h1>你的存档，<br/>随身同行。</h1><p>导入、整理与导出游戏存档。<br/>从手机出发，保存每一段游戏时光。</p>
        <div className="m-welcome-notes"><p><Icon name="shield" size={19}/>只访问你选择的文件，不读取其他应用私有目录。</p><p><Icon name="user" size={19}/>本地功能无需账号，在线服务支持邮箱注册登录。</p><p><Icon name="info" size={19}/>请仅处理有权使用的存档，操作前保留原始备份。</p></div>
        {error && <p className="m-error" role="alert">{error}</p>}
        <button className="m-primary" disabled={busy} onClick={() => void accept()}>{busy ? '正在准备…' : '同意并开始使用'}<Icon name="arrow-right" size={19}/></button>
        <p className="m-welcome-legal">继续即表示你已阅读并同意<br/><button onClick={() => void openLink(website + '/terms', bridge)}>服务条款</button>与<button onClick={() => void openLink(website + '/privacy', bridge)}>隐私政策</button></p>
    </div>;
    return <HostStateProvider enabled={bridge}><MobileWorkspace bridge={bridge} meta={meta} theme={theme}/></HostStateProvider>;
}

function MobileWorkspace({bridge, meta, theme}: {bridge: boolean; meta?: AppMeta; theme: ReturnType<typeof useTheme>}) {
    const account = useAccount(bridge);
    return <AccountAccess account={account} enabled={bridge}><MobileContent bridge={bridge} meta={meta} account={account} theme={theme}/></AccountAccess>;
}

function MobileContent({bridge, meta, account, theme}: {bridge: boolean; meta?: AppMeta; account: ReturnType<typeof useAccount>; theme: ReturnType<typeof useTheme>}) {
    const {requireLogin} = useAccess();
    const backups = usePS5Backups();
    const [tab, setTab] = useState<Tab>('home');
    const [docs, setDocs] = useState<MobileDocument[]>([]);
    const [loading, setLoading] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [notice, setNotice] = useState('');
    const [query, setQuery] = useState('');
    const [filter, setFilter] = useState<'all' | 'files' | 'ps5'>('all');
    const [detail, setDetail] = useState<Entry>();
    const [confirmRemove, setConfirmRemove] = useState(false);
    const [dialog, setDialog] = useState<'privacy' | 'delete' | 'logout'>();
    const [devicesStarted, startDevices] = useState(false);
    const [moduleTitle, setModuleTitle] = useState('');
    const openModules = useCallback(() => setTab('modules'), []);
    const sequence = useRef(0);
    const operationBusy = useRef(false);
    const main = useRef<HTMLElement>(null);
    const refresh = useCallback(async () => {
        if (!bridge) return;
        const request = ++sequence.current;
        setLoading(true);
        try {const rows = await backend.mobileDocuments(); if (sequence.current === request) {setDocs(rows || []); setError('');}}
        catch (e) {if (sequence.current === request) setError(cleanError(e));}
        finally {if (sequence.current === request) setLoading(false);}
    }, [bridge]);
    useEffect(() => {
        void refresh();
        const onFocus = () => void refresh();
        window.addEventListener('focus', onFocus);
        return () => {sequence.current++; window.removeEventListener('focus', onFocus);};
    }, [refresh]);
    useEffect(() => {main.current?.scrollTo({top:0});}, [tab]);
    useEffect(() => {if (!notice) return; const t = window.setTimeout(() => setNotice(''), 5000); return () => window.clearTimeout(t);}, [notice]);
    function navigate(next: Tab) {setTab(next); setDetail(undefined); setConfirmRemove(false); setError('');}
    async function run(action: () => Promise<void>) {
        if (operationBusy.current) return;
        operationBusy.current = true; setBusy(true); setError('');
        try {await action();}
        catch (e) {setError(cleanError(e));}
        finally {operationBusy.current = false; setBusy(false);}
    }
    async function importFile() {
        if (!bridge) return;
        await run(async () => {
            const doc = await backend.importMobileDocument();
            if (!doc) return;
            setTab('saves'); setFilter('all'); setQuery(''); await refresh(); setNotice('存档已导入，原始文件保留。');
        });
    }
    const entries: Entry[] = [
        ...docs.map(document => ({...document, createdAt:createdMillis(document.createdAt), document})),
        ...backups.backups.filter(b => /^(ps4|ps5)$/i.test(b.platform || 'ps5')).map(backup => ({id:`ps5:${backup.id}`, name:backup.titleName || backup.titleId || 'PlayStation 存档', size:backup.size, createdAt:createdMillis(backup.createdAt), backup})),
    ].sort((a,b) => b.createdAt - a.createdAt);
    const visible = entries.filter(e => (filter === 'all' || (filter === 'files' ? e.document : e.backup)) && `${e.name} ${e.backup?.titleId || ''}`.toLowerCase().includes(query.toLowerCase().trim()));
    const user = account.status?.signedIn ? account.status.user : undefined;
    const date = new Intl.DateTimeFormat('zh-CN', {month:'long', day:'numeric', weekday:'long'}).format(new Date());
    function select(entry: Entry) {setDetail(entry); setConfirmRemove(false); setError('');}
    function row(entry: Entry) {
        return <button className="m-save-row" key={entry.id} onClick={() => select(entry)} aria-label={`查看 ${entry.name}`}>
            <span className={`m-file-icon ${entry.backup ? 'is-console' : ''}`}><Icon name={entry.backup ? 'console' : 'file'} size={24}/></span>
            <span className="m-save-copy"><strong>{entry.name}</strong><small>{entry.backup ? entry.backup.titleId || 'PS5 备份' : extension(entry.name)}<i/> {prettySize(entry.size)}</small></span><Icon name="chevron-right" size={18}/>
        </button>;
    }
    return <div className="mobile-app">
        <header className="m-topbar"><a className="m-brand" href="#home" onClick={e => {e.preventDefault(); navigate('home');}} aria-label="xcsave 首页"><img src="/brand-icon.png" alt=""/><b>xcsave</b></a>
            <button className="m-avatar" aria-label="打开我的账号" onClick={() => navigate('account')}>{user?.name?.slice(0,1) || <Icon name="user" size={20}/>}</button>
        </header>
        <main ref={main} className="m-main" id="mobile-main">
            {!bridge && <p className="m-preview" role="status">当前为界面预览。请在安装后的应用中使用文件和账号功能。</p>}
            <div className="m-page-heading"><div><p>{tab === 'home' ? date : tab === 'saves' ? '每一份进度，都在这里' : tab === 'modules' ? '选择游戏，打开存档副本' : tab === 'devices' ? '手机与主机，轻松连接' : '让一切，按你的习惯来'}</p><h1>{titles[tab]}</h1></div>{tab === 'saves' && <button className="m-icon-button" aria-label="刷新存档" disabled={loading || busy || !bridge} onClick={() => {void refresh(); void backups.refresh();}}><Icon name="refresh" size={21}/></button>}</div>
            {error && !detail && !dialog && <p className="m-error" role="alert">{error}</p>}
            {tab === 'home' && <>
                <section className="m-hero"><span className="m-eyebrow"><span/> YOUR SAVE SPACE</span><h2>精彩进度，<br/>好好保存。</h2><p>游戏可以暂停，回忆随时继续。</p><div className="m-hero-folder" aria-hidden="true"><Icon name="folder" size={75}/><span><Icon name="check" size={18}/></span></div><span className="m-local-pill"><Icon name="shield" size={13}/>存档保存在本机</span></section>
                <div className="m-quick-actions"><button disabled={!bridge || busy} onClick={() => void importFile()}><span><Icon name="plus" size={25}/></span><strong>导入存档</strong><small>从“文件”中选择</small></button><button onClick={() => navigate('devices')}><span><Icon name="console" size={25}/></span><strong>连接 PS5</strong><small>发现局域网中的主机</small></button></div>
                <div className="m-overview"><div><b>{entries.length}<small>份</small></b><span>本机存档</span></div><div><b>{new Set(entries.map(e => e.backup?.titleId).filter(Boolean)).size}<small>款</small></b><span>主机游戏</span></div><div><b>{prettySize(entries.reduce((n,e) => n + e.size, 0))}</b><span>存档占用</span></div></div>
                <div className="m-section-heading"><h2>最近的存档</h2><button onClick={() => navigate('saves')}>查看全部<Icon name="chevron-right" size={15}/></button></div>
                {loading ? <p className="m-muted" role="status">正在读取存档…</p> : entries.length ? <div className="m-save-list">{entries.slice(0,3).map(row)}</div> : <Empty title="第一份存档，从这里开始" text="导入文件后，就可以在手机上整理和导出。"/>}
                <div className="m-tip"><Icon name="info" size={18}/><p>保留一份原始备份，安心体验每一次操作。<span>本地导入不会自动上传存档。</span></p></div>
            </>}
            {tab === 'saves' && <>
                <label className="m-search"><Icon name="search" size={19}/><input aria-label="搜索存档" placeholder="搜索存档名称或游戏编号" value={query} onChange={e => setQuery(e.target.value)}/>{query && <button className="m-icon-button" aria-label="清空搜索" onClick={() => setQuery('')}><Icon name="x" size={16}/></button>}</label>
                <div className="m-filter-row"><div className="m-chips">{([['all','全部'],['files','已导入'],['ps5','主机备份']] as const).map(([key,label]) => <button key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>{label}</button>)}</div><span>{visible.length} 份</span></div>
                {backups.error && <p className="m-error" role="alert">{backups.error}</p>}
                {loading ? <p className="m-muted" role="status">正在读取存档…</p> : visible.length ? <div className="m-save-list">{visible.map(row)}</div> : <Empty title={query ? '没有找到匹配的存档' : '这里还没有存档'} text={query ? '试试其他名称，或清空搜索条件。' : '通过系统文件选择器导入，或者在设备页管理主机备份。'}/>}
                <button className="m-primary m-import-button" disabled={!bridge || busy} onClick={() => void importFile()}><Icon name="plus" size={20}/>{busy ? '正在处理…' : '导入存档文件'}</button>
                <p className="m-centered-note">最大 512 MB · 保留原始文件 · 无需登录</p>
            </>}
            <MobileModulesPage bridge={bridge} active={tab === 'modules'} backups={backups} titleId={moduleTitle} onClearTitle={() => setModuleTitle('')} onOpen={openModules} onDevices={() => navigate('devices')}/>
            {tab === 'devices' && <>
                <section className="m-device-intro"><span className="m-device-symbol"><Icon name="console" size={44}/></span><h2>连接你的 PlayStation 5</h2><p>让手机和 PS5 连接到同一 Wi-Fi。<br/>搜索时会使用本地网络，仅连接你选择的主机。</p><div className="m-device-steps"><span><b>1</b>连接同一网络</span><span><b>2</b>选择主机</span><span><b>3</b>按提示配对</span></div>{!devicesStarted && <button className="m-primary" disabled={!bridge} onClick={() => startDevices(true)}><Icon name="search" size={19}/>开始搜索主机</button>}</section>
                {devicesStarted && <div className="m-device-workflow"><Suspense fallback={<p role="status">正在打开设备管理…</p>}><DevicesPage bridged={bridge} onNavigate={route => {if (route.name === 'saves') navigate('saves');}}
                    onOpenRawWorkspace={() => {navigate('saves'); void backups.refresh(); setNotice('主机工作区已准备好，可在存档页查看。');}}
                    onOpenImported={() => {navigate('saves'); void backups.refresh();}}/></Suspense></div>}
                <div className="m-tip"><Icon name="shield" size={18}/><p>文件访问由你掌控。<span>仅访问应用内与主动选择的存档，原始文件由你保留。</span></p></div>
            </>}
            {tab === 'account' && <>
                <section className="m-account-card"><span className="m-account-avatar">{user?.name?.slice(0,1) || <Icon name="user" size={30}/>}</span><div><h2>{user?.name || '欢迎，玩家'}</h2><p>{user?.email || '登录后，管理你的 xcsave 账号'}</p>{user && <small>ID {user.id}</small>}</div>{!user && <div className="m-account-actions"><button className="m-primary" disabled={!bridge || account.checking} onClick={() => void requireLogin('登录 xcsave')}>邮箱登录</button><button className="m-secondary" disabled={!bridge || account.checking} onClick={() => void requireLogin('注册 xcsave')}>注册账号</button></div>}</section>
                {account.status?.error && <p className="m-error" role="alert">{account.status.error}</p>}
                <h2 className="m-group-title">使用偏好</h2><section className="m-settings-group"><div className="m-setting-label"><Icon name="palette" size={20}/><span>外观</span><small>随心切换，舒适阅读</small></div><div className="m-segment">{(['system','light','dark'] as const).map(mode => <button key={mode} aria-pressed={theme.mode === mode} onClick={() => theme.setMode(mode)}>{{system:'跟随系统',light:'浅色',dark:'深色'}[mode]}</button>)}</div></section>
                <h2 className="m-group-title">隐私与支持</h2><section className="m-settings-group m-settings-links">
                    <button onClick={() => setDialog('privacy')}><Icon name="shield" size={20}/><span>隐私与数据</span><Icon name="chevron-right" size={17}/></button>
                    <button onClick={() => void run(() => openLink(website + '/terms', bridge))}><Icon name="file" size={20}/><span>服务条款</span><Icon name="chevron-right" size={17}/></button>
                    <button onClick={() => void run(() => openLink(website + '/privacy', bridge))}><Icon name="lock" size={20}/><span>隐私政策</span><Icon name="chevron-right" size={17}/></button>
                </section>
                {user && <><h2 className="m-group-title">账号管理</h2><section className="m-settings-group m-settings-links"><button onClick={() => setDialog('logout')}><Icon name="power" size={20}/><span>退出登录</span><Icon name="chevron-right" size={17}/></button><button className="m-danger-text" onClick={() => setDialog('delete')}><Icon name="trash" size={20}/><span>注销账号</span><Icon name="chevron-right" size={17}/></button></section></>}
                <p className="m-about"><b>xcsave</b><span>{platform === 'ios' ? 'iOS' : 'Android'} {meta?.version ? `· v${meta.version} (${meta.build})` : '· 界面预览'}</span><span>你的进度，值得被珍藏。</span></p>
            </>}
        </main>
        <nav className="m-bottom-nav" aria-label="主要导航">{tabs.map(item => <button key={item.id} aria-current={tab === item.id ? 'page' : undefined} onClick={() => navigate(item.id)}><span><Icon name={item.icon} size={23}/></span><b>{item.name}</b></button>)}</nav>
        {notice && <div className="m-toast" role="status"><Icon name="check-circle" size={19}/><span>{notice}</span><button className="m-icon-button" aria-label="关闭提示" onClick={() => setNotice('')}><Icon name="x" size={16}/></button></div>}
        {detail && <MobileSheet title="存档详情" busy={busy} onClose={() => {setDetail(undefined); setError('');}}>
            <div className="m-detail-title"><span className="m-file-icon"><Icon name={detail.document ? 'file' : 'console'} size={28}/></span><h3>{detail.name}</h3></div>
            <dl className="m-detail-meta"><div><dt>来源</dt><dd>{detail.document ? '系统文件导入' : 'PlayStation 主机备份'}</dd></div><div><dt>大小</dt><dd>{prettySize(detail.size)}</dd></div><div><dt>保存日期</dt><dd>{detail.createdAt ? formatDateTime(detail.createdAt) : '未记录'}</dd></div><div><dt>保存位置</dt><dd>此设备 · xcsave 应用内</dd></div></dl>
            {error && <p className="m-error" role="alert">{error}</p>}
            <button className="m-primary" disabled={busy || (!detail.document && !detail.backup?.workspacePath)} onClick={() => void run(async () => {
                const done = detail.document ? await backend.exportMobileDocument(detail.document.id) : await backend.exportMobilePS5Backup(detail.backup!.id);
                if (done) setNotice('已打开系统导出面板，请选择保存位置。');
            })}><Icon name="upload" size={19}/>{busy ? '正在处理…' : '导出 / 分享存档'}</button>
            <p className="m-small">在系统面板中选择保存位置；iOS 可选择“存储到文件”。</p>
            {detail.document && <button className="m-secondary" disabled={busy} onClick={() => void run(async () => {const imported = await backend.importMobilePS5Document(detail.document!.id); if (!imported) return; await backups.refresh(); setModuleTitle(imported.titleId); navigate('modules'); setNotice('主机备份已导入，请选择匹配的游戏模块。');})}>作为主机备份打开<Icon name="sliders" size={18}/></button>}
            {detail.backup && <button className="m-secondary" onClick={() => {setModuleTitle(detail.backup!.titleId); navigate('modules');}}>查找此游戏的编辑模块<Icon name="sliders" size={18}/></button>}
            {!detail.document && !detail.backup?.workspacePath && <p className="m-small">此备份暂无可导出的工作区，请在设备页查看。</p>}
            {detail.document && <>{confirmRemove && <p className="m-error">确定删除此设备中的存档副本？原始文件不受影响，此操作无法撤销。</p>}<button className="m-secondary m-danger-text" disabled={busy} onClick={() => {
                if (!confirmRemove) {setConfirmRemove(true); return;}
                void run(async () => {await backend.removeMobileDocument(detail.document!.id); setDetail(undefined); await refresh(); setNotice('本机存档副本已删除。');});
            }}>{confirmRemove ? '确认永久删除本机副本' : '删除本机副本'}</button>{confirmRemove && <button className="m-text-button" disabled={busy} onClick={() => setConfirmRemove(false)}>取消删除</button>}</>}
        </MobileSheet>}
        {dialog === 'privacy' && <MobileSheet title="隐私与数据" onClose={() => setDialog(undefined)}><div className="m-policy-copy"><h3>你的文件，由你选择</h3><p>仅访问你在系统文件选择器中选择的文件。导入会创建本机副本，不自动上传。本地整理和导出无需注册，也不需要 Root 或越狱。</p><h3>邮箱只用于账号服务</h3><p>手机账号支持邮箱密码或验证码登录。官网与桌面端保留杂鱼授权，官网可设置手机登录密码。注册、重置密码及敏感操作通过邮箱验证。应用不保存密码，会话凭据保存在系统安全存储中。注册不会自动订阅营销邮件。</p><h3>随时管理与删除</h3><p>存档副本可在存档详情中删除。登录后，在“我的 → 账号管理 → 注销账号”验证邮箱，即可永久删除账号与在线个人数据。本机存档由你单独管理。</p></div><button className="m-primary" onClick={() => {setDialog(undefined); void run(() => openLink(website + '/privacy', bridge));}}>查看完整隐私政策</button></MobileSheet>}
        {dialog === 'logout' && <MobileSheet title="退出登录" busy={busy} onClose={() => setDialog(undefined)}><p className="m-muted">退出后仍可使用本地存档。下次可以通过邮箱验证码重新登录。</p>{error && <p className="m-error" role="alert">{error}</p>}<button className="m-primary" disabled={busy} onClick={() => void run(async () => {if (!(await account.logout())) throw new Error('未能退出登录，请重试'); setDialog(undefined); setNotice('已退出登录。');})}>确认退出</button></MobileSheet>}
        {dialog === 'delete' && user && <MobileAuthDialog initialMode="delete" email={user.email} bridged={bridge} onClose={() => setDialog(undefined)} onSubmit={async (challenge, code) => {await account.deleteAccount(challenge, code); setDialog(undefined); setNotice('账号和在线个人数据已删除。');}}/>}
    </div>;
}

function Empty({title, text}: {title: string; text: string}) {return <div className="m-empty"><span><Icon name="folder" size={33}/></span><h3>{title}</h3><p>{text}</p></div>;}
function extension(name: string) {const value = name.includes('.') ? name.split('.').pop() : ''; return value ? `${value.toUpperCase()} 文件` : '存档文件';}
function createdMillis(timestamp: number) {return timestamp < 10_000_000_000 ? timestamp * 1000 : timestamp;}

import {confirmAction} from '../lib/desktopDialogs';
import {uiText} from '../i18n';
import {systemVersion} from '../lib/format';
import {useAccess} from './LoginPage';
import {useCallback, useEffect, useMemo, useRef, useState, type FormEvent} from 'react';
import {backend} from '../api';
import {Callout} from '../components/Callout';
import {Icon} from '../components/Icon';
import {PageHeader} from '../components/PageHeader';
import {PairingDialog} from '../components/PairingDialog';
import {TransferDialog} from '../components/TransferDialog';
import {LocalNetworkAccess, isLANConnectionError} from '../features/desktop/LocalNetworkAccess';
import {SaveServiceCard} from '../components/SaveServiceCard';
import {usePS5Backups} from '../hooks/usePS5Backups';
import {backupsForConsole, deviceNextStep, readPreferredConsole, savePreferredConsole} from '../features/ps5-workflow/model';
import '../features/ps5-workflow/workflow.css';
import {useGarlicSaves} from '../hooks/useGarlicSaves';
import {isPS5PairingActive, usePS5Pairing} from '../hooks/usePS5Pairing';
import {isPS5TransferActive, usePS5Transfer} from '../hooks/usePS5Transfer';
import {cleanError} from '../lib/format';
import type {StudioRoute} from '../lib/routes';
import type {PS5Console, PS5DecryptScope} from '../types';

const IPV4 = /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/;

export function DevicesPage({
    bridged,
    onNavigate,
    onOpenImported,
    onOpenRawWorkspace,
    replacement,
    initialHostId,
}: {
    bridged: boolean;
    onNavigate: (route: StudioRoute) => void;
    onOpenImported?: (path: string) => void;
    onOpenRawWorkspace?: (path: string) => void;
    replacement?: {requestId?:number; titleId: string; title: string; path: string; onCancel: () => void};
    initialHostId?: string;
}) {
    const [consoles, setConsoles] = useState<PS5Console[]>([]);
    const [selectedHostID, setSelectedHostID] = useState(() => initialHostId || readPreferredConsole());
    const preferredHost = useRef(initialHostId || readPreferredConsole());
    const appliedHost = useRef(initialHostId);
    const activeHost = useRef('');
    const flowBusyRef = useRef(false);
    const [showNetwork, setShowNetwork] = useState(false);
    const [showService, setShowService] = useState(false);
    const [scanning, setScanning] = useState(false);
    const [scanned, setScanned] = useState(false);
    const [error, setError] = useState('');
    const [manualIP, setManualIP] = useState('');
    const [manualError, setManualError] = useState('');
    const [pairOverlayOpen, setPairOverlayOpen] = useState(false);
    const [pairError, setPairError] = useState('');
    const [transferOpen, setTransferOpen] = useState(false);
    useEffect(() => {
        const resume = () => setTransferOpen(true);
        window.addEventListener('xc:ps5:resume', resume);
        return () => window.removeEventListener('xc:ps5:resume', resume);
    }, []);
    const [transferError, setTransferError] = useState('');
    const [transferAttemptMode, setTransferAttemptMode] = useState<'read' | 'download'>('read');
    const [pairingAvailable, setPairingAvailable] = useState(false);
    const [pairingConsoleKey,setPairingConsoleKey]=useState('');
    const resumedImport=useRef('');
    const [pairingChecking, setPairingChecking] = useState(false);
    const [pairingCheckError, setPairingCheckError] = useState('');
    const [pairingCheckRevision, setPairingCheckRevision] = useState(0);
    const scanSeq = useRef(0);
    const garlic = useGarlicSaves(bridged);
    const pair = usePS5Pairing(bridged);
    const transfer = usePS5Transfer();
    const {backups, refresh: refreshBackups} = usePS5Backups();
    const pairingActive = isPS5PairingActive(pair.status);
    const transferActive = isPS5TransferActive(transfer.status);
    const flowBusy = pairingActive || transferActive || pair.starting || transfer.starting;
    flowBusyRef.current = flowBusy;
    activeHost.current = pairingActive ? pair.status?.hostId || '' : transferActive ? transfer.status?.hostId || '' : '';
    const serviceChecking = bridged && !garlic.status;
    const serviceReady = Boolean(garlic.status?.signedIn);

    const scan = useCallback(async (target = '') => {
        if (flowBusyRef.current) return;
        const id = ++scanSeq.current;
        setScanning(true);
        setScanned(true);
        setError('');
        setManualError('');
        try {
            const found = await backend.discoverPS5(target);
            if (id !== scanSeq.current) return;
            setConsoles(found);
            setSelectedHostID((current) => (
                found.some(console => console.hostId === activeHost.current) ? activeHost.current :
                found.some(console => console.hostId === preferredHost.current) ? preferredHost.current :
                found.some((console) => console.hostId === current)
                    ? current
                    : (found[0]?.hostId ?? '')
            ));
        } catch (cause) {
            if (id !== scanSeq.current) return;
            setError(cleanError(cause));
            if (isLANConnectionError(cleanError(cause))) setShowNetwork(true);
        } finally {
            if (id === scanSeq.current) setScanning(false);
        }
    }, []);

    useEffect(() => {
        if (bridged) void scan();
        return () => {
            scanSeq.current += 1;
        };
    }, [bridged, scan]);

    const selected = useMemo(
        () => consoles.find((console) => console.hostId === selectedHostID) ?? consoles[0] ?? null,
        [consoles, selectedHostID],
    );

    const pairingReady=pairingAvailable&&pairingConsoleKey===`${selected?.hostId}|${selected?.firmware}`;

    useEffect(() => {
        if (initialHostId && initialHostId !== appliedHost.current && !flowBusy) {
            appliedHost.current = initialHostId;
            preferredHost.current = initialHostId;
            setSelectedHostID(initialHostId);
        }
    }, [initialHostId, flowBusy]);

    useEffect(() => {
        if (selected && !flowBusy) {
            preferredHost.current = selected.hostId;
            savePreferredConsole(selected.hostId);
        }
    }, [selected?.hostId, flowBusy]);

    const serviceConnected = useCallback(() => {
        setShowService(false);
        void garlic.refresh();
    }, [garlic.refresh]);

    useEffect(() => {
        if (isPS5PairingActive(pair.status)) setPairOverlayOpen(true);
    }, [pair.status?.state]);

    useEffect(() => {
        if (isPS5TransferActive(transfer.status)) setTransferOpen(true);
    }, [transferActive, transfer.status?.state === 'choose_decrypt']);

    useEffect(() => {
        if (!bridged || !selected) {
            setPairingAvailable(false);
            setPairingConsoleKey('');
            setPairingChecking(false);
            setPairingCheckError('');
            return;
        }
        let cancelled = false;
        setPairingChecking(true);
        setPairingCheckError('');
        void (async () => {
            try {
                const available = await backend.ps5PairingAvailable(selected.hostId, selected.firmware);
                if (!cancelled) {setPairingAvailable(available);setPairingConsoleKey(`${selected.hostId}|${selected.firmware}`);}
            } catch (cause) {
                if (!cancelled) {setPairingAvailable(false);setPairingCheckError(cleanError(cause));}
            } finally {
                if (!cancelled) setPairingChecking(false);
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [bridged, selected?.hostId, selected?.firmware, pair.status?.state, pairingCheckRevision]);

    const submitManual = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const target = manualIP.trim();
        if (!IPV4.test(target)) {
            setManualError(uiText("请输入有效的 IPv4 地址，例如 192.168.1.50"));
            return;
        }
        void scan(target);
    };

    const beginPairing = async () => {
        if (!selected || !serviceReady) return;
        setPairError('');
        const message = await pair.start(selected);
        if (message) {
            setPairError(message);
            return;
        }
        setPairOverlayOpen(true);
    };

    const closePairing = () => {
        setPairOverlayOpen(false);
        setPairError('');
    };

    const startUserRead = async () => {
        if (!selected || !serviceReady) return;
        setTransferAttemptMode('read');
        setPairOverlayOpen(false);
        const message = await transfer.start(selected);
        if (message) {
            setTransferError(message);
            setTransferOpen(true);
            return;
        }
        setTransferError('');
        setTransferOpen(true);
    };

    const {requireLogin} = useAccess();
    const startOwnerDownload = async (owner: string, scope: PS5DecryptScope, titleId: string) => {
        if (!owner) return;
        if (replacement && !replacement.path) {
            setTransferError(uiText("请先完成本地导入，再连接已配对的 PS5"));
            setTransferOpen(true);
            return;
        }
        if (replacement?.path && !pairingReady && !lastReadReady) {
            setTransferError(uiText("导入到自己的 PS5 前，请先完成这台主机的配对"));
            setTransferOpen(true);
            return;
        }
        if (!replacement?.path && (!serviceReady || !(await requireLogin(uiText("从 PS5 下载存档"))))) return;
        setTransferAttemptMode('download');
        setTransferError('');
        setPairOverlayOpen(false);
        const message = replacement?.path
            ? await transfer.startDirectImport(replacement.path, owner)
            : await transfer.startDownload(owner, scope, titleId);
        if (message) {
            setTransferError(message);
            setTransferOpen(true);
            return;
        }
        setTransferError('');
        setTransferOpen(true);
    };

    const chooseDecrypt = async (choiceId: string) => {
        if (!choiceId || !(await requireLogin(uiText("解密所选存档")))) return;
        setTransferError('');
        await transfer.chooseDecrypt(choiceId);
    };

    const lastReadReady = transfer.status?.state === 'ready' &&
        Boolean(selected) &&
        transfer.status.hostId === selected?.hostId &&
        transfer.status.firmware === selected?.firmware;
    const readAvailable = pairingReady || lastReadReady;

    const openUserRead = async () => {
        if (lastReadReady) {
            setTransferAttemptMode('read');
            setTransferError('');
            setTransferOpen(true);
            return;
        }
        await startUserRead();
    };

    useEffect(()=>{
        if(replacement?.requestId===undefined||!replacement.path||!selected||selected.hostId!==initialHostId||scanning||serviceChecking||!serviceReady||pairingChecking||flowBusy||(!pairingReady&&!lastReadReady))return;
        const token=`${replacement.requestId}:${selected.hostId}`;
        if(resumedImport.current===token)return;
        resumedImport.current=token;
        void openUserRead();
    },[replacement?.requestId,replacement?.path,selected?.hostId,selected?.firmware,initialHostId,scanning,serviceChecking,serviceReady,pairingChecking,flowBusy,pairingReady,lastReadReady]);

    const closeTransfer = () => {
        setTransferOpen(false);
        setTransferError('');
    };

    const localBackups = backupsForConsole(backups, selected);
    const nextStep = deviceNextStep({selected:!!selected,checking:serviceChecking,serviceReady,pairingChecking,pairingError:!!pairingCheckError,paired:pairingReady,ready:lastReadReady,active:flowBusy});
    const currentStep = !selected ? 0 : !serviceReady ? 1 : !readAvailable ? 2 : 3;
    const nextLabel = nextStep === 'task' ? uiText('查看进行中的任务') : nextStep === 'console' ? uiText('搜索并选择主机') : nextStep === 'checking' ? uiText('正在检查连接…') : nextStep === 'retry' ? uiText('重新检查配对') : nextStep === 'service' ? uiText('连接存档服务') : nextStep === 'pair' ? uiText('与这台 PS5 配对') : replacement ? uiText('选择目标用户') : lastReadReady ? uiText('打开存档列表') : uiText('读取存档列表');
    const runNext = () => {
        if (nextStep === 'task') {if (pairingActive || pair.starting) setPairOverlayOpen(true);else setTransferOpen(true);}
        else if (nextStep === 'console') void scan();
        else if (nextStep === 'retry') setPairingCheckRevision(value=>value+1);
        else if (nextStep === 'service') setShowService(true);
        else if (nextStep === 'pair') void beginPairing();
        else if (nextStep === 'browse') void openUserRead();
    };

    const statusLabel = scanning
        ? uiText("正在搜索同一网络")
        : consoles.length > 0
            ? `${uiText("发现 ")}${consoles.length}${uiText(" 台 PS5")}`
            : uiText("尚未发现 PS5");

    return (
        <div className="studio-page devices-page workflow-device-page">
            <PageHeader title={uiText('PS5 设备')} description={uiText('选择主机，按下一步连接，再把存档备份到电脑。')}
                meta={<span className="studio-status-pill">{statusLabel}</span>}/>
            {replacement&&<section className="studio-card workflow-replacement" role="status">
                <Icon name="upload" size={20}/><div><strong>{uiText('正在为这份存档选择目标 PS5')}</strong><p>{replacement.title||replacement.titleId||uiText('所选存档')}{uiText(' · 连接后选择自己的目标用户，再确认传回。')}</p></div>
                <button type="button" className="btn sm" disabled={flowBusy} onClick={replacement.onCancel}>{uiText('取消本次导入')}</button>
            </section>}
            {!bridged&&<Callout tone="warn" icon="monitor" title={uiText('浏览器预览')}>{uiText('局域网发现需要xcsave 客户端 的本地网络服务；浏览器中不会发送搜索请求。')}</Callout>}
            <ol className="workflow-device-steps" aria-label={uiText('主机备份步骤')}>
                {[uiText('选择主机'),uiText('连接存档服务'),uiText('配对主机'),uiText('浏览与备份')].map((label,index)=><li key={index} className={index<currentStep?'is-complete':index===currentStep?'is-current':''} aria-current={index===currentStep?'step':undefined}>
                    <span>{index<currentStep?<Icon name="check" size={14}/>:index+1}</span><strong>{label}</strong>
                </li>)}
            </ol>
            <div className="workflow-device-grid">
                <section className="studio-card devices-discovery-card workflow-console-picker">
                    <div className="devices-discovery-head">
                        <div><h2>{uiText('选择你的 PS5')}</h2><p>{uiText('会记住上次选择。主机需要开机并连接同一局域网。')}</p></div>
                        <button type="button" className="btn" disabled={!bridged||scanning||flowBusy} onClick={()=>void scan()}><Icon name="refresh" size={15} className={scanning?'is-spinning':undefined}/>{scanning?uiText('搜索中…'):uiText('重新搜索')}</button>
                    </div>
                    {error&&<div className="devices-error" role="alert"><Icon name="alert" size={18}/><div><strong>{uiText('搜索没有完成')}</strong><span>{error}</span></div></div>}
                    {consoles.length>0?<div className="devices-console-list" role="listbox" aria-label={uiText('发现的 PS5')}>
                        {consoles.map(console=>{
                            const active=selected?.hostId===console.hostId;
                            return <button type="button" role="option" aria-selected={active} key={console.hostId}
                                className={`devices-console ${active?'is-selected':''}`} disabled={flowBusy||scanning}
                                onClick={()=>setSelectedHostID(console.hostId)}>
                                <span className="devices-console-icon"><Icon name="console" size={22}/></span>
                                <span className="devices-console-copy"><strong>{console.name}</strong><small>{console.remembered ? (console.online ? uiText('已记住 · 在线') : uiText('已记住 · 本次未发现，尝试上次地址')) + ' · ' : ''}{console.host}{' · '}{uiText('系统版本')} {systemVersion(console.version,console.firmware)||uiText('未知')}</small></span>
                                <span className="devices-console-state">{active?<><Icon name="check-circle" size={17}/>{uiText('已选择')}</>:<Icon name="chevron-right" size={17}/>}</span>
                            </button>;
                        })}
                    </div>:<div className="devices-scan-state" role="status" aria-live="polite">
                        {scanning?<div className="devices-spinner"/>:<span className="workflow-console-empty-icon"><Icon name="wifi" size={26}/></span>}
                        <strong>{scanning?uiText('正在搜索同一网络中的 PS5…'):scanned?uiText('暂未发现主机'):uiText('准备搜索 PS5')}</strong>
                        <span>{uiText('主机开机后重新搜索，或展开下方的手动 IP 输入。')}</span>
                        {!scanning&&<button type="button" className="btn sm" onClick={()=>setShowNetwork(true)}>{uiText('检查局域网权限')}</button>}
                    </div>}
                    {scanning&&consoles.length>0&&<p className="devices-rescan-hint" role="status"><Icon name="refresh" size={13} className="is-spinning"/>{uiText('正在重新搜索，下方保留上一次结果。')}</p>}
                    {flowBusy&&<p className="workflow-device-lock" role="status"><Icon name="info" size={14}/>{uiText('任务进行中，完成或取消后可切换主机。')}</p>}
                    <details className="workflow-manual">
                        <summary><Icon name="target" size={15}/>{uiText('手动输入 IP')}<Icon name="chevron-down" size={14}/></summary>
                        <form className="devices-manual" onSubmit={submitManual}>
                            <label className="workflow-field-label" htmlFor="devices-manual-ip">{uiText('PS5 的 IPv4 地址')}</label>
                            <div className="devices-manual-row"><Icon name="target" size={16}/><input id="devices-manual-ip" type="text" inputMode="decimal" autoComplete="off" spellCheck={false} placeholder={uiText('例如 192.168.1.50')} value={manualIP} disabled={!bridged||scanning||flowBusy} onChange={event=>{setManualIP(event.target.value);if(manualError)setManualError('');}}/>
                                <button type="submit" className="btn" disabled={!bridged||scanning||flowBusy||!manualIP.trim()}>{uiText('查找')}</button></div>
                            {manualError&&<p className="devices-manual-error" role="alert">{manualError}</p>}
                        </form>
                    </details>
                    <details className="workflow-network-help" open={showNetwork} onToggle={event=>{if(event.target===event.currentTarget)setShowNetwork(event.currentTarget.open);}}>
                        <summary><Icon name="shield" size={15}/>{uiText('局域网权限与连接帮助')}<Icon name="chevron-down" size={14}/></summary>
                        <LocalNetworkAccess bridged={bridged} compact connectionError={error} onReady={()=>void scan()}/>
                        <p>{uiText('如果仍不可达，请核对主机 IP、路由器设备隔离和 VPN 的局域网设置。')}</p>
                    </details>
                </section>
                <aside className="workflow-device-next studio-card" aria-label={uiText('当前主机与下一步')}>
                    <div className="workflow-next-heading"><span>{uiText('下一步')}</span><Icon name="chevron-right" size={17}/></div>
                    <div className="workflow-selected-console">
                        <span className="devices-console-icon"><Icon name="console" size={25}/></span>
                        <div><h2>{selected?.name||uiText('先选择一台主机')}</h2><p>{selected?selected.host:uiText('在左侧选择发现的 PS5')}</p></div>
                    </div>
                    <div className="workflow-device-statuses">
                        <span data-ready={serviceReady}><Icon name={serviceReady?'check-circle':'shield'} size={14}/>{serviceChecking?uiText('正在检查存档服务…'):serviceReady?uiText('存档服务已连接'):uiText('存档服务未连接')}</span>
                        {selected&&<span data-ready={readAvailable&&!pairingCheckError}><Icon name={readAvailable&&!pairingCheckError?'check-circle':'console'} size={14}/>{pairingChecking?uiText('正在检查配对…'):pairingCheckError?uiText('配对状态未确认'):readAvailable?uiText('已配对'):uiText('尚未配对')}</span>}
                    </div>
                    <p className="workflow-next-description">{nextStep==='task'?uiText('保留当前任务，点击下面的按钮继续查看进度或处理提示。')
                        :nextStep==='console'?uiText('先找到要操作的主机，再继续连接和备份。')
                        :nextStep==='checking'?uiText('正在确认当前主机的连接条件，请稍候。')
                        :nextStep==='retry'?uiText('暂时无法确认配对状态，请重新检查后继续。')
                        :nextStep==='service'?uiText('在这里连接存档服务，授权完成后直接回到当前主机。')
                        :nextStep==='pair'?uiText('首次使用需要完成一次配对，后续可直接读取存档列表。')
                        :lastReadReady?uiText('存档列表已就绪，可以继续选择用户和需要备份的游戏。')
                        :uiText('读取这台主机的用户与存档目录，然后选择需要备份的内容。')}</p>
                    <button type="button" className="btn primary workflow-next-button" disabled={!bridged||nextStep==='checking'||(nextStep==='console'&&scanning)} onClick={runNext}>
                        <Icon name={nextStep==='task'?'layers':nextStep==='browse'?'folder-open':nextStep==='service'?'shield':nextStep==='console'?'search':'console'} size={17}/>{nextLabel}
                    </button>
                    {selected&&<button type="button" className="btn workflow-local-backups" onClick={()=>{void refreshBackups();onNavigate({name:'saves',host:selected.hostId,legacyHost:selected.host});}}><Icon name="folder" size={15}/>{uiText('查看这台主机的本机备份')}<span>{localBackups.length}</span></button>}
                    {pairError&&!pairOverlayOpen&&<p className="workflow-next-error" role="alert">{pairError}</p>}
                    {pairingCheckError&&<p className="workflow-next-error" role="alert">{pairingCheckError}</p>}
                    {serviceReady&&<button type="button" className="workflow-text-button" onClick={()=>onNavigate({name:'settings'})}>{uiText('管理存档服务')}</button>}
                    {selected&&<details className="workflow-device-more">
                        <summary>{uiText('设备信息与重新配对')}<Icon name="chevron-down" size={13}/></summary>
                        <dl><div><dt>{uiText('主机标识')}</dt><dd>{selected.hostId}</dd></div><div><dt>{uiText('系统版本')}</dt><dd>{systemVersion(selected.version,selected.firmware)||uiText('未知')}</dd></div></dl>
                        <button type="button" className="btn sm" disabled={!bridged||!serviceReady||serviceChecking||pairingChecking||flowBusy} onClick={()=>void beginPairing()}>{uiText('重新配对')}</button>
                        {selected && (selected.remembered || pairingAvailable) && <button type="button" className="btn sm" disabled={flowBusy || scanning} onClick={async()=>{
                            const hostID=selected.hostId;
                            if(!await confirmAction({title:uiText('解除配对'),message:uiText('将清除本机保存的该 PS5 配对信息。已有备份保留，下次连接需要重新配对。'),confirmText:uiText('解除配对'),key:'forget-ps5:'+hostID}))return;
                            try {await backend.forgetPS5Pairing(hostID);transfer.reset();setPairingAvailable(false);setConsoles(rows=>rows.map(row=>row.hostId===hostID?{...row,remembered:false}:row));setPairingCheckRevision(value=>value+1);}catch(cause){setError(cleanError(cause));}
                        }}>{uiText('解除配对')}</button>}
                    </details>}
                </aside>
            </div>
            {showService&&<DeviceServiceSetup bridged={bridged} onConnected={serviceConnected} onClose={()=>{setShowService(false);void garlic.refresh();}}/>}
            {pairOverlayOpen && (
                <PairingDialog
                    status={pair.status}
                    console={selected}
                    error={pairError || pair.localError}
                    canRetry={Boolean(selected && serviceReady)}
                    busy={pair.starting}
                    onCancel={() => void pair.cancel()}
                    onRetry={() => void beginPairing()}
                    onReadUsers={pairingReady ? () => void startUserRead() : undefined}
                    onClose={closePairing}
                />
            )}

            {transferOpen && (
                <TransferDialog
                    targetTitleId={replacement?.titleId}
                    openWorkspaceLabel={replacement ? uiText("打开并传回 PS5") : undefined}
                    autoOpenWorkspace={Boolean(replacement)}
                    status={transferError && transferAttemptMode === 'read' && !transferActive ? null : transfer.status}
                    console={transfer.status?.hostId === selected?.hostId ? selected : null}
                    error={transferError || transfer.localError}
                    canRetry={Boolean(selected && serviceReady)}
                    busy={transfer.starting}
                    onCancel={() => void transfer.cancel()}
                    onRetry={() => void startUserRead()}
                    onDownload={serviceReady && !replacement ? startOwnerDownload : undefined}
                    onDirectImport={replacement ? (owner) => void startOwnerDownload(owner, 'game', replacement.titleId) : undefined}
                    onChooseDecrypt={chooseDecrypt}
                    onOpenImported={onOpenImported}
                    onOpenRawWorkspace={(path) => {
                        setTransferOpen(false);
                        onOpenRawWorkspace?.(path);
                    }}
                    attempt={transferAttemptMode}
                    onClose={closeTransfer}
                />
            )}

        </div>
    );
}

function DeviceServiceSetup({bridged,onConnected,onClose}:{bridged:boolean;onConnected:()=>void;onClose:()=>void}) {
    const dialog=useRef<HTMLDialogElement>(null);
    useEffect(()=>{const node=dialog.current;node?.showModal();return()=>node?.close();},[]);
    return <dialog ref={dialog} className="xc-dialog workflow-service-dialog" aria-labelledby="device-service-title" onCancel={event=>{event.preventDefault();onClose();}}>
        <div className="workflow-service-heading"><div><h2 id="device-service-title">{uiText('连接存档服务')}</h2><p>{uiText('授权完成后自动继续，不会丢失当前主机选择。')}</p></div><button type="button" className="studio-icon-btn" aria-label={uiText('关闭存档服务设置')} onClick={onClose}><Icon name="x" size={19}/></button></div>
        <SaveServiceCard bridged={bridged} onConnected={onConnected}/>
        <button type="button" className="btn workflow-service-back" onClick={onClose}>{uiText('返回主机')}</button>
    </dialog>;
}

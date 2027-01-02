import {useEffect, useRef, useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {cleanError, prettySize, systemVersion} from '../lib/format';
import {preferredImportConsole} from '../hooks/usePS5ImportTarget';
import {isPS5TransferActive, usePS5Transfer} from '../hooks/usePS5Transfer';
import {isPS5PairingActive, usePS5Pairing} from '../hooks/usePS5Pairing';
import {readPreferredConsole, savePreferredConsole} from '../features/ps5-workflow/model';
import {SaveServiceCard} from './SaveServiceCard';
import {PairingDialog} from './PairingDialog';
import {UploadDialog} from './UploadDialog';
import {Icon} from './Icon';
import type {SaveSelection} from '../pages/SaveCommunity';
import type {PS5Console} from '../types';
import './ps5-import-dialog.css';

type Stage = 'target' | 'pair' | 'users' | 'prepare' | 'review';

/** A single import session. Preparation never starts an upload automatically. */
export function PS5ImportDialog({selection, bridged, onClose}: {
    selection: SaveSelection; bridged: boolean; onClose: () => void;
}) {
    const dialog = useRef<HTMLDialogElement>(null);
    const [stage, setStage] = useState<Stage>('target');
    const [consoles, setConsoles] = useState<PS5Console[]>([]);
    const [hostId, setHostId] = useState(selection.hostId || readPreferredConsole());
    const [scanning, setScanning] = useState(false);
    const [paired, setPaired] = useState(false);
    const [checking, setChecking] = useState(true);
    const [serviceReady, setServiceReady] = useState(false);
    const [serviceChecking, setServiceChecking] = useState(true);
    const [showService, setShowService] = useState(false);
    const [revision, setRevision] = useState(0);
    const [error, setError] = useState('');
    const [owner, setOwner] = useState('');
    const [workspace, setWorkspace] = useState('');
    const [uploadBusy, setUploadBusy] = useState(false);
    const busyAction = useRef(false);
    const autoStarted = useRef(false);
    const transfer = usePS5Transfer();
    const pair = usePS5Pairing(bridged);
    const target = consoles.find(row => row.hostId.toLowerCase() === hostId.toLowerCase()) || null;
    const titleId = selection.titleId || selection.source.titleId;
    const [titleIds, setTitleIds] = useState([titleId]);
    const status = transfer.status;
    const sameHost = Boolean(target && status?.hostId?.toLowerCase() === target.hostId.toLowerCase() && status?.firmware === target.firmware);
    const transferBusy = isPS5TransferActive(status);
    const pairBusy = isPS5PairingActive(pair.status);
    const active = transfer.starting || transferBusy || pair.starting || pairBusy || uploadBusy;
    const canClose = !uploadBusy && !(stage === 'pair' && (pair.starting || pairBusy)) && !(['users', 'prepare'].includes(stage) && (transfer.starting || (sameHost && transferBusy)));
    const currentStep = stage === 'review' ? 2 : stage === 'prepare' ? 1 : 0;
    const steps = ['选择目标', '准备存档', '确认传回'];
    const users = sameHost ? status?.users || [] : [];
    const targetSaves = sameHost ? (status?.saves || []).filter(save => titleIds.includes(save.titleId.toUpperCase())) : [];
    const selectedUser = users.find(user => user.id === owner);
    const availableUsers = users.filter(user => targetSaves.some(save => save.owner === user.id));
    const cancelled = sameHost && status?.state === 'cancelled';
    const power = status?.state === 'need_power' || status?.state === 'download_need_power';
    const failure = error || (stage === 'pair' ? pair.localError || pair.status?.error : sameHost ? transfer.localError || status?.error : '');

    useEffect(() => { const node = dialog.current!; node.showModal(); return () => node.close(); }, []);
    useEffect(() => {
        let live = true;
        void backend.sameGameTitles(titleId).then(rows => {
            if (live) setTitleIds(Array.from(new Set([titleId, ...(rows || []).map(row => row.titleId)].map(id => id.toUpperCase()))));
        }).catch(() => {});
        return () => {live = false;};
    }, [titleId]);
    useEffect(() => {
        let live = true;
        setScanning(true); setError('');
        void backend.discoverPS5().then(rows => {
            if (!live) return;
            setConsoles(rows);
            const preferred = preferredImportConsole(rows, selection.hostId || readPreferredConsole());
            if (preferred) setHostId(preferred.hostId);
        }).catch(cause => {if (live) setError(cleanError(cause));}).finally(() => {if (live) setScanning(false);});
        return () => {live = false;};
    }, [revision, selection.hostId]);
    useEffect(() => {
        let live = true;
        setServiceChecking(true);
        void backend.garlicStatus().then(value => {if (live) setServiceReady(value.signedIn);})
            .catch(cause => {if (live) {setServiceReady(false);setError(cleanError(cause));}})
            .finally(() => {if (live) setServiceChecking(false);});
        return () => {live = false;};
    }, [revision]);
    useEffect(() => {
        let live = true;
        setPaired(false); setChecking(true);
        if (!target) {setChecking(false);return;}
        void backend.ps5PairingAvailable(target.hostId, target.firmware).then(value => {if (live) setPaired(value);})
            .catch(cause => {if (live) setError(cleanError(cause));})
            .finally(() => {if (live) setChecking(false);});
        return () => {live = false;};
    }, [target?.hostId, target?.firmware, revision]);

    async function readUsers() {
        if (!target || busyAction.current || active || !serviceReady || !paired) return;
        busyAction.current = true;
        setError(''); setOwner(''); setStage('users');
        savePreferredConsole(target.hostId);
        try {
            // Reuse only a ready catalogue for the exact selected console.
            if (!(sameHost && status?.state === 'ready' && !transfer.localError)) {
                const message = await transfer.start(target);
                if (message) setError(message);
            }
        } finally {busyAction.current = false;}
    }
    useEffect(() => {
        if (autoStarted.current || !selection.hostId || stage !== 'target' || scanning || checking || serviceChecking || !target || !paired || !serviceReady || active) return;
        autoStarted.current = true;
        void readUsers();
    }, [stage, scanning, checking, serviceChecking, target?.hostId, paired, serviceReady, active]);
    useEffect(() => {
        if (stage !== 'pair' || pair.status?.state !== 'paired' || pair.status.hostId !== target?.hostId) return;
        setPaired(true); setStage('target');
    }, [stage, pair.status?.state, pair.status?.hostId, target?.hostId]);
    useEffect(() => {
        if (stage !== 'prepare' || !sameHost || status?.state !== 'imported') return;
        const path = status.workspacePath || status.localSavePath;
        if (path) {setWorkspace(path);setStage('review');}
    }, [stage, sameHost, status?.state, status?.workspacePath, status?.localSavePath]);
    async function startPair() {
        if (!target || active || busyAction.current) return;
        busyAction.current = true;setError('');setStage('pair');
        try {const message = await pair.start(target);if (message) setError(message);}
        finally {busyAction.current = false;}
    }
    async function prepare() {
        if (!owner || !selection.path || !sameHost || status?.state !== 'ready' || active || busyAction.current) return;
        busyAction.current = true;setError('');setStage('prepare');
        try {const message = await transfer.startDirectImport(selection.path, owner);if (message) setError(message);}
        finally {busyAction.current = false;}
    }
    const close = () => {if (canClose) onClose();};
    return <dialog ref={dialog} className="ps5-import-dialog xc-dialog" aria-labelledby="ps5-import-title" onCancel={event => {event.preventDefault();close();}}>
        <header className="ps5-import-heading"><div><span className="ps5-import-eyebrow">PS5 · {uiText('存档导入')}</span><h2 id="ps5-import-title">{uiText('导入到自己的 PS5')}</h2><p>{uiText('在这里完成目标选择、槽位核对和传回。')}</p></div><button className="studio-icon-btn" aria-label={uiText('关闭导入')} disabled={!canClose} onClick={close}><Icon name="x" size={20}/></button></header>
        <ol className="ps5-import-steps" aria-label={uiText('导入步骤')}>{steps.map((step, index) => <li key={step} className={index < currentStep ? 'is-done' : ''} aria-current={index === currentStep ? 'step' : undefined}><span>{index < currentStep ? <Icon name="check" size={14}/> : index + 1}</span>{uiText(step)}</li>)}</ol>
        <div className="ps5-import-source"><span className="ps5-import-source-icon"><Icon name="file" size={23}/></span><div><small>{uiText('本次导入')}</small><strong>{selection.source.title || titleId}</strong><span>{titleId} · {prettySize(selection.source.size || 0)}{target ? ` · ${target.name}` : ''}</span></div></div>
        <div className="ps5-import-body">
            {stage === 'target' && <>
                <div className="ps5-import-section-head"><h3>{uiText('选择目标 PS5')}</h3><button className="btn sm" disabled={scanning || active} onClick={() => setRevision(value => value + 1)}><Icon name="refresh" size={14}/>{uiText('重新搜索')}</button></div>
                {scanning ? <p role="status">{uiText('正在搜索 PS5…')}</p> : consoles.length ? <div className="ps5-import-console-list" role="radiogroup" aria-label={uiText('选择目标 PS5')}>{consoles.map(row => <button key={row.hostId} role="radio" aria-checked={row.hostId.toLowerCase() === hostId.toLowerCase()} className="ps5-import-choice" disabled={active} onClick={() => {setHostId(row.hostId);setError('');}}><Icon name="console" size={22}/><span><strong>{row.name}</strong><small>{row.host} · {systemVersion(row.version, row.firmware)}</small></span><Icon name={row.hostId.toLowerCase() === hostId.toLowerCase() ? 'check-circle' : 'dot'} size={19}/></button>)}</div> : <p>{uiText('未找到目标 PS5，请确认主机已连接同一局域网后重新搜索。')}</p>}
                {!serviceChecking && !serviceReady && <div className="ps5-import-note"><p>{uiText('请先连接存档服务，授权后会保留本次导入。')}</p><button className="btn" onClick={() => setShowService(value => !value)}>{uiText('连接存档服务')}</button></div>}
                {showService && <SaveServiceCard bridged={bridged} onConnected={() => {setShowService(false);setRevision(value => value + 1);}}/>}
                {target && <p className="ps5-import-note">{uiText(checking ? '正在检查主机配对…' : paired ? '已配对。接下来在本窗口选择目标用户，不会跳转设备页。' : '这台主机尚未配对，请先在本窗口完成配对。')}</p>}
                {active && <p className="ps5-import-note" role="status">{uiText('已有 PS5 任务正在进行，请完成或取消后继续。')}</p>}
                <footer className="ps5-import-footer"><button className="btn" disabled={!canClose} onClick={close}>{uiText('取消')}</button><button className="btn primary" disabled={!target || checking || scanning || serviceChecking || !serviceReady || active} onClick={() => void (paired ? readUsers() : startPair())}>{uiText(paired ? '选择目标用户' : '配对并继续')}<Icon name="chevron-right" size={16}/></button></footer>
            </>}
            {stage === 'pair' && <PairingDialog embedded status={pair.status} console={target} error={error || pair.localError} canRetry={!!target && serviceReady} busy={pair.starting} onCancel={() => void pair.cancel()} onRetry={() => void startPair()} onReadUsers={() => {setStage('target');setPaired(true);}} onClose={() => {setStage('target');setError('');}}/>}
            {stage === 'users' && sameHost && status?.state === 'ready' && !failure ? <>
                <div className="ps5-import-section-head"><div><h3>{uiText('选择目标用户')}</h3><p>{uiText('存档将写入你选择的 PS5 本地用户。')}</p></div><span className="ps5-import-chip">{target?.name}</span></div>
                <div className="ps5-import-user-list" role="radiogroup" aria-label={uiText('选择目标用户')}>{availableUsers.map(user => <button key={user.id} role="radio" aria-checked={owner === user.id} className="ps5-import-choice" onClick={() => setOwner(user.id)}><span className="ps5-import-avatar"><Icon name="user" size={22}/></span><span><strong>{user.name || user.id}</strong><small>{uiText('已找到目标游戏存档')}</small></span><Icon name={owner === user.id ? 'check-circle' : 'dot'} size={19}/></button>)}</div>
                {!availableUsers.length && <p role="alert" className="ps5-import-note">{uiText('主机上未找到这款游戏的目标存档。请先用目标用户在游戏中保存一次，再重新读取。')}</p>}
                <p className="ps5-import-note">{uiText('下一步核对主机槽位并准备这份存档，确认传回前不会写入 PS5。')}</p>
                <footer className="ps5-import-footer"><button className="btn" onClick={() => setStage('target')}>{uiText('更换主机')}</button><button className="btn primary" disabled={!selectedUser || !availableUsers.some(user => user.id === owner) || active} onClick={() => void prepare()}>{uiText('核对槽位并继续')}<Icon name="chevron-right" size={16}/></button></footer>
            </> : (stage === 'users' || stage === 'prepare') && <>
                <div className="ps5-import-progress" role="status" aria-live="polite"><span className={'ps5-import-progress-icon' + (!power && active ? ' is-working' : '')}><Icon name={power ? 'power' : failure ? 'alert' : 'layers'} size={30}/></span><h3>{uiText(cancelled ? '本次操作已取消' : power ? '等待 PS5 授权' : stage === 'users' ? '正在获取目标用户' : '正在核对并准备存档')}</h3><p>{cancelled ? uiText('可以重新选择目标用户，继续导入。') : power ? uiText('听到鸣响后立即松开电源键，授权后将继续本次导入。') : failure ? uiText('本次操作尚未完成，可以重试。') : stage === 'users' ? uiText('正在读取目标用户和游戏目录，不会下载整份主机存档。') : status?.message || uiText('正在准备传回内容…')}</p>{power && <strong>{uiText('按住 PS5 电源键')}</strong>}{stage === 'prepare' && selectedUser && <small>{target?.name} · {selectedUser.name || selectedUser.id}</small>}</div>
                <footer className="ps5-import-footer">{active ? <button className="btn" disabled={status?.state === 'cancelling'} onClick={() => void transfer.cancel()}>{uiText('取消本次操作')}</button> : <><button className="btn" onClick={() => {setError('');setStage('target');}}>{uiText('返回目标选择')}</button><button className="btn primary" onClick={() => void readUsers()}>{uiText('重新获取目标用户')}</button></>}</footer>
            </>}
            {stage === 'review' && workspace && <UploadDialog embedded open packPath={workspace} onActiveChange={setUploadBusy} onClose={onClose}/>}
            {failure && stage !== 'review' && stage !== 'pair' && <p className="ps5-import-error" role="alert">{failure}</p>}
        </div>
    </dialog>;
}

import {uiText} from '../../i18n';
import {useState, useRef, useEffect} from 'react';
import {Events} from '@wailsio/runtime';
import {useModuleTransfer} from '../module-store/ModuleTransferProvider';
import {isPS5TransferActive, usePS5Transfer} from '../../hooks/usePS5Transfer';
import {isPS5UploadActive} from '../../hooks/usePS5Upload';
import {backend} from '../../api';
import {confirmAction} from '../../lib/desktopDialogs';
import {cleanError} from '../../lib/format';
import {Icon} from '../../components/Icon';
import {Panel} from './Tools';
import {localTaskId, type Job} from './tasks';
import {notify} from './PersonalSettings';

const names = {get all() { return uiText("全部"); }, get busy() { return uiText("进行中"); }, get error() { return uiText("失败"); }, get done() { return uiText("已完成"); }, get cancel() { return uiText("已取消"); }};
export function TaskCenter({
    enabled,
    user,
    go,
}: {
    enabled: boolean;
    user: string;
    go: (page: 'devices' | 'saves' | 'updates') => void;
}) {
    const transfer = useModuleTransfer(),
        ps = usePS5Transfer();
    const [open, setOpen] = useState(false),
        [tab, setTab] = useState<keyof typeof names>('all'),
        [error, setError] = useState('');
    const storage = 'xc:tasks:' + user;
    const [list, setList] = useState<Job[]>(() => {
        try {
            const data = JSON.parse(localStorage.getItem(storage) || '[]');
            return Array.isArray(data)
                ? data
                      .filter(
                          (j) =>
                              j &&
                              typeof j.id === 'string' &&
                              typeof j.name === 'string' &&
                              ['done', 'error', 'cancel'].includes(j.status),
                      )
                      .slice(0, 60)
                : [];
        } catch {
            return [];
        }
    });
    const latest = useRef(list),
        source = useRef<Record<string, string>>({}),
        last = useRef<Record<string, string>>({});
    const push = (job: Job) => {
        const old = latest.current.find((j) => j.id === job.id);
        if (old?.status === 'busy' && (job.status === 'done' || job.status === 'error')) notify(job.status);
        const next = [job, ...latest.current.filter((j) => j.id !== job.id)];
        latest.current = next
            .filter((j) => j.status === 'busy')
            .concat(next.filter((j) => j.status !== 'busy').slice(0, 60));
        setList(latest.current);
    };
    useEffect(() => {
        try {
            localStorage.setItem(
                storage,
                JSON.stringify(
                    list.filter((j) => j.status !== 'busy').map((j) => ({...j, message: undefined})),
                ),
            );
        } catch {}
    }, [storage, list]);
    function sync(key: string, job: Omit<Job, 'time' | 'id'>, id?: string) {
        const fingerprint = JSON.stringify([id, job]);
        if (last.current[key] === fingerprint) return;
        last.current[key] = fingerprint;
        if (!source.current[key] && job.status !== 'busy' && !id) return;
        const token = id || source.current[key] || localTaskId();
        if (job.status === 'busy') source.current[key] = token;
        else delete source.current[key];
        push({...job, id: token, time: Date.now()});
    }
    function status(state: string, active: boolean): Job['status'] {
        return active ? 'busy' : state === 'cancelled' ? 'cancel' : state === 'failed' ? 'error' : 'done';
    }
    useEffect(() => {
        const onTask = (e: Event) => push((e as CustomEvent<Job>).detail);
        const show = () => {
            if (document.querySelector('.required-update[open]')) return;
            setTab('all');
            setOpen(true);
        };
        window.addEventListener('xc:task', onTask);
        window.addEventListener('xc:tasks', show);
        const stop = enabled ? Events.On('tasks:open', show) : undefined;
        return () => {
            stop?.();
            window.removeEventListener('xc:task', onTask);
            window.removeEventListener('xc:tasks', show);
        };
    }, [enabled]);
    useEffect(() => {
        const j = transfer.status;
        if (!j?.id) return;
        sync(
            'store',
            {
                name:
                    j.kind === 'app' ? uiText("更新客户端 · ") + j.version : uiText("安装 ") + j.moduleId + ' · ' + j.version,
                source: j.kind === 'app' ? 'app' : 'module',
                version: j.version,
                moduleId: j.moduleId,
                channel: transfer.channel,
                status: status(j.state, transfer.busy),
                message: j.error || j.message,
                progress: j.bytesTotal ? j.bytesDone / j.bytesTotal : undefined,
            },
            j.id,
        );
    }, [transfer.status, transfer.busy]);
    useEffect(() => {
        const j = ps.status;
        if (!j || !j.state || j.state === 'idle') return;
        sync('ps5', {
            name:
                j.state === 'choose_decrypt'
                    ? uiText("等待选择存档槽")
                    : j.operation === 'download' || j.downloadEntries
                      ? uiText("下载 PS5 存档")
                      : uiText("读取主机目录"),
            source: 'ps5',
            status: status(j.state, isPS5TransferActive(j)),
            message: j.error || j.message,
            progress:
                j.state === 'downloading' && j.downloadEntries
                    ? j.downloadEntriesDone / j.downloadEntries
                    : undefined,
        });
    }, [ps.status]);
    useEffect(() => {
        if (!enabled) return;
        let live = true,
            timer = 0;
        async function poll() {
            try {
                const j = await backend.ps5UploadStatus();
                if (live && j.state && j.state !== 'idle' && j.state !== 'upload_ready')
                    sync('upload', {
                        name: uiText("传回 PS5"),
                        source: 'upload',
                        status: status(j.state, isPS5UploadActive(j)),
                        message: j.error || j.message,
                        progress: j.bytesTotal ? j.bytesDone / j.bytesTotal : undefined,
                    });
            } catch {
            } finally {
                if (live) timer = window.setTimeout(poll, source.current.upload ? 600 : 1600);
            }
        }
        void poll();
        return () => {
            live = false;
            clearTimeout(timer);
        };
    }, [enabled]);
    const waitingForSlot = (j: Job) =>
        j.source === 'ps5' && j.status === 'busy' && ps.status?.state === 'choose_decrypt';
    async function action(j: Job) {
        setError('');
        try {
            if (waitingForSlot(j)) {
                setOpen(false);
                go('devices');
                window.dispatchEvent(new Event('xc:ps5:resume'));
            } else if (j.status === 'busy') {
                if (j.source === 'upload') {
                    const requested=await backend.ps5UploadStatus();
                    if (!isPS5UploadActive(requested)) return;
                    if (!(await confirmAction({title:uiText("请求取消传回？"),message:uiText("客户端会发送取消请求。请在 PS5 上核对最终的传输结果。"),confirmText:uiText("请求取消"),cancelText:uiText("继续传回"),tone:'warning'}))) return;
                    const current=await backend.ps5UploadStatus();
                    if (!isPS5UploadActive(current)||current.startedAt!==requested.startedAt) {
                        setError(uiText("传回任务已结束或发生变化，请刷新后核对当前任务。"));
                        return;
                    }
                    await backend.cancelPS5Upload();
                } else if (j.source === 'ps5') await ps.cancel();
                else if (transfer.status?.id === j.id) await transfer.cancel();
            } else if (j.source === 'module' && j.moduleId && j.version)
                await transfer.install(j.moduleId, j.version);
            else if (j.source === 'app' && j.version && transfer.channel === j.channel)
                await transfer.downloadUpdate(j.version);
            else {
                go(j.source === 'app' ? 'updates' : j.source === 'upload' ? 'saves' : 'devices');
                setOpen(false);
            }
        } catch (e) {
            setError(cleanError(e));
        }
    }
    const jobs = list.filter((j) => tab === 'all' || tab === j.status),
        busy = list.filter((j) => j.status === 'busy').length;
    return (
        <>
            <button
                type="button"
                className="studio-icon-btn xc-tasks"
                title={uiText("任务中心")}
                aria-label={uiText("任务中心")}
                onClick={() => {
                    setTab('all');
                    setOpen(true);
                }}
            >
                <Icon name="download" size={19} />
                {!!busy && <b>{busy}</b>}
            </button>
            {open && (
                <Panel
                    title={uiText("任务中心")}
                    sub="保留最近 60 条记录。传回主机需重新预览确认。"
                    close={() => setOpen(false)}
                >
                    <div className="xc-pad">
                        <div className="xc-tabs">
                            {Object.keys(names).map((key) => (
                                <button
                                    key={key}
                                    aria-pressed={tab === key}
                                    onClick={() => setTab(key as keyof typeof names)}
                                >
                                    {names[key as keyof typeof names]}
                                </button>
                            ))}
                            <button
                                onClick={() => {
                                    latest.current = list.filter((j) => j.status === 'busy');
                                    setList(latest.current);
                                }}
                            >
                                {uiText("清除记录")}</button>
                        </div>
                        <button type="button" className="btn sm" onClick={() => {
                            setOpen(false);
                            window.dispatchEvent(new Event('xc:logs'));
                        }}><Icon name="file" size={14}/>{uiText("查看诊断日志")}</button>
                        {error && <p role="alert">{error}</p>}
                        {!jobs.length && (
                            <div className="xc-empty">
                                <Icon name="inbox" size={30} />
                                {uiText("暂无任务")}</div>
                        )}
                        {jobs.map((j) => (
                            <div className="xc-job" key={j.id}>
                                <span data-state={j.status}>{names[j.status]}</span>
                                <div>
                                    <strong>{j.name}</strong>
                                    <small>
                                        {new Date(j.time).toLocaleString()}　{j.message}
                                    </small>
                                    {j.status === 'busy' && !waitingForSlot(j) && (
                                        <progress max={1} value={j.progress} />
                                    )}
                                </div>
                                {j.source && j.status !== 'done' && (
                                    <button className="btn sm" onClick={() => void action(j)}>
                                        {waitingForSlot(j)
                                            ? uiText("选择槽位")
                                            : j.status === 'busy'
                                              ? uiText("取消")
                                              : j.source === 'upload'
                                                ? uiText("重新检查")
                                                : j.source === 'ps5'
                                                  ? uiText("前往设备")
                                                  : j.source === 'app' && j.channel !== transfer.channel
                                                    ? uiText("检查更新")
                                                    : uiText("重试")}
                                    </button>
                                )}
                            </div>
                        ))}
                    </div>
                </Panel>
            )}
        </>
    );
}

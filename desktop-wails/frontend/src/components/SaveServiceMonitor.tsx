import {useEffect, useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {cleanError} from '../lib/format';
import type {SaveServiceJob, SaveServiceStats} from '../../bindings/xcsavebeta/models';

const statusName = (status: string) => ({submitted:uiText('已提交'),queued:uiText('排队中'),pending:uiText('排队中'),running:uiText('处理中'),processing:uiText('处理中'),done:uiText('已完成'),failed:uiText('失败'),error:uiText('失败'),cancelled:uiText('已取消')}[status] || uiText('未知状态'));
const operationName = (operation: string) => ({decrypt:uiText('解密'),encrypt:uiText('加密'),resign:uiText('重新签名'),createsave:uiText('创建存档')}[operation] || uiText('其他任务'));
export function SaveServiceMonitor({enabled, provider, signedIn}: {enabled: boolean; provider: string; signedIn: boolean}) {
    const [stats,setStats]=useState<SaveServiceStats>();
    const [statsError,setStatsError]=useState('');
    const [jobs,setJobs]=useState<SaveServiceJob[]>([]);
    const [jobsError,setJobsError]=useState('');
    const [expanded,setExpanded]=useState(false);
    const [refresh,setRefresh]=useState(0);
    const [loading,setLoading]=useState(false);
    const [downloading,setDownloading]=useState('');
    const [result,setResult]=useState('');
    async function download(id:string){setDownloading(id);setResult('');try{setResult(await backend.downloadSaveServiceResult(id));}catch(e){setJobsError(cleanError(e));}finally{setDownloading('');}}
    useEffect(()=>{
        setStats(undefined);setStatsError('');setJobs([]);setJobsError('');setExpanded(false);setResult('');
        if(!enabled)return;
        let stopped=false;
        let timer:ReturnType<typeof setTimeout>;
        const tick=async()=>{
            try {const next=await backend.saveServiceStats();if(!stopped&&next.provider===provider){setStats(next);setStatsError('');}}
            catch(e){if(!stopped)setStatsError(cleanError(e));}
            if(!stopped)timer=setTimeout(tick,15000);
        };
        void tick();return()=>{stopped=true;clearTimeout(timer);};
    },[enabled,provider,signedIn]);
    useEffect(()=>{
        if(!enabled||!signedIn||!expanded)return;
        let stopped=false;setLoading(true);
        void backend.saveServiceJobs().then(rows=>{if(!stopped){setJobs(rows||[]);setJobsError('');}})
            .catch(e=>{if(!stopped)setJobsError(cleanError(e));}).finally(()=>{if(!stopped)setLoading(false);});
        return()=>{stopped=true;};
    },[enabled,provider,signedIn,expanded,refresh]);
    if(!enabled)return null;
    const rows:[string,number|undefined|null][]=[['排队任务',stats?.queued],['运行任务',stats?.running],['在线工作端',stats?.workersOnline],['普通队列',stats?.freeQueued],['优先队列',stats?.priorityQueued],['每分钟完成存档',stats?.savesPerMinute],['每分钟提交存档',stats?.saveSubmissionsPerMinute],['近七天任务',stats?.weeklyJobs]];
    return <section className="save-service-monitor" aria-label={uiText('服务状态与个人任务')}>
        <h3>{uiText('服务状态')}</h3>
        {statsError ? <p role="status">{statsError}</p> : !stats ? <p role="status">{uiText('正在读取服务统计…')}</p> : <dl className="save-service-statistics">{rows.map(([label,value])=><div key={label}><dt>{uiText(label)}</dt><dd>{value==null?uiText('未提供'):value.toLocaleString()}</dd></div>)}</dl>}
        {signedIn&&<><button className="btn sm" aria-expanded={expanded} onClick={()=>setExpanded(v=>!v)}>{uiText('我的最近任务')}</button>
        {expanded&&<div>{provider==='moon'&&<p>{uiText('CN 仅展示本次运行记录的个人任务')}</p>}<button className="btn sm" disabled={loading} onClick={()=>setRefresh(v=>v+1)}>{uiText('刷新')}</button>
            {loading?<p role="status">{uiText('正在读取任务…')}</p>:jobsError?<p role="status">{jobsError}</p>:!jobs.length?<p>{uiText('暂无最近任务')}</p>:<ul>{jobs.map(job=><li key={job.id}>
                <strong>{operationName(job.operation)} · {statusName(job.status)}</strong>
                <small> {job.id}</small>
                {job.status==='queued'&&job.queuePosition!=null&&<p>{uiText('队列位置')} {job.queuePosition}{job.queueTotal!=null?` / ${job.queueTotal}`:''}</p>}
                {job.error&&<p>{job.error}</p>}
                {job.status==='done'&&['decrypt','encrypt','resign','createsave'].includes(job.operation)&&<button className="btn sm" disabled={!!downloading} onClick={()=>void download(job.id)}>{downloading===job.id?uiText('正在下载结果…'):uiText('下载结果')}</button>}
            </li>)}</ul>}
        {result&&<p role="status">{uiText('结果已保存')} <code>{result}</code> <button className="btn sm" onClick={()=>void backend.openSaveServiceResults().catch(e=>setJobsError(cleanError(e)))}>{uiText('打开结果目录')}</button></p>}
        </div>}</>}
    </section>;
}

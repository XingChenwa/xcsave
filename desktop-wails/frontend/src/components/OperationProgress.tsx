import {uiText} from '../i18n';
import {useEffect, useState} from 'react';
import {prettySize} from '../lib/format';
import {Icon} from './Icon';
import './operation-progress.css';

export type OperationState = {
    phase: string; startedAt?: number; phaseStartedAt?: number;
    filesDone?: number; filesTotal?: number;
    uploadedBytes?: number; uploadTotalBytes?: number;
    downloadedBytes?: number; downloadTotalBytes?: number;
};
const labels: Record<string,string> = {
    get preparing() { return uiText("准备文件"); },get copying() { return uiText("校验并复制备份"); },get uploading() { return uiText("上传文件"); },get processing() { return uiText("服务处理中"); },
    get downloading() { return uiText("接收结果"); },get importing() { return uiText("生成存档工作区"); },get verifying() { return uiText("验证文件"); },get complete() { return uiText("已完成"); },get failed() { return uiText("操作未完成"); },
};
export function elapsedLabel(ms: number) {
    const seconds=Math.max(0,Math.floor(ms/1000));
    return seconds<60 ? seconds+uiText(" 秒") : Math.floor(seconds/60)+uiText(" 分 ")+seconds%60+uiText(" 秒");
}
export function OperationProgress({state, label, stages}: {
    state:OperationState;label?:string;stages?:string[];
}) {
    const [started]=useState(()=>Date.now());
    const [now,setNow]=useState(()=>Date.now());
    useEffect(()=>{const timer=window.setInterval(()=>setNow(Date.now()),1000);return()=>window.clearInterval(timer);},[]);
    const {phase}=state;
    const total=phase==='uploading'?state.uploadTotalBytes:phase==='downloading'?state.downloadTotalBytes:0;
    const done=phase==='uploading'?state.uploadedBytes:phase==='downloading'?state.downloadedBytes:0;
    const percent=total && total>0 ? Math.round(Math.max(0,Math.min(1,(done||0)/total))*100) : undefined;
    const title=label||labels[phase]||uiText('正在处理');
    const current=stages?.indexOf(phase) ?? -1;
    const seconds=now-(state.phaseStartedAt||state.startedAt||started);
    return <div className="operation-progress">
        {stages && <ol className="operation-stages" aria-label={uiText("处理步骤")}>{stages.map((step,index)=>
            <li key={step} aria-current={step===phase?'step':undefined} className={index<current?'is-done':''}>
                <span>{index<current?<Icon name="check" size={11}/>:index+1}</span>{labels[step]||step}
            </li>)}</ol>}
        <div className="operation-progress-heading"><strong>{title}</strong>
            <span>{percent!==undefined?percent+'%':uiText("进行中")}</span></div>
        <div className={'operation-progress-bar'+(percent===undefined?' is-indeterminate':'')}
            role="progressbar" aria-label={title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}
            aria-valuetext={percent===undefined?uiText("正在处理，暂未提供百分比"):percent+'%'}>
            <span style={percent!==undefined?{width:percent+'%'}:undefined}/>
        </div>
        <div className="operation-progress-info">
            <span>{total && total>0 ? prettySize(done||0)+' / '+prettySize(total)
                : phase==='processing' ? uiText("已等待 ")+elapsedLabel(seconds) : uiText("本步骤已用 ")+elapsedLabel(seconds)}</span>
            <span>{uiText("总计")} {elapsedLabel(now-(state.startedAt||started))}</span>
        </div>
        {!!state.filesTotal && <small>{uiText("已完成")} {state.filesDone||0} / {state.filesTotal} {uiText("个文件")}</small>}
        {phase==='processing' && <p className="operation-progress-note">{uiText("服务正在处理，完成后会自动进入下一步。当前未提供剩余时间。")}</p>}
    </div>;
}

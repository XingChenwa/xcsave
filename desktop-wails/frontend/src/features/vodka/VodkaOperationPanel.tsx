import {useEffect,useState} from 'react';
import {Icon} from '../../components/Icon';
import {elapsedLabel} from '../../components/OperationProgress';
import {uiText} from '../../i18n';
import type {VodkaFeedback} from './useVodkaOperation';
import './progress.css';

export function VodkaOperationPanel({state,onClose,onViewResult,inline=false}:{state:VodkaFeedback|null;onClose:()=>void;onViewResult?:()=>void;inline?:boolean}) {
    const [now,setNow]=useState(()=>Date.now());
    const active=state?.status==='busy';
    useEffect(()=>{if(!active)return;const timer=setInterval(()=>setNow(Date.now()),1000);return()=>clearInterval(timer);},[active]);
    if(!state)return null;
    const measured=!!state.steps && !!state.step;
    const completed=state.status==='done' ? (state.steps||1) : Math.max(0,(state.step||1)-1);
    const total=state.steps||1;
    const description=measured ? `${uiText('当前步骤')} ${state.step} / ${state.steps}` : uiText('进行中');
    return <aside className={'vodka-progress'+(inline?' is-inline':'')} data-status={state.status} aria-label={uiText('VODKA 操作进度')}>
        <header><span className={active?'vodka-progress-spin':''}><Icon name={active?'refresh':state.status==='done'?'check-circle':'info'} size={18}/></span>
            <strong>{state.title}</strong>
            {!active&&<button type="button" className="btn sm" aria-label={uiText('关闭进度提示')} onClick={onClose}><Icon name="x" size={15}/></button>}
        </header>
        <div role={state.status==='error'?'alert':'status'} aria-live={state.status==='error'?'assertive':'polite'}><b>{state.message}</b>
            {state.notice&&<p>{state.notice}</p>}{state.error&&<p className="vodka-progress-error">{state.error}</p>}</div>
        {(active||state.status==='done')&&<div className={'vodka-progress-track'+(active&&!measured?' is-indeterminate':'')} role="progressbar"
            aria-label={state.title} aria-valuemin={0} aria-valuemax={total} aria-valuenow={active&&!measured?undefined:completed}
            aria-valuetext={state.status==='done'?uiText('已完成'):measured?description+' · '+state.message:state.message}>
            <span style={active&&!measured?undefined:{width:`${completed/total*100}%`}}/>
        </div>}
        <footer><span>{active?description:uiText(state.status==='done'?'已完成':state.status==='cancel'?'已取消':'未完成')}</span>
            <span aria-live="off">{uiText('已用 ')}{elapsedLabel((state.finishedAt||now)-state.startedAt)}</span></footer>
        {active&&<small>{uiText(state.progressUnavailable?'暂时无法读取详细进度，操作仍在继续，请等待结果。':'步骤完成后会自动更新，请勿重复操作。')}</small>}
        {!active&&onViewResult&&<button type="button" className="btn sm" onClick={onViewResult}>{uiText('查看生成的副本')}</button>}
    </aside>;
}

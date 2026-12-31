import {useEffect,useRef,useState} from 'react';
import {backend} from '../../api';
import {Icon} from '../../components/Icon';
import {uiText} from '../../i18n';
import {cleanError} from '../../lib/format';
import type {VodkaBatchResult} from './types';

export function PCSaveSuccessDialog({result,onClose}:{result:VodkaBatchResult;onClose:()=>void}) {
    const ref=useRef<HTMLDialogElement>(null);
    const [error,setError]=useState('');
    useEffect(()=>{const node=ref.current!;node.showModal();return()=>node.close();},[]);
    const complete=!result.failed&&result.pending.length===0;
    const written=result.completed.filter(row=>!row.unchanged);
    return <dialog ref={ref} className="pc-result-dialog" aria-labelledby="pc-result-title" onCancel={event=>{event.preventDefault();onClose();}}>
        <button type="button" className="btn sm pc-result-close" aria-label={uiText('关闭')} onClick={onClose}><Icon name="x" size={18}/></button>
        <div className={'pc-result-symbol'+(complete?' is-done':'')}><Icon name={complete?'check-circle':'alert'} size={30}/></div>
        <h2 id="pc-result-title">{uiText(complete?'存档替换完成':'部分槽位尚未完成')}</h2>
        <p>{complete?`${uiText('已替换并校验')} ${written.length} ${uiText('个槽位。原始备份已保留。')}`:
            `${uiText('已处理')} ${result.completed.length} / ${result.total} ${uiText('个槽位；其余槽位尚未完成，请检查下方原因。')}`}</p>
        {result.completed.some(row=>row.unchanged)&&<p>{uiText('内容相同的槽位已保留，没有重复写入。')}</p>}
        {result.failed&&<p className="pc-inline-error" role="alert">{result.failed}</p>}
        <div className="pc-result-entries">{result.completed.map(row=><div key={row.record}><strong>{row.slot}</strong><span>{row.unchanged?uiText('内容相同'):`v${row.version} · ${uiText('已校验')}`}</span></div>)}
            {result.pendingSlots?.map(slot=><div key={slot}><strong>{slot}</strong><span>{uiText('尚未完成')}</span></div>)}</div>
        {written.some(row=>row.backup)&&<details className="pc-result-backups"><summary>{uiText('查看原始备份位置')}</summary>{written.map(row=>row.backup&&<p key={row.record}><strong>{row.slot}</strong><code>{row.backup}</code></p>)}</details>}
        {complete&&<>
            <p className="pc-result-hint">{uiText('请先在游戏中确认读取正常，再恢复云同步。')}</p>
            <aside className="pc-result-support"><Icon name="heart" size={20}/><div><strong>{uiText('让更多好内容持续更新')}</strong>
                <p>{uiText('如果 xcsave 帮到了你，欢迎支持这个免费开源项目。你的支持会帮助我们持续更新内容与修改器。')}</p>
                <a href="https://support.q2.hk/" target="_blank" rel="noopener noreferrer" onClick={event=>{event.preventDefault();setError('');void backend.openSupportAuthor().catch(cause=>setError(cleanError(cause)));}}>{uiText('支持这个项目')}<Icon name="external" size={13}/></a></div></aside>
        </>}
        {error&&<p className="pc-inline-error" role="alert">{error}</p>}
        <footer><button type="button" className="btn primary" autoFocus onClick={onClose}>{uiText('完成')}</button></footer>
    </dialog>;
}

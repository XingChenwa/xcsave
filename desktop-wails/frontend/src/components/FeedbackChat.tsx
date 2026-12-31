import {language,uiText} from '../i18n';
import {useCallback,useEffect,useRef,useState} from 'react';
import {backend} from '../api';
import {cleanError} from '../lib/format';
export function stamp(t:number){return new Date(t*1000).toLocaleString(language,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false});}
// Keep the export stable for the message center; feedback is a read-only record.
export function FeedbackChat({initial=0}:{initial?:number}){
 const [threads,setThreads]=useState<NonNullable<Awaited<ReturnType<typeof backend.feedbackThreads>>>>([]);
 const [messages,setMessages]=useState<NonNullable<Awaited<ReturnType<typeof backend.feedbackMessages>>>>([]);
 const [active,setActive]=useState(initial),[error,setError]=useState('');const seq=useRef(0);
 const read=useCallback(async()=>{const key=++seq.current;try{const [items,log]=await Promise.all([backend.feedbackThreads(),active?backend.feedbackMessages(active):Promise.resolve([])]);if(key===seq.current){setThreads(items||[]);setMessages(log||[]);setError('')}}catch(e){if(key===seq.current)setError(cleanError(e))}},[active]);
 useEffect(()=>{setMessages([]);void read();return()=>{seq.current++}},[read]);
 const current=threads.find(t=>t.id===active);
 return <section className="support-chat"><aside><div>{threads.map(t=><button key={t.id} className="ticket" aria-pressed={t.id===active} onClick={()=>setActive(t.id)}><strong>{t.body}</strong><small>#{t.id} · {uiText(t.closed?'已处理':'处理中')} · {stamp(t.updated)}</small></button>)}</div>{!threads.length&&<small>{uiText('还没有反馈记录，可通过「新建反馈」提交问题。')}</small>}</aside><section className="support-content"><header className="feedback-thread-head"><div><strong>{active?uiText('反馈记录 #')+active:uiText('我的反馈')}</strong><small>{uiText('仅展示提交记录、处理状态和结果。此处不提供聊天回复。')}{current?' · '+uiText(current.closed?'已处理':'处理中'):''}</small></div><button className="btn sm" onClick={()=>void read()}>{uiText('刷新')}</button></header>{error&&<p role="alert" className="share-error">{error}</p>}<div className="support-log">{!active&&<p>{uiText('选择一条反馈查看详情。')}</p>}{messages.map(m=><article key={m.id} className={m.staff?'':'mine'}><small>{uiText(m.staff?'处理结果':'提交内容')}　{stamp(m.created)}</small><p>{m.body}</p></article>)}</div></section></section>;
}

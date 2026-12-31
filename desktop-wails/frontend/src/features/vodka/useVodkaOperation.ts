import {useEffect, useRef, useState} from 'react';
import {backend} from '../../api';
import {uiText} from '../../i18n';
import {cleanError,isCancelled} from '../../lib/format';
import {TaskCancelled, trackTask} from '../desktop/tasks';

export type VodkaFeedback = {
    title: string; status: 'busy'|'done'|'error'|'cancel'; message: string;
    startedAt: number; finishedAt?: number; step?: number; steps?: number;
    notice?: string; error?: string; progressUnavailable?: boolean; resultId?: string;
};
export type VodkaCall = <T>(message: string, kind: string|undefined, task: () => Promise<T>) => Promise<T>;
export type VodkaRun = <T>(title: string, task: () => Promise<T>) => Promise<T|undefined>;

export function useVodkaOperation(enabled: boolean) {
    const [feedback,setFeedback] = useState<VodkaFeedback|null>(()=>enabled?{
        title:uiText('读取 VODKA 存档'),status:'busy',message:uiText('正在读取存档列表…'),startedAt:Date.now(),
    }:null);
    const lock=useRef(false), mounted=useRef(true), sequence=useRef(0);
    const stage=useRef<{kind:string;ignore:string;sequence:number}|null>(null);
    const notice=useRef('');
    useEffect(()=>{mounted.current=true;return()=>{mounted.current=false;};},[]);
    function update(change: (previous: VodkaFeedback) => VodkaFeedback) {
        if(mounted.current)setFeedback(previous=>previous?change(previous):previous);
    }
    const setNotice=(message:string)=>{notice.current=message;update(previous=>({...previous,notice:message}));};

    const call:VodkaCall=async(message,kind,task)=>{
        const token=++sequence.current;
        stage.current=null;
        update(previous=>({...previous,message,step:undefined,steps:undefined,progressUnavailable:false}));
        if(kind) {
            let before='';
            try {before=(await backend.vodkaOperationProgress())?.id||'';}catch {/* A missing detail feed must not block the operation. */}
            stage.current={kind,ignore:before,sequence:token};
        }
        try {return await task();}
        finally {if(stage.current?.sequence===token)stage.current=null;}
    };

    const run:VodkaRun=async(title,task)=>{
        if(!enabled || lock.current)return;
        lock.current=true;notice.current='';
        const startedAt=Date.now();
        if(mounted.current)setFeedback({title,status:'busy',message:uiText('正在准备操作…'),startedAt});
        let alive=true,timer:ReturnType<typeof setTimeout>|undefined;
        const poll=async()=>{
            const current=stage.current;
            if(current) {
                try {
                    const value=await backend.vodkaOperationProgress();
                    if(alive && stage.current===current && value?.id && value.id!==current.ignore && value.kind===current.kind && value.status==='busy') {
                        const prefix=['正在生成导入副本','正在备份、替换并校验'].find(label=>value.message.startsWith(label+'：'));
                        const message=prefix?uiText(prefix)+' · '+value.message.slice(prefix.length+1):uiText(value.message);
                        update(previous=>({...previous,message,step:value.step,steps:value.steps,progressUnavailable:false}));
                    }
                } catch {if(alive && stage.current===current)update(previous=>({...previous,progressUnavailable:true}));}
            }
            if(alive)timer=setTimeout(poll,250);
        };
        void poll();
        try {
            const result=await trackTask(title,task);
            update(previous=>({...previous,status:'done',message:uiText('操作已完成'),notice:notice.current,finishedAt:Date.now(),progressUnavailable:false}));
            return result;
        } catch(error) {
            const cancelled=error instanceof TaskCancelled || isCancelled(cleanError(error));
            update(previous=>({...previous,status:cancelled?'cancel':'error',message:uiText(cancelled?'已取消本次操作':'操作未完成'),
                error:cancelled?undefined:cleanError(error),notice:notice.current,finishedAt:Date.now(),progressUnavailable:false}));
        } finally {
            alive=false;if(timer)clearTimeout(timer);stage.current=null;lock.current=false;
        }
    };
    return {feedback,busy:feedback?.status==='busy',run,call,setNotice,setResult:(id:string)=>update(previous=>({...previous,resultId:id})),dismiss:()=>setFeedback(null)};
}

import {useEffect, useState} from 'react';
import {uiText} from '../i18n';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import {readPreferredConsole} from '../features/ps5-workflow/model';
import type {PS5Console} from '../types';

export function preferredImportConsole(consoles:PS5Console[],hostId:string) {
    if(hostId)return consoles.find(console=>console.hostId.toLowerCase()===hostId.toLowerCase())||null;
    return consoles.length===1?consoles[0]:null;
}

export function usePS5ImportTarget(enabled:boolean,hostHint='') {
    const [revision,setRevision]=useState(0);
    const [target,setTarget]=useState<{console:PS5Console|null;state:'checking'|'paired'|'unpaired'|'unknown';error:string}>({console:null,state:'unknown',error:''});
    useEffect(()=>{
        if(!enabled)return;
        let active=true;
        let timer:ReturnType<typeof setTimeout>|undefined;
        const deadline=<T,>(work:Promise<T>)=>Promise.race([work,new Promise<never>((_,reject)=>{timer=setTimeout(()=>reject(Error(uiText('检查主机状态超时，请到设备页重新检查连接。'))),12000);})]);
        setTarget({console:null,state:'checking',error:''});
        void (async()=>{
            try {
                const result=await deadline((async()=>{
                    const console=preferredImportConsole(await backend.discoverPS5(),readPreferredConsole()||hostHint);
                    if(!console)return {console:null,state:'unknown' as const,error:''};
                    const paired=await backend.ps5PairingAvailable(console.hostId,console.firmware);
                    return {console,state:paired?'paired' as const:'unpaired' as const,error:''};
                })());
                if(active)setTarget(result);
            }catch(e){if(active)setTarget({console:null,state:'unknown',error:cleanError(e)});}
            finally{if(timer!==undefined)clearTimeout(timer);}
        })();
        return()=>{active=false;if(timer!==undefined)clearTimeout(timer);};
    },[enabled,hostHint,revision]);
    return {...target,refresh:()=>setRevision(value=>value+1)};
}

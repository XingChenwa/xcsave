import {useState} from 'react';
import {backend} from '../api';
import {uiText} from '../i18n';
import {copyText} from '../lib/clipboard';
import {Icon} from './Icon';
import './browser-authorization-link.css';

// Authorization URLs stay in memory and are never added to diagnostics.
export function BrowserAuthorizationLink({url,account=false,bridged=true,expiresAt}:{url:string;account?:boolean;bridged?:boolean;expiresAt?:number}) {
    const [notice,setNotice]=useState('');
    const label=uiText(account?'登录链接':'授权链接');
    async function open(){
        setNotice(uiText('正在打开浏览器…'));
        let timer:ReturnType<typeof setTimeout>|undefined;
        try {
            const opening=bridged?backend.openHTTPS(url):Promise.resolve(window.open(url,'_blank','noopener'));
            await Promise.race([opening,new Promise<never>((_,reject)=>{timer=setTimeout(()=>reject(Error('timeout')),3000);})]);
            setNotice(uiText('已请求打开浏览器，未打开时可复制链接手动访问。'));
        }catch{setNotice(uiText('浏览器未能打开，请复制下方链接到浏览器完成登录。'));}
        finally{if(timer!==undefined)clearTimeout(timer);}
    }
    async function copy(){try{await copyText(url);setNotice(uiText(account?'登录链接已复制':'授权链接已复制'));}catch{setNotice(uiText('复制失败，请选中下方链接手动复制。'));}}
    return <section className="browser-authorization-link" aria-label={uiText(account?'手动登录':'手动授权')}>
        <label>{label}<input aria-label={label} readOnly value={url} spellCheck={false} onFocus={event=>event.currentTarget.select()}/></label>
        <div className="browser-authorization-actions"><button type="button" className="btn primary sm" onClick={()=>void open()}><Icon name="external" size={15}/>{uiText(account?'打开登录页':'打开授权页')}</button><button type="button" className="btn sm" onClick={()=>void copy()}><Icon name="copy" size={15}/>{uiText(account?'复制登录链接':'复制授权链接')}</button></div>
        {expiresAt&&<small>{uiText('链接有效至')} {new Date(expiresAt*1000).toLocaleTimeString()}</small>}
        {notice&&<p role="status">{notice}</p>}
    </section>;
}

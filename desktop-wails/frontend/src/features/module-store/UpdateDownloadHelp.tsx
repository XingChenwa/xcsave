import {useState, type MouseEvent} from 'react';
import {uiText} from '../../i18n';
import {openLink, officialGroup} from '../../lib/links';
import {copyText} from '../../lib/clipboard';
import {Icon} from '../../components/Icon';
import './update-download-help.css';

export const clientReleasePage='https://github.com/XingChenwa/xcsave/releases';
export function isUpdateDownloadFailure(message:string) {
    return /更新下载线路均未成功|自动下载更新暂时不可用|无法下载客户端更新/.test(message);
}
export function updateDownloadFailureText(message:string) {
    return isUpdateDownloadFailure(message)?uiText('自动下载更新暂时不可用，请重试或手动下载安装包。'):message;
}
export function UpdateDownloadHelp({bridged,version}:{bridged:boolean;version?:string}) {
    const [notice,setNotice]=useState('');
    const release=/^\d+\.\d+\.\d+$/.test(version||'')?clientReleasePage+'/tag/v'+version:clientReleasePage+'/latest';
    async function open(event:MouseEvent<HTMLAnchorElement>,url:string) {
        if(!bridged)return;
        event.preventDefault();setNotice(uiText('正在打开浏览器…'));
        let timer:ReturnType<typeof setTimeout>|undefined;
        try{await Promise.race([openLink(url,true),new Promise<never>((_,reject)=>{timer=setTimeout(()=>reject(Error('timeout')),3000);})]);setNotice(uiText('已请求打开浏览器，也可复制下载地址手动访问。'));}catch{setNotice(uiText('无法打开浏览器，请复制下载地址后手动访问。'));}finally{if(timer!==undefined)clearTimeout(timer);}
    }
    return <aside className="update-download-help" aria-label={uiText('手动下载更新')}>
        <div className="update-download-help-title"><Icon name="download" size={17}/><strong>{uiText('也可以手动下载安装包')}</strong></div>
        <p>{uiText('自动下载未成功时，可前往 GitHub 发布页下载，或加入 QQ 群 752968020 获取帮助。')}</p>
        <div className="update-download-help-actions">
            <a className="btn sm" href={release} target="_blank" rel="noopener noreferrer" onClick={event=>void open(event,release)}>GitHub {uiText('发布页')}<Icon name="external" size={13}/></a>
            <a className="btn sm" href={officialGroup} target="_blank" rel="noopener noreferrer" onClick={event=>void open(event,officialGroup)}>{uiText('QQ群')} 752968020<Icon name="external" size={13}/></a>
            <button type="button" className="btn ghost sm" onClick={()=>void copyText(release).then(()=>setNotice(uiText('下载地址已复制'))).catch(()=>setNotice(uiText('复制失败，请手动复制下方地址。')))}>{uiText('复制下载地址')}</button>
        </div>
        {notice&&<div className="update-download-help-notice" role="status"><span>{notice}</span><input aria-label={uiText('手动下载地址')} value={release} readOnly onFocus={event=>event.target.select()}/></div>}
    </aside>;
}

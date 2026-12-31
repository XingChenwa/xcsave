import {uiText} from '../i18n';
import {useEffect,useLayoutEffect,useRef,useSyncExternalStore} from 'react';
import {createPortal} from 'react-dom';
import {Icon} from './Icon';
import {cancelDesktopDialogs,finishDesktopDialog,getDesktopDialog,subscribeDesktopDialogs,type DialogRequest} from '../lib/desktopDialogs';
import './desktop-dialog.css';

function PromptWindow({request}: {request:DialogRequest}) {
    const ref=useRef<HTMLDialogElement>(null);
    const safe=useRef<HTMLButtonElement>(null);
    const finish=(yes:boolean)=>finishDesktopDialog(request.id,yes);
    useLayoutEffect(()=>{
        const dialog=ref.current!;
        dialog.showModal();
        safe.current?.focus({preventScroll:true});
        return ()=>{
            dialog.close();
            const target=request.returnFocus;
            if(target?.isConnected&&!getDesktopDialog()) {
                const parent=target.closest('dialog');
                if(!parent||parent.open)target.focus({preventScroll:true});
            }
        };
    },[request]);
    return createPortal(<dialog ref={ref} className="desktop-prompt" data-tone={request.tone||'neutral'}
        role="alertdialog" aria-modal="true" aria-labelledby={'desktop-prompt-title-'+request.id}
        aria-describedby={'desktop-prompt-message-'+request.id}
        onCancel={event=>{event.preventDefault();finish(false);}}>
        <div className="desktop-prompt-caption"><img src="/brand-icon.png" alt=""/><span>xcsave</span>
            <button type="button" className="desktop-prompt-close" aria-label={uiText("关闭提示")} onClick={()=>finish(false)}><Icon name="x" size={15}/></button>
        </div>
        <div className="desktop-prompt-content">
            <span className="desktop-prompt-icon"><Icon name={request.tone==='danger'||request.tone==='warning'?'alert':'info'} size={23}/></span>
            <div><h2 id={'desktop-prompt-title-'+request.id}>{request.title}</h2>
                <p id={'desktop-prompt-message-'+request.id}>{request.message}</p>
                {request.detail&&<pre>{request.detail}</pre>}
            </div>
        </div>
        <footer><span className="desktop-prompt-key"><kbd>Esc</kbd>{request.notice?uiText("关闭"):uiText("取消")}</span>
            {!request.notice&&<button type="button" ref={safe} className="btn" onClick={()=>finish(false)}>{request.cancelText||uiText('取消')}</button>}
            <button type="button" ref={request.notice?safe:undefined} className={'btn '+(request.tone==='danger'?'danger':'primary')} onClick={()=>finish(true)}>{request.confirmText||(request.notice?uiText("知道了"):uiText("确认"))}</button>
        </footer>
    </dialog>,document.body);
}

export function DesktopDialogHost() {
    const request=useSyncExternalStore(subscribeDesktopDialogs,getDesktopDialog,()=>null);
    useEffect(()=>()=>cancelDesktopDialogs(),[]);
    return request?<PromptWindow key={request.id} request={request}/>:null;
}

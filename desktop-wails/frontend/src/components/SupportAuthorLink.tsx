import {language, uiText} from '../i18n';
import {themeText} from '../theme/engine';
import {useEffect, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import {Icon} from './Icon';
import './support-author.css';

type Contributor = {name: string; role: string; note: string; link: string};
const supportWebsite = 'https://support.q2.hk/';
const projectRepository = 'https://github.com/XingChenwa/xcsave';

function ProjectOpenSource({bridged = true}: {bridged?: boolean}) {
    const [error, setError] = useState('');
    async function openRepository(event: {preventDefault: () => void}) {
        event.preventDefault();
        setError('');
        if (!bridged) {
            window.open(projectRepository, '_blank', 'noopener');
            return;
        }
        try { await backend.openHTTPS(projectRepository); }
        catch (cause) { setError(cleanError(cause)); }
    }
    return <div className="project-open-source">
        <strong>{uiText("此项目开源免费")}</strong>
        <a href={projectRepository} target="_blank" rel="noopener noreferrer" onClick={event => void openRepository(event)}>
            {projectRepository}<Icon name="external" size={13}/>
        </a>
        <p>{uiText("公开代码与开源范围见仓库说明。如有其他建议，欢迎修改客户端，并在 PR 中附上说明与截图。")}</p>
        {error && <p className="upload-support-error" role="alert">{error}</p>}
    </div>;
}

/** Shown only after the console confirms a successful return. */
export function UploadSuccessSupport({compact=false}: {compact?:boolean}) {
    const [error, setError] = useState('');
    async function openSite(event: {preventDefault: () => void}) {
        event.preventDefault();
        setError('');
        try {
            await backend.openSupportAuthor();
        } catch (cause) {
            setError(cleanError(cause));
        }
    }
    if(compact)return <aside className="upload-success-support is-compact" aria-label={uiText('支持这个项目')}>
        <div><strong><Icon name="heart" size={16}/>{uiText('让下一次冒险，也一样顺利。')}</strong><small>{uiText('xcsave · 开源免费')}</small></div>
        <nav><a href={supportWebsite} target="_blank" rel="noopener noreferrer" onClick={event=>void openSite(event)}>{uiText('支持项目')}<Icon name="external" size={12}/></a><a href={projectRepository} target="_blank" rel="noopener noreferrer" onClick={event=>{event.preventDefault();void backend.openHTTPS(projectRepository).catch(e=>setError(cleanError(e)));}}>GitHub<Icon name="external" size={12}/></a></nav>
        {error&&<p className="upload-support-error" role="alert">{error}</p>}
    </aside>;
    return <aside className="upload-success-support" aria-label={uiText("支持这个项目")}>
        <strong><Icon name="heart" size={17}/>{uiText("支持这个项目")}</strong>
        <p>{uiText("如果 xcsave 帮到了你，欢迎支持这个免费开源项目。你的支持会帮助我们持续更新内容与修改器。")}</p>
        <a href={supportWebsite} target="_blank" rel="noopener noreferrer" onClick={event => void openSite(event)}>
            {uiText("支持这个项目")}<Icon name="external" size={13}/>
        </a>
        <ProjectOpenSource/>
        {error && <p className="upload-support-error" role="alert">{error}</p>}
    </aside>;
}

/** Entry to the supporter sheet: a sidebar item, a button, or an About card. */
export function SupportAuthorLink({bridged, sidebar = false, card = false}: {bridged: boolean; sidebar?: boolean; card?: boolean}) {
    const [open, setOpen] = useState(false);
    const show = (event: {preventDefault: () => void}) => {
        event.preventDefault();
        setOpen(true);
    };
    const sheet = open && createPortal(<SupportSheet bridged={bridged} onClose={() => setOpen(false)}/>, document.body);
    if (card) {
        return <>
            <button type="button" className="about-link is-support" onClick={show}>
                <i><Icon name="heart" size={18}/></i>
                <span>
                    <strong>{uiText("支持这个项目")}</strong>
                    <small>{uiText("查看支持者名单，帮助 xcsave 持续开发")}</small>
                </span>
                <em>{uiText("查看")}<Icon name="chevron-right" size={13}/></em>
            </button>
            {sheet}
        </>;
    }
    const label = sidebar ? themeText('nav.support', language, uiText("支持这个项目")) : uiText("支持这个项目");
    return <>
        <a className={sidebar ? 'side-item support-author-link' : 'btn soft support-author-link'}
            href={supportWebsite} target="_blank" rel="noopener noreferrer" title={label}
            onClick={show}>
            {sidebar ? <span className="side-item-icon"><Icon name="heart" size={20}/></span> : <Icon name="heart" size={16}/>}
            <span className={sidebar ? 'side-item-label' : undefined}>{label}</span>
            {!sidebar && <Icon name="external" size={14}/>}
        </a>
        {sheet}
    </>;
}

function SupportSheet({bridged, onClose}: {bridged: boolean; onClose: () => void}) {
    const ref = useRef<HTMLDialogElement>(null);
    const [rows, setRows] = useState<Contributor[] | null>(bridged ? null : []);
    const [error, setError] = useState('');
    useEffect(() => {
        const dialog = ref.current!;
        dialog.showModal();
        let stop = false;
        if (bridged) {
            void backend.contributors().then(list => {
                if (!stop) setRows(list);
            }).catch(cause => {
                if (!stop) {
                    setRows([]);
                    setError(cleanError(cause));
                }
            });
        }
        return () => {
            stop = true;
            dialog.close();
        };
    }, [bridged]);
    async function openSite() {
        setError('');
        if (!bridged) {
            window.open(supportWebsite, '_blank', 'noopener');
            return;
        }
        try {
            await backend.openSupportAuthor();
        } catch (cause) {
            setError(cleanError(cause));
        }
    }
    async function openLink(link: string) {
        setError('');
        if (!bridged) {
            window.open(link, '_blank', 'noopener');
            return;
        }
        try {
            await backend.openHTTPS(link);
        } catch (cause) {
            setError(cleanError(cause));
        }
    }
    return <dialog ref={ref} className="support-sheet" aria-labelledby="support-sheet-title"
        onCancel={event => {
            event.preventDefault();
            onClose();
        }}>
        <header className="support-sheet-hero">
            <button type="button" className="support-sheet-close" aria-label={uiText("关闭")} onClick={onClose}><Icon name="x" size={16}/></button>
            <span className="support-sheet-heart"><Icon name="heart" size={26}/></span>
            <h2 id="support-sheet-title">{uiText("支持这个项目")}</h2>
            <p>{uiText("xcsave 免费提供，由社区维护。你的支持让它继续更新，也让更多游戏的存档得到照顾。")}</p>
            <button type="button" className="btn primary" onClick={() => void openSite()}>
                <Icon name="heart" size={15}/>{uiText("前往支持页面")}<Icon name="external" size={13}/>
            </button>
        </header>
        <div className="support-sheet-body">
            <ProjectOpenSource bridged={bridged}/>
            <div className="support-sheet-heading">
                <h3>{uiText("感谢这些支持者")}</h3>
                {rows && bridged && !!rows.length && <span>{rows.length} {uiText("位")}</span>}
            </div>
            {error && <p className="support-sheet-error" role="alert">{error}</p>}
            {rows === null && <p className="support-sheet-note">{uiText("正在读取支持者…")}</p>}
            {rows && !bridged && <p className="support-sheet-note">{uiText("网页预览没有连接服务。桌面客户端会显示管理中心添加的支持者。")}</p>}
            {rows && bridged && !rows.length && !error && (
                <div className="support-sheet-empty">
                    <Icon name="sparkles" size={22}/>
                    <strong>{uiText("第一个名字还空着")}</strong>
                    <span>{uiText("支持者的名字与称号由管理员核实后添加到这里。")}</span>
                </div>
            )}
            {rows && bridged && !!rows.length && <ul className="support-people">
                {rows.map((person, index) => <li key={person.name + index}>
                    <b aria-hidden="true">{Array.from(person.name)[0]}</b>
                    <div>
                        <strong>{person.name}{person.role && <em>{person.role}</em>}</strong>
                        {person.note && <p>{person.note}</p>}
                        {person.link && <button type="button" onClick={() => void openLink(person.link)}>{uiText("访问链接")}<Icon name="external" size={11}/></button>}
                    </div>
                </li>)}
            </ul>}
            <p className="support-sheet-foot">{uiText("名单由管理员核实后添加，不包含模块原作者。")}</p>
        </div>
    </dialog>;
}

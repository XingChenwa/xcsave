import {uiText} from '../i18n';
import {useAccess} from '../pages/LoginPage';
import {FeedbackChat, stamp} from './FeedbackChat';
import {notify} from '../features/desktop/PersonalSettings';
import {useCallback, useEffect, useRef, useState, type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import {Icon} from './Icon';

function Modal({children, close, title, inbox = false}: {children: ReactNode; close?: () => void; title: string; inbox?: boolean}) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const el = ref.current!;
        el.showModal();
        return () => el.close();
    }, []);
    return createPortal(
        <dialog
            ref={ref}
            className={inbox ? 'save-dialog mail-window message-center' : 'save-dialog feedback-compose'}
            aria-label={title}
            onCancel={(e) => {
                e.preventDefault();
                close?.();
            }}
        >
            <header>
                <h2>{title}</h2>
                {close && (
                    <button type="button" className="btn sm" onClick={close} aria-label={uiText("关闭")}>
                        <Icon name="x" size={16} />
                    </button>
                )}
            </header>
            {children}
        </dialog>,
        document.body,
    );
}

export function FeedbackDialog({saveID = '', close}: {saveID?: string; close: () => void}) {
    const [text, setText] = useState('');
    const [email,setEmail]=useState('');
    const [category,setCategory]=useState('PS5 传输'),[steps,setSteps]=useState(''),[expected,setExpected]=useState('');
    const [busy, setBusy] = useState(false);
    const [success, setSuccess] = useState(false);
    const [error, setError] = useState('');
    async function send() {
        if (!text.trim() || busy) return;
        if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())) {setError(uiText("请填写有效的联系邮箱"));return;}
        setBusy(true);
        try {
            const body=saveID?text.trim():`【${category}】\n${text.trim()}${steps.trim()?'\n\n操作步骤：\n'+steps.trim():''}${expected.trim()?'\n\n期望结果：\n'+expected.trim():''}`;
            if(body.length>1800)throw Error(uiText('反馈总长度不能超过 1800 字，请精简后提交'));
            setError('');
            await backend.submitFeedback(saveID, email.trim(), body);
            setSuccess(true);
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    return (
        <Modal title={saveID ? uiText("举报存档") : uiText("问题反馈")} close={busy ? undefined : close}>
            {success ? (
                <>
                    <p role="status">{uiText("已提交，可在「我的反馈」查看处理状态和结果。")}</p>
                    <footer>
                        <button className="btn primary" onClick={close}>
                            {uiText("完成")}</button>
                    </footer>
                </>
            ) : (
                <>
                    <label>{uiText('联系邮箱（必填）')}<input type="email" required autoComplete="email" maxLength={254} value={email} disabled={busy} onChange={e=>setEmail(e.target.value)} placeholder="name@example.com"/></label>
                    {!saveID && <><p className="feedback-intro">{uiText('请留下联系邮箱。提交后可在「我的反馈」查看记录和处理结果，此处不提供聊天回复。')}</p><label>{uiText('问题分类')}<select value={category} disabled={busy} onChange={e=>setCategory(e.target.value)}>{['PS5 传输','存档编辑','下载与商店','界面显示','其他建议'].map(value=><option key={value}>{uiText(value)}</option>)}</select></label></>}
                    <label>
                        {saveID ? uiText("举报原因") : uiText("问题或建议")}
                        <textarea
                            rows={5}
                            placeholder={saveID ? uiText("请说明这个存档存在的问题") : uiText("请描述操作步骤和遇到的问题")}
                            maxLength={1800}
                            value={text}
                            disabled={busy}
                            onChange={(e) => setText(e.target.value)}
                        />
                    </label>
                    {!saveID && <div className="feedback-details"><label>{uiText('操作步骤（选填）')}<textarea rows={3} maxLength={600} value={steps} disabled={busy} onChange={e=>setSteps(e.target.value)} placeholder={uiText('从哪个页面开始，点击了什么，在哪一步出现问题')}/></label><label>{uiText('期望结果（选填）')}<textarea rows={2} maxLength={300} value={expected} disabled={busy} onChange={e=>setExpected(e.target.value)}/></label></div>}
                    <small>{uiText("请勿填写密码、验证码等敏感信息。")}</small>
                    {error && (
                        <p role="alert" className="share-error">
                            {error}
                        </p>
                    )}
                    <footer>
                        <button
                            className="btn primary"
                            disabled={busy || !text.trim() || !email.trim()}
                            onClick={() => void send()}
                        >
                            {busy ? uiText("正在提交…") : uiText("提交")}
                        </button>
                    </footer>
                </>
            )}
        </Modal>
    );
}

export function InboxButton() {
    const {userId, requireLogin} = useAccess();
    const [open, setOpen] = useState(false);
    useEffect(() => {
        if (!userId) setOpen(false);
    }, [userId]);
    if (!userId)
        return (
            <button
                className="studio-icon-btn inbox-button"
                aria-label={uiText("消息中心")}
                title={uiText("消息中心")}
                onClick={() =>
                    void requireLogin(uiText("查看消息和反馈记录")).then((ok) => {
                        if (ok) setOpen(true);
                    })
                }
            >
                <Icon name="bell" size={18} />
            </button>
        );
    return <SignedInbox key={userId} open={open} setOpen={setOpen} />;
}
function SignedInbox({open, setOpen}: {open: boolean; setOpen: (next: boolean) => void}) {
    const [feedback, setFeedback] = useState<number | null>(null);
    const [data, setData] = useState<Awaited<ReturnType<typeof backend.messages>>>();
    const [error, setError] = useState('');
    const [saving, setSaving] = useState(false);
    const [loading,setLoading]=useState(false),[view,setView]=useState('all'),[search,setSearch]=useState(''),[compose,setCompose]=useState(false);
    const request = useRef(0);
    const newest = useRef<number | undefined>(undefined);
    const refresh = useCallback(async () => {
        const n = ++request.current;
        setLoading(true);
        try {
            const item = await backend.messages();
            if (n === request.current) {
                const high = Math.max(item.seen || 0, ...(item.messages || []).map((m) => m.id));
                if (newest.current != null && high > newest.current && high > item.seen) notify('inbox');
                newest.current = high;
                setData(item);
                setError('');
            }
        } catch (e) {
            if (n === request.current) setError(cleanError(e));
        } finally { if(n===request.current)setLoading(false); }
    }, []);
    useEffect(() => {
        void refresh();
        const timer = window.setInterval(() => void refresh(), open ? 15000 : 120000);
        return () => {
            request.current++;
            window.clearInterval(timer);
        };
    }, [refresh, open]);
    const messages = data?.messages || [];
    const unread = messages.filter((m) => m.id > (data?.seen || 0)).length;
    const visibleMessages=messages.filter(m=>(view!=='unread'||m.id>(data?.seen||0))&&[m.subject,m.body].join(' ').toLowerCase().includes(search.trim().toLowerCase()));
    async function mark() {
        if (!unread || saving) return;
        setSaving(true);
        try {
            await backend.readMessages(Math.max(...messages.map((m) => m.id)));
            await refresh();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setSaving(false);
        }
    }
    return (
        <>
            <button
                className="studio-icon-btn inbox-button"
                aria-label={unread ? uiText("消息中心，") + unread + uiText(" 条未读") : uiText("消息中心")}
                title={uiText("消息中心")}
                onClick={() => {
                    setOpen(true);
                    void refresh();
                }}
            >
                <Icon name="bell" size={18} />
                {unread > 0 && <span>{unread > 99 ? '99+' : unread}</span>}
            </button>
            {compose && <FeedbackDialog close={()=>{setCompose(false);setFeedback(0);void refresh();}}/>}
            {open && (
                <Modal inbox
                    title={uiText("消息中心")}
                    close={() => {
                        setOpen(false);
                        setFeedback(null);
                    }}
                >
                    <div className="message-summary"><div><strong>{unread}</strong><span>{uiText('条未读通知')}</span></div><p>{uiText('公告、审核结果与反馈回复集中在这里。查看消息不会自动标为已读。')}</p><button className="btn primary" onClick={()=>setCompose(true)}><Icon name="chat" size={15}/>{uiText('新建反馈')}</button></div>
                    <nav className="inbox-nav">
                        <button aria-pressed={feedback === null} onClick={() => setFeedback(null)}>
                            <Icon name="bell" size={16} />
                            {uiText("通知")} {unread > 0 && <b>{unread}</b>}
                        </button>
                        <button aria-pressed={feedback !== null} onClick={() => setFeedback(0)}>
                            <Icon name="chat" size={16} />
                            {uiText("我的反馈")}</button>
                        <span />
                        <button
                            onClick={() =>
                                void backend.openMailSettings().catch((e) => setError(cleanError(e)))
                            }
                        >
                            {uiText("邮件订阅 ↗")}</button>
                        {feedback === null && (
                            <button title={uiText("刷新")} aria-label={uiText("刷新消息")} onClick={() => void refresh()}>
                                <Icon name="refresh" size={16} />
                            </button>
                        )}
                        {feedback === null && (
                            <button disabled={!unread || saving} onClick={() => void mark()}>
                                {uiText("全部已读")}</button>
                        )}
                    </nav>
                    {error && (
                        <p className="share-error" role="alert">
                            {error}
                        </p>
                    )}
                    {feedback !== null ? (
                        <FeedbackChat key={feedback} initial={feedback} />
                    ) : (
                        <section className="inbox-feed">
                            <div className="message-tools"><div className="segmented"><button aria-pressed={view==='all'} onClick={()=>setView('all')}>{uiText('全部通知')}</button><button aria-pressed={view==='unread'} onClick={()=>setView('unread')}>{uiText('未读')}</button></div><input type="search" aria-label={uiText('搜索消息')} placeholder={uiText('搜索消息')} value={search} onChange={e=>setSearch(e.target.value)}/>{loading&&<span role="status">{uiText('正在刷新…')}</span>}</div>
                            {!loading&&messages.length>0&&!visibleMessages.length&&<div className="inbox-zero"><Icon name="check-circle" size={28}/><strong>{view==='unread'?uiText('未读消息已清空'):uiText('没有匹配的消息')}</strong></div>}
                            {!error && !messages.length && (
                                <div className="inbox-zero">
                                    <Icon name="bell" size={32} />
                                    <strong>{data ? uiText("暂无新消息") : uiText("正在读取消息…")}</strong>
                                    <span>{uiText("公告、审核结果和反馈回复都会显示在这里。")}</span>
                                </div>
                            )}
                            {visibleMessages.map((m) => {
                                const id = Number(/反馈.*#(\d+)/.exec(m.subject)?.[1]);
                                return (
                                    <article key={m.id} className={m.id > (data?.seen || 0) ? 'fresh' : ''}>
                                        <i>
                                            <Icon name={id ? 'chat' : 'bell'} size={18} />
                                        </i>
                                        <div>
                                            <strong>{m.subject}{m.id>(data?.seen||0)&&<em className="message-unread">{uiText('未读')}</em>}</strong>
                                            <p>{m.body}</p>
                                            {!!id && (
                                                <button
                                                    className="profile-avatar-link"
                                                    onClick={() => setFeedback(id)}
                                                >
                                                    {uiText("查看处理结果 →")}</button>
                                            )}
                                        </div>
                                        <time>{stamp(m.created)}</time>
                                    </article>
                                );
                            })}
                        </section>
                    )}
                </Modal>
            )}
        </>
    );
}

import {language, uiText} from '../../i18n';
import {ProfileBadges} from '../../components/ProfileBadges';
import {useCallback, useEffect, useRef, useState} from 'react';
import type {ModuleCommunity, ModulePublisher, ModuleRating, StoreModule} from '../../types';
import {backend} from '../../api';
import {useAccess} from '../../pages/LoginPage';
import {Panel} from '../desktop/Tools';
import {AccountAvatar} from '../../components/AccountAvatar';
import {ContentArtwork} from '../../components/ContentArtwork';
import {ModuleAuthors} from '../../components/ModuleAuthors';
import {Icon} from '../../components/Icon';
import {cleanError, prettySize} from '../../lib/format';
import './module-community.css';

export function PublisherAvatar({person}: {person: ModulePublisher}) {
    return <AccountAvatar className="module-person-avatar" user={{...person,email:''}}/>;
}

export function ModuleRatingLabel({rating}: {rating?: ModuleRating}) {
    return <span className="module-rating-label"><Icon name="star" size={15}/>
        {rating?.count ? <><b>{rating.average.toFixed(1)}</b><span> · {rating.count} {uiText("条评价")}</span></> : uiText("暂无评价")}
    </span>;
}

export function ModuleCommunityDialog({item,bridged,initialTab='overview',close,onChange}: {
    item: StoreModule; bridged: boolean; initialTab?: 'overview'|'reviews'|'author'; close: ()=>void;
    onChange: (id: string,data: ModuleCommunity)=>void;
}) {
    const {userId,requireLogin} = useAccess();
    const [data,setData] = useState<ModuleCommunity>();
    const [tab,setTab] = useState(initialTab);
    const [loading,setLoading] = useState(false), [busy,setBusy] = useState(false), [suspended,setSuspended] = useState(false);
    const [error,setError] = useState(''),[notice,setNotice] = useState('');
    const [stars,setStars] = useState(0),[body,setBody] = useState(''),[confirmDelete,setConfirmDelete] = useState(false);
    const sequence = useRef(0), mounted = useRef(true), changed = useRef(onChange);
    changed.current = onChange;
    useEffect(()=>{mounted.current=true;return()=>{mounted.current=false;sequence.current++;};},[]);
    const load = useCallback(async (reset=false,cursor='')=>{
        if (!bridged) return;
        const ticket = ++sequence.current;
        setLoading(true);setError('');
        try {
            const next = await backend.moduleCommunity(item.id,cursor);
            if (ticket!==sequence.current||!mounted.current) return;
            setData(previous=>cursor&&previous?{...next,reviews:Array.from(new Map([...previous.reviews,...next.reviews].map(r=>[r.id,r])).values())}:next);
            if(reset){setStars(next.myReview?.rating||0);setBody(next.myReview?.body||'');setConfirmDelete(false);}
            changed.current(item.id,next);
        } catch(cause) {if(ticket===sequence.current&&mounted.current)setError(cleanError(cause));}
        finally {if(ticket===sequence.current&&mounted.current)setLoading(false);}
    },[bridged,item.id]);
    useEffect(()=>{void load(true);},[load,userId]);
    const publisher = data?.publisher||item.publisher;
    async function access(purpose: string) {
        if(userId)return true;
        setSuspended(true);
        try{return await requireLogin(purpose);}
        finally{if(mounted.current)setSuspended(false);}
    }
    async function follow() {
        if(!publisher||busy||!(await access(uiText("关注模块作者")))||!mounted.current)return;
        setBusy(true);setError('');setNotice('');
        try {
            // Read again after login, because this account may already follow the author.
            const current=await backend.moduleCommunity(item.id);
            if(!current.publisher||current.publisher.self)return;
            await backend.followAuthor(current.publisher.id,!current.publisher.followed);
            await load();
        }catch(cause){if(mounted.current)setError(cleanError(cause));}
        finally{if(mounted.current)setBusy(false);}
    }
    async function save(remove=false) {
        if(busy||(!remove&&!stars)||!(await access(uiText("评价模块")))||!mounted.current)return;
        setBusy(true);setError('');setNotice('');
        try {
            if(remove)await backend.deleteModuleReview(item.id);
            else await backend.saveModuleReview(item.id,item.release.version,stars,body);
            await load(true);
            if(mounted.current)setNotice(remove?uiText("评价已删除"):uiText("评价已保存"));
        }catch(cause){if(mounted.current)setError(cleanError(cause));}
        finally{if(mounted.current)setBusy(false);}
    }
    return <Panel title={item.name} sub="模块详情与评价" close={close} wide busy={busy} suspended={suspended}>
        <div className="module-detail">
            <div className="module-detail-hero">
                <ContentArtwork src={item.coverUrl} kind="editor" className="module-detail-art"/>
                <div className="module-detail-copy">
                    <div className="module-detail-title"><h3>{item.name}</h3><span className="studio-pill">v{item.release.version}</span></div>
                    <ModuleAuthors authors={item.authors} language={item.language}/>
                    <ModuleRatingLabel rating={data?.rating||item.rating}/>
                    <p>{item.description || uiText('作者暂未填写介绍。')}</p>
                </div>
            </div>
            {publisher&&<div className="module-publisher-bar">
                <button type="button" className="module-publisher-name" onClick={()=>setTab('author')}>
                    <PublisherAvatar person={publisher}/><span><strong>{publisher.name}<ProfileBadges badges={publisher.badges}/></strong>
                        <small>{uiText("发布者 ·")} {publisher.followers} {uiText("人关注")}</small></span><Icon name="chevron-right" size={15}/>
                </button>
                {!publisher.self&&<button type="button" className={'btn sm'+(publisher.followed?' soft':' primary')} disabled={!bridged||busy||loading}
                    aria-pressed={publisher.followed} onClick={()=>void follow()}>
                    <Icon name={publisher.followed?'check':'plus'} size={14}/>{publisher.followed?uiText("已关注"):uiText("关注作者")}
                </button>}
            </div>}
            <div className="module-detail-tabs" role="tablist" aria-label={uiText("模块信息")} onKeyDown={event=>{
                if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
                const buttons=Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'));
                const current=buttons.indexOf(document.activeElement as HTMLButtonElement);
                if(current<0)return;
                const next=event.key==='Home'?0:event.key==='End'?buttons.length-1:(current+(event.key==='ArrowRight'?1:-1)+buttons.length)%buttons.length;
                event.preventDefault();buttons[next].click();buttons[next].focus();
            }}>
                {([{id:'overview',label:uiText("模块详情")},{id:'reviews',label:uiText("评价")+(data?.rating.count?' · '+data.rating.count:'')},{id:'author',label:uiText("作者主页")}] as const).map(t=><button
                    key={t.id} type="button" id={'module-tab-'+t.id} role="tab" aria-selected={tab===t.id} aria-controls="module-detail-content"
                    tabIndex={tab===t.id?0:-1} disabled={t.id==='author'&&!publisher} onClick={()=>setTab(t.id)}>{t.label}</button>)}
            </div>
            {error&&<div className="module-community-error" role="alert"><span>{error}</span><button className="btn sm" disabled={loading||busy} onClick={()=>void load()}>{uiText("重试")}</button></div>}
            <div className="module-detail-content" id="module-detail-content" role="tabpanel" aria-labelledby={'module-tab-'+tab}>
                {tab==='overview'&&<>
                    <dl className="module-detail-facts">
                        <div><dt>{uiText("游戏平台")}</dt><dd>{item.platforms.join(' / ').toUpperCase()}</dd></div>
                        <div><dt>{uiText("运行环境")}</dt><dd>{item.release.os} · {item.release.arch}</dd></div>
                        <div><dt>{uiText("安装包")}</dt><dd>{prettySize(item.release.size)}</dd></div>
                        <div><dt>{uiText("最低客户端")}</dt><dd>{item.release.minHostVersion||uiText('未指定')}</dd></div>
                    </dl>
                    {item.titleIds?.length ? <section><h4>{uiText("游戏 ID")}</h4><p className="module-title-ids">{item.titleIds.join(' · ')}</p></section>:null}
                    {item.release.changelog&&<section><h4>{uiText("版本说明")}</h4><p className="module-description">{item.release.changelog}</p></section>}
                    <button className="btn soft" onClick={()=>setTab('reviews')}><Icon name="star" size={15}/>{uiText("查看评价与使用反馈")}<Icon name="chevron-right" size={15}/></button>
                </>}
                {tab==='reviews'&&<>
                    <div className="module-review-summary"><strong>{data?.rating.count?data.rating.average.toFixed(1):'—'}<small>/ 5</small></strong>
                        <div><ModuleRatingLabel rating={data?.rating||item.rating}/><p>{uiText("分享你的使用体验，帮助其他人选择编辑器。")}</p></div>
                    </div>
                    {data?.signedIn&&data.canReview?<form className="module-review-form" onSubmit={event=>{event.preventDefault();void save();}}>
                        <div className="studio-section-head"><h4>{data.myReview?uiText("我的评价"):uiText("评价这个模块")}</h4><small>v{item.release.version}</small></div>
                        {data.myReview?.hidden&&<p className="module-review-moderated">{uiText("评价已隐藏：")} {data.myReview.moderationNote||uiText('请遵守社区规则。')} {uiText("修改后需由管理员恢复显示。")}</p>}
                        <fieldset className="module-star-picker" disabled={busy}><legend>{uiText("评分")}</legend>{[1,2,3,4,5].map(value=><label key={value} className={stars>=value?'is-selected':''}>
                            <input type="radio" name="module-rating" value={value} checked={stars===value} onChange={()=>setStars(value)} aria-label={value+uiText(" 星")}/><Icon name="star" size={25}/>
                        </label>)}<span>{stars?['',uiText("很不满意"),uiText("不太满意"),uiText("一般"),uiText("满意"),uiText("很满意")][stars]:uiText("选择星级")}</span></fieldset>
                        <label className="module-review-body-label" htmlFor="module-review-body">{uiText("使用体验（选填）")}</label>
                        <textarea id="module-review-body" className="form-input" rows={3} maxLength={1000} disabled={busy} value={body} onChange={event=>setBody(event.target.value)} placeholder={uiText("可以聊聊功能、易用性、兼容性，或你遇到的问题。")}/>
                        <div className="module-review-actions"><small>{body.length} / 1000</small><span/>
                            {data.myReview&&(confirmDelete?<><button type="button" className="btn sm" disabled={busy} onClick={()=>setConfirmDelete(false)}>{uiText("取消删除")}</button><button type="button" className="btn sm" disabled={busy} onClick={()=>void save(true)}>{uiText("确认删除")}</button></>:<button type="button" className="btn ghost sm" disabled={busy} onClick={()=>setConfirmDelete(true)}>{uiText("删除评价")}</button>)}
                            <button type="submit" className="btn primary sm" disabled={busy||!stars}>{busy?uiText("正在保存…"):data.myReview?uiText("更新评价"):uiText("发布评价")}</button>
                        </div>
                    </form>:data?.signedIn?<p className="module-review-own">{uiText("这是你发布的模块，可以查看其他用户的使用反馈。")}</p>:<div className="module-review-signin"><span>{uiText("登录后可以评分和发表评价。")}</span><button className="btn sm" disabled={!bridged||loading} onClick={()=>void access(uiText("评价模块"))}>{uiText("登录后评价")}</button></div>}
                    {notice&&<p className="module-review-notice" role="status">{notice}</p>}
                    <div className="module-review-list" aria-busy={loading}>
                        {data?.reviews.map(review=><article className="module-review" key={review.id}>
                            <div className="module-review-heading"><PublisherAvatar person={review.author}/><div><strong>{review.author.name}{review.self?uiText(" · 我"):''}</strong><small>{new Date(review.createdAt*1000).toLocaleDateString(language)}{review.version?' · v'+review.version:''}{review.updatedAt>review.createdAt?uiText(" · 已编辑"):''}</small></div>
                                <span className="module-review-stars" aria-label={review.rating+uiText(" 星")}>{[1,2,3,4,5].map(n=><Icon key={n} name="star" size={14} className={n<=review.rating?'filled':''}/>)}</span>
                            </div><p>{review.body||uiText('用户未填写文字评价。')}</p>
                        </article>)}
                        {!loading&&data&&!data.reviews.length&&<div className="module-review-empty"><Icon name="star" size={26}/><strong>{uiText("还没有公开评价")}</strong><span>{uiText("写下第一条使用体验。")}</span></div>}
                        {loading&&<p className="module-community-loading" role="status">{uiText("正在读取评价…")}</p>}
                        {data?.nextCursor&&<button className="btn soft" disabled={loading||busy} onClick={()=>void load(false,data.nextCursor)}>{uiText("加载更多评价")}</button>}
                    </div>
                </>}
                {tab==='author'&&publisher&&<section className="module-author-page" data-tone={publisher.accent}>
                    <header className="module-author-hero">
                        <PublisherAvatar person={publisher}/>
                        <div>
                            <h3>{publisher.name}<ProfileBadges badges={publisher.badges}/></h3>
                            <small>ID {publisher.id}</small>
                            <p>{publisher.bio||uiText('作者还没有填写简介。')}</p>
                        </div>
                    </header>
                    <div className="module-author-counts"><span><strong>{publisher.followers}</strong>{uiText("关注者")}</span><span><strong>{data?.works.length??'—'}</strong>{uiText("已上架模块")}</span></div>
                    <h4>{uiText("作者的模块")}</h4>
                    <div className="module-author-works">{data?.works.map(work=><article className="module-author-work" key={work.id}><Icon name="box" size={18}/><div><strong>{work.name}</strong><p>{work.description||uiText('暂无介绍')}</p><small>{work.platforms.join(' / ').toUpperCase()} · v{work.version}</small></div>{work.id===item.id&&<span className="studio-pill">{uiText("当前")}</span>}</article>)}
                    {loading&&<p role="status">{uiText("正在读取作者的模块…")}</p>}</div>
                    <small className="module-credits-note">{uiText("包内署名：")} {item.authors.map(author=>author.name).join('、')||uiText('未声明')}{uiText("。主页与关注绑定发布账号。")}</small>
                </section>}
            </div>
        </div>
    </Panel>;
}

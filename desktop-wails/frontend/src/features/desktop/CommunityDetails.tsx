import {uiText} from '../../i18n';
import {ProfileBadges} from '../../components/ProfileBadges';
import {Select} from '../../components/Select';
import {useAccess} from '../../pages/LoginPage';
import {useState, useEffect} from 'react';
import {backend} from '../../api';
import {Panel} from './Tools';
import {ContentArtwork, officialArtworkFallbacks} from '../../components/ContentArtwork';
import {cleanError, prettySize} from '../../lib/format';
import {apiBase} from '../../lib/links';
import {supportsPCShare} from '../../lib/saveReplacement';
import type {Item} from '../../../bindings/xcsave/modulehub/saveshare/models';

const tones = {get blue() { return uiText("海蓝"); }, get violet() { return uiText("紫罗兰"); }, get jade() { return uiText("青玉"); }, get amber() { return uiText("琥珀"); }};

// Community previews are public first-party images and may also recover through
// node 2 and the website gateway when the original API hostname is unreachable.
function CommunityPreview({src, alt}: {src: string; alt: string}) {
    const [source, setSource] = useState(src);
    const [attempted, setAttempted] = useState(0);
    useEffect(() => {
        setSource(src);
        setAttempted(0);
    }, [src]);
    return (
        <img
            className="xc-preview"
            alt={alt}
            src={source}
            referrerPolicy="no-referrer"
            onError={() => {
                const alternate = officialArtworkFallbacks(src)[attempted];
                if (alternate) {
                    setSource(alternate);
                    setAttempted(attempted + 1);
                } else {
                    setSource('');
                }
            }}
        />
    );
}

export function AuthorPage({
    id,
    publicItems = [],
    close,
    refresh,
    onSelect,
}: {
    id: string;
    publicItems?: Item[];
    close: () => void;
    refresh: () => void;
    onSelect: (item: Item, all: Item[]) => void;
}) {
    const {userId, requireLogin} = useAccess();
    const [profile, setProfile] = useState<Awaited<ReturnType<typeof backend.communityProfile>>>();
    const [items, setItems] = useState<Item[]>([]),
        [busy, setBusy] = useState(false),
        [error, setError] = useState(''),
        [editing, edit] = useState(false);
    const [bio, setBio] = useState(''),
        [accent, choose] = useState('blue');
    useEffect(() => {
        let live = true;
        if (!userId) return;
        void Promise.all([backend.communityProfile(id), backend.sharedSaves(false)])
            .then(([result, all]) => {
                if (!live) return;
                setProfile(result);
                setBio(result.bio);
                choose(result.accent);
                setItems(
                    (all || []).filter((item) => item.authorId === result.id && item.status === 'approved'),
                );
            })
            .catch((e) => live && setError(cleanError(e)));
        return () => {
            live = false;
        };
    }, [id, userId]);
    const [badImage, setBadImage] = useState('');
    const p = profile;
    if (!userId) {
        const publicShares = publicItems.filter((item) => item.authorId === id && item.status === 'approved');
        return (
            <Panel title={publicShares[0]?.author || uiText("用户 ") + id} close={close} wide>
                <div className="xc-pad user-home">
                    <div className="user-home-guest">
                        <div>
                            <h3>{uiText("公开存档 ·")} {publicShares.length}</h3>
                            <p>{uiText("登录后可以看完整简介、关注作者，并打开每份存档。")}</p>
                        </div>
                        <button
                            className="btn primary"
                            onClick={() => void requireLogin(uiText("查看完整主页并关注作者"))}
                        >
                            {uiText("登录查看主页")}</button>
                    </div>
                    <div className="user-share-list">
                        {publicShares.map((i) => (
                            <button key={i.id} className="user-share" onClick={() => onSelect(i, publicShares)}>
                                <span>
                                    <strong>{i.title}</strong>
                                    <small>{[i.titleId, i.progress, i.region, i.gameVersion].filter(Boolean).join(' · ') || i.description}</small>
                                </span>
                                <em>{prettySize(i.size)}</em>
                            </button>
                        ))}
                    </div>
                </div>
            </Panel>
        );
    }
    async function save() {
        if (!p || busy) return;
        setBusy(true);
        setError('');
        try {
            if (p.self) await backend.editCommunityProfile(bio, accent);
            else await backend.followAuthor(p.id, !p.followed);
            setProfile(await backend.communityProfile(id));
            edit(false);
            refresh();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    return (
        <Panel title={uiText("用户主页")} close={close} busy={busy} wide>
            <div className="xc-pad user-home">
                {error && <p role="alert">{error}</p>}
                {!p && !error && <p>{uiText("正在读取主页…")}</p>}
                {p && (
                    <>
                        <div className="user-home-hero" data-tone={editing ? accent : p.accent}>
                            <b className="profile-picture">
                                {p.avatar && p.avatar !== badImage ? (
                                    <img
                                        src={p.avatar}
                                        alt=""
                                        referrerPolicy="no-referrer"
                                        onError={() => setBadImage(p.avatar || '')}
                                    />
                                ) : (
                                    p.name.slice(0, 1)
                                )}
                            </b>
                            <div>
                                <h3>
                                    {p.name}
                                    <ProfileBadges badges={p.badges}/>
                                </h3>
                                <span className="account-id">ID<b>{p.id}</b></span>
                                {p.self && (
                                    <button
                                        className="profile-avatar-link"
                                        onClick={() =>
                                            void backend
                                                .openAvatarSettings()
                                                .catch((e) => setError(cleanError(e)))
                                        }
                                    >
                                        {uiText("去账号中心修改头像 ↗")}</button>
                                )}
                            </div>
                            {p.self ? (
                                <button
                                    className="btn sm"
                                    onClick={() => {
                                        choose(p.accent);
                                        setBio(p.bio);
                                        edit(!editing);
                                    }}
                                >
                                    {editing ? uiText("取消") : uiText("编辑主页")}
                                </button>
                            ) : (
                                <button className={'btn sm' + (p.followed ? '' : ' primary')} disabled={busy} onClick={() => void save()}>
                                    {p.followed ? uiText("取消关注") : uiText("关注")}
                                </button>
                            )}
                        </div>
                        {editing ? (
                            <div className="user-home-edit">
                                <textarea
                                    value={bio}
                                    maxLength={140}
                                    onChange={(e) => setBio(e.target.value)}
                                    placeholder={uiText("公开简介，请勿填写邮箱等私人信息")}
                                    rows={3}
                                />
                                <div className="xc-line">
                                    <Select label={uiText("主页强调色")} value={accent} onChange={choose}
                                        options={Object.entries(tones).map(([value, label]) => ({value, label, tone: value}))}/>
                                    <button
                                        className="btn primary"
                                        disabled={busy}
                                        onClick={() => void save()}
                                    >
                                        {uiText("保存主页")}</button>
                                </div>
                            </div>
                        ) : (
                            <p className="user-home-bio">{p.bio || uiText('还没有填写个人简介')}</p>
                        )}
                        <div className="user-home-stats">
                            <span><b>{p.shares}</b>{uiText("公开分享")}</span>
                            <span><b>{p.followers}</b>{uiText("粉丝")}</span>
                            <span><b>{p.following}</b>{uiText("关注")}</span>
                        </div>
                        <section className="user-share-list">
                            <h3>{uiText("公开存档")}</h3>
                            {!items.length && <p>{uiText("公开的存档分享会显示在这里。")}</p>}
                            {items.map((i) => (
                                <button className="user-share" key={i.id} onClick={() => onSelect(i, items)}>
                                    <span>
                                        <strong>{i.title}</strong>
                                        <small>{[i.titleId, i.region, i.gameVersion].filter(Boolean).join(' · ')}</small>
                                    </span>
                                    <em>{prettySize(i.size)}</em>
                                </button>
                            ))}
                        </section>
                    </>
                )}
            </div>
        </Panel>
    );
}

export function SaveDetails({
    item,
    items,
    close,
    open,
    refresh,
}: {
    item: Item;
    items: Item[];
    close: () => void;
    open: (item: Item, intent?: 'ps5' | 'pc') => void;
    refresh: () => void;
}) {
    const [current, view] = useState(item),
        [busy, setBusy] = useState(false),
        [error, setError] = useState('');
    const related = items.filter(
        (i) => i.status === 'approved' && (i.id === current.previous || i.previous === current.id),
    );
    const {requireLogin} = useAccess();
    async function vote(v: number) {
        if (!(await requireLogin(uiText("评价这份存档")))) return;
        const rating = current.rating === v ? 0 : v;
        setBusy(true);
        setError('');
        try {
            await backend.saveExperience(current.id, rating);
            view({
                ...current,
                rating,
                works: (current.works || 0) + Number(rating === 1) - Number(current.rating === 1),
                issues: (current.issues || 0) + Number(rating === -1) - Number(current.rating === -1),
            });
            refresh();
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    return (
        <Panel
            title={current.title}
            sub={['PS5', current.titleId, current.progress, current.region, current.gameVersion].filter(Boolean).join(' · ')}
            close={close}
        >
            <div className="xc-pad">
                {current.preview ? (
                    <CommunityPreview
                        alt={uiText("作者提供的存档预览")}
                        src={current.previewUrl || apiBase + '/saves/' + current.id + '/preview'}
                    />
                ) : (
                    <ContentArtwork
                        className="xc-preview save-detail-icon"
                        src={current.cover}
                        titleId={current.titleId}
                        title={current.title || current.titleId}
                    />
                )}
                <h3>
                    {current.author || uiText('社区分享')}<ProfileBadges badges={current.authorBadges}/>　·　{new Date(current.created * 1000).toLocaleDateString()}
                </h3>
                <p>{current.description}</p>
                <small>{current.tags}</small>
                <details>
                    <summary>
                        {current.files?.length || 0} {uiText("个文件 ·")} {prettySize(current.size)}
                    </summary>
                    {current.files?.map((f) => (
                        <div key={f}>
                            <code>{f}</code>
                        </div>
                    ))}
                </details>
                {related.length > 0 && (
                    <>
                        <h3>{uiText("更新记录")}</h3>
                        {related.map((i) => (
                            <button
                                key={i.id}
                                className="xc-entry"
                                onClick={() => {
                                    view(i);
                                    setError('');
                                }}
                            >
                                <strong>
                                    {i.id === current.previous ? uiText("上一版") : uiText("更新版")}　{i.gameVersion}
                                </strong>
                                <small>{i.description}</small>
                            </button>
                        ))}
                    </>
                )}
                <h3>{uiText("兼容性反馈")}</h3>
                <div className="xc-tabs">
                    {[1, -1].map((n) => (
                        <button
                            key={n}
                            aria-pressed={current.rating === n}
                            disabled={busy || !current.downloaded}
                            onClick={() => void vote(n)}
                        >
                            {n === 1
                                ? uiText("可以使用 ") + (current.works || 0)
                                : uiText("存在问题 ") + (current.issues || 0)}
                        </button>
                    ))}
                </div>
                {!current.downloaded && <small>{uiText("下载使用后可反馈兼容性")}</small>}
                {error && <p role="alert">{error}</p>}
                <p>
                    {uiText("下载后可本地使用。导入自己的 PS5 需要先配对；目标 PSN 账号可以不填，由你自行判断是不是自己的存档。导入后可直接传回。同一游戏的不同地区版本可以直接导入，不必选择备份。")}</p>
                {supportsPCShare(current) && <>
                    <p>{uiText("PC 仅导入剧情进度。请准备一个本机 GTA VI 存档槽位。")}</p>
                    <button className="btn primary" disabled={busy} onClick={() => open(current, 'pc')}>
                        {uiText("在 PC 使用")}</button>
                </>}
                <button className="btn" disabled={busy} onClick={() => open(current)}>
                    {uiText("下载使用")}</button>
                <button className="btn primary" disabled={busy} onClick={() => open(current, 'ps5')}>
                    {uiText("导入到自己的 PS5")}</button>
            </div>
        </Panel>
    );
}

export async function preparePreview(file: File) {
    if (file.size > 8 * 1024 * 1024 || !['image/png', 'image/jpeg', 'image/webp'].includes(file.type))
        throw Error(uiText("请使用 8 MB 以内的 PNG、JPEG 或 WebP"));
    const image = await createImageBitmap(file);
    try {
        const canvas = document.createElement('canvas');
        const scale = Math.min(1, 960 / Math.max(image.width, image.height));
        canvas.width = Math.max(1, Math.round(image.width * scale));
        canvas.height = Math.max(1, Math.round(image.height * scale));
        canvas.getContext('2d')!.drawImage(image, 0, 0, canvas.width, canvas.height);
        const data = canvas.toDataURL('image/jpeg', 0.8).split(',')[1];
        if (!data || data.length > 560 * 1024) throw Error(uiText("预览图过大，请选择较小图片"));
        return data;
    } finally {
        image.close();
    }
}

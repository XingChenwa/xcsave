import {uiText} from '../i18n';
import {useAccess} from './LoginPage';
import {backend} from '../api';
import {AccountAvatar} from '../components/AccountAvatar';
import {useState, useEffect} from 'react';
import {ProfileBadges, type ProfileBadge} from '../components/ProfileBadges';
import type {AccountStatus, AppMeta} from '../types';
import type {RailKey} from '../lib/routes';
import {Icon} from '../components/Icon';
import {AppUpdateCard} from '../features/module-store/AppUpdateCard';
import {useModuleTransfer} from '../features/module-store/ModuleTransferProvider';
import {SaveCommunity, type SaveFlow} from './SaveCommunity';
import {cleanError} from '../lib/format';

type Props = {
    status?: AccountStatus | null;
    meta?: AppMeta | null;
    backups: number;
    modules: number;
    navigate: (key: RailKey) => void;
    refresh: () => Promise<unknown>;
    logout: () => Promise<boolean>;
    bridged: boolean;
    revision: number;
    open: (flow: SaveFlow) => void;
};
export function AccountCenter({
    status,
    meta,
    backups,
    modules,
    navigate,
    refresh,
    logout,
    bridged,
    revision,
    open,
}: Props) {
    const user = status?.user;
    const [badges,setBadges] = useState<ProfileBadge[]>([]);
    useEffect(()=>{let stop=false;setBadges([]);if(bridged&&user)void backend.communityProfile('me').then(p=>{if(!stop)setBadges(p.badges||[]);}).catch(()=>{});return()=>{stop=true;};},[bridged,user]);
    const {requireLogin} = useAccess();
    const {update} = useModuleTransfer();
    const [leaving, setLeaving] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    async function perform(exit: boolean) {
        if (exit && !leaving) {
            setLeaving(true);
            return;
        }
        setBusy(true);
        setError('');
        try {
            if (exit) {
                if (!(await logout())) setError(uiText("未退出登录，请检查正在运行的模块。"));
            } else {
                await refresh();
                setLeaving(false);
            }
        } catch (e) {
            setError(cleanError(e));
        } finally {
            setBusy(false);
        }
    }
    return (
        <div className="studio-page account-center">
            <section className="account-header">
                <AccountAvatar className="account-picture" user={user} />
                <div className="save-copy">
                    <div className="account-name">
                        <h2>{user?.name || uiText('尚未登录')}</h2>
                        <ProfileBadges badges={badges}/>
                    </div>
                    <p>{user?.email || uiText('登录后可管理个人主页、收藏与分享。')}</p>
                    {user && <span className="account-id">ID<b>{user.id}</b></span>}
                    {bridged && user && (
                        <button
                            className="profile-avatar-link"
                            type="button"
                            onClick={() =>
                                void backend.openAvatarSettings().catch((e) => setError(cleanError(e)))
                            }
                        >
                            {uiText("去账号中心修改头像 ↗")}</button>
                    )}
                </div>
                {!user && bridged && (
                    <button className="btn primary" onClick={() => void requireLogin(uiText("进入用户中心"))}>
                        {uiText("登录 xcsave")}</button>
                )}
                {user && (
                    <>
                        <button
                            className="btn sm"
                            disabled={busy}
                            onClick={() => (leaving ? setLeaving(false) : void perform(false))}
                        >
                            {leaving ? uiText("取消") : uiText("刷新资料")}
                        </button>
                        <button className="btn sm" disabled={busy} onClick={() => void perform(true)}>
                            {leaving ? uiText("确认退出") : uiText("退出登录")}
                        </button>
                    </>
                )}
            </section>
            {(error || status?.error) && (
                <p role="alert" className="share-error">
                    {error || status?.error}
                </p>
            )}
            <nav className="profile-actions">
                <button onClick={() => navigate('saves')}>
                    <Icon name="folder" />
                    {uiText("本机备份")}<b>{backups}</b>
                </button>
                <button onClick={() => navigate('library')}>
                    <Icon name="box" />
                    {uiText("已装模块")}<b>{modules}</b>
                </button>
                <button onClick={() => navigate('updates')}>
                    <Icon name="download" />
                    {uiText("软件更新")}<b>{update?.available ? uiText("有新版本") : meta?.build ? uiText("构建 ") + meta.build : uiText("查看")}</b>
                </button>
            </nav>
            {user && <SaveCommunity key={user.id} mine bridged={bridged} revision={revision} open={open} />}
        </div>
    );
}

export function UpdatesPage({
    meta,
    bridged,
    pending,
}: {
    meta?: AppMeta | null;
    bridged: boolean;
    pending: number;
}) {
    const {update, checking, checkError} = useModuleTransfer();
    return (
        <div className="studio-page updates-center">
            <section className="account-header">
                <img className="xc-mark" src="/brand-icon.png" alt="" />
                <div className="save-copy">
                    <h2>
                        xcsave <small>{uiText("正式版")}</small>
                    </h2>
                    <p>
                        {meta?.version}　{uiText("·　构建")} {meta?.build || '—'}
                    </p>
                </div>
                <span className="studio-pill">
                    {checking
                        ? uiText("正在检查")
                        : checkError
                          ? uiText("检查失败")
                          : update?.available
                            ? uiText("发现新版本")
                            : update
                              ? uiText("已是最新")
                              : uiText("等待检查")}
                </span>
            </section>
            <AppUpdateCard bridged={bridged} currentVersion={meta?.version} pendingEdits={pending} />
        </div>
    );
}

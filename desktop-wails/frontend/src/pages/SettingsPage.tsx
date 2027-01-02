import {language, uiText} from '../i18n';
import './settings.css';
import {VueView} from '../lib/vueView';
import {getThemes} from '../theme/engine';
import Appearance from './Appearance.vue';
import {useState} from 'react';
import {DisclaimerDialog} from '../features/desktop/AgreementGate';
import {officialGroup, openLink, website} from '../lib/links';
import {cleanError} from '../lib/format';
import {ClientLogSettings} from '../features/desktop/ClientLogs';
import {SupportAuthorLink} from '../components/SupportAuthorLink';
import type {AppMeta} from '../types';
import {useTheme} from '../hooks/useTheme';
import {Icon} from '../components/Icon';
import {PageHeader} from '../components/PageHeader';
import {SaveServiceCard} from '../components/SaveServiceCard';
import {ServiceNodeCard} from '../components/ServiceNodeCard';
import type {ServiceNodeReport} from '../types';
import {PersonalSettings} from '../features/desktop/PersonalSettings';
import {StorageSettingsCard} from '../components/StorageSettingsCard';
import {AppUpdateCard} from '../features/module-store/AppUpdateCard';
import {MobileAccessNotice} from '../features/desktop/MobileAccessNotice';
import {LocalNetworkAccess} from '../features/desktop/LocalNetworkAccess';
import {isMobile} from '../lib/platform';

export function SettingsPage({
    openThemeStore,
    showThemeTrial,
    pendingEdits=0,
    meta,
    bridged,
    bridgeChecked,
    theme,
    serviceNodeSelected = '',
    serviceNodeReport = null,
    serviceNodeLoading = false,
    onOpenServiceNodes = () => {},
}: {
    openThemeStore: () => void;
    showThemeTrial: () => void;
    pendingEdits?: number;
    meta: AppMeta | null;
    bridged: boolean;
    bridgeChecked: boolean;
    theme: ReturnType<typeof useTheme>;
    serviceNodeSelected?: string;
    serviceNodeReport?: ServiceNodeReport | null;
    serviceNodeLoading?: boolean;
    onOpenServiceNodes?: () => void;
}) {
    const [disclaimer, setDisclaimer] = useState(false);
    const [linkError, setLinkError] = useState('');
    const open = (url: string) => {
        setLinkError('');
        void openLink(url, bridged).catch((cause) => setLinkError(cleanError(cause)));
    };
    return (
        <div className="studio-page settings-page">
            <PageHeader
                title={uiText("设置")}
                description={uiText("存档服务、外观和桌面偏好。登录与个人资料在用户中心。")}
            />

            <div className="settings-layout">
                <MobileAccessNotice bridged={bridged}/>
                <VueView component={Appearance} value={{language, theme, plugins: getThemes(), openThemeStore,showThemeTrial}}/>
                <SaveServiceCard bridged={bridged}/>
                <ServiceNodeCard
                    selected={serviceNodeSelected}
                    report={serviceNodeReport}
                    loading={serviceNodeLoading}
                    bridged={bridged}
                    onOpen={onOpenServiceNodes}
                />

                <ClientLogSettings bridged={bridged}/>

                {!isMobile && <PersonalSettings bridged={bridged}/>}

                <StorageSettingsCard bridged={bridged}/>
                <LocalNetworkAccess bridged={bridged}/>

                <AppUpdateCard bridged={bridged} currentVersion={meta?.version} pendingEdits={pendingEdits}/>

                <section className="studio-card settings-card settings-about-card">
                    <div className="studio-section-head">
                        <h2>{uiText("关于")}</h2>
                        <span>{bridged ? uiText("本地引擎已连接") : bridgeChecked ? uiText("浏览器预览") : uiText("正在连接…")}</span>
                    </div>
                    <dl className="settings-facts">
                        <div><dt>{uiText("产品")}</dt><dd>{meta?.product || 'xcsave'}</dd></div>
                        <div><dt>{uiText("版本")}</dt><dd>{meta ? `v${meta.version}${meta.build ? ` (${meta.build})` : ''}` : '—'}</dd></div>
                        <div><dt>{uiText("通道")}</dt><dd>{meta?.channel === 'beta' ? uiText("预览更新") : uiText("正式版")}</dd></div>
                        <div><dt>{uiText("处理方式")}</dt><dd>{uiText("保存到本机工作副本，传回主机需要另行确认")}</dd></div>
                    </dl>
                    <div className="about-links">
                        <button type="button" className="about-link" onClick={() => open(officialGroup)}>
                            <i><Icon name="chat" size={18}/></i>
                            <span>
                                <strong>{uiText("官方 QQ 群")}</strong>
                                <small>{uiText("反馈问题，交流存档与模块，了解新版本")}</small>
                            </span>
                            <em>{uiText("加入")}<Icon name="external" size={13}/></em>
                        </button>
                        <SupportAuthorLink bridged={bridged} card/>
                    </div>
                    <p className="about-legal">
                        <button type="button" onClick={() => setDisclaimer(true)}>{uiText("免责声明")}</button>
                        <button type="button" onClick={() => open(website + '/terms')}>{uiText("服务条款")}</button>
                        <button type="button" onClick={() => open(website + '/privacy')}>{uiText("隐私政策")}</button>
                        <button type="button" onClick={() => open(website)}>{uiText("官方网站")}</button>
                    </p>
                    {linkError && <p role="alert" className="settings-hint">{linkError}</p>}
                    <p className="settings-hint">
                        <Icon name="info" size={14}/>
                        {uiText("Title ID 数据来源：andshrew/PlayStation-Titles（MIT），已内置离线快照。")}</p>
                    {disclaimer && <DisclaimerDialog onClose={() => setDisclaimer(false)}/>}
                </section>
            </div>
        </div>
    );
}

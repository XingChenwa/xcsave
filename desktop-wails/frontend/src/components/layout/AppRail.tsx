import {useState} from 'react';
import {createPortal} from 'react-dom';
import {uiText} from '../../i18n';
import {useAccess} from '../../pages/LoginPage';
import {AccountAvatar} from '../AccountAvatar';
import {SupportAuthorLink} from '../SupportAuthorLink';
import {useModuleTransfer} from '../../features/module-store/ModuleTransferProvider';
import {railForRoute, type RailKey, type StudioRoute} from '../../lib/routes';
import {VueView} from '../../lib/vueView';
import type {RailModel, RailSlots} from './navigation';
import RailView from './RailView.vue';
import {isMobile} from '../../lib/platform';

export function AppRail({
    bridged = false,
    route,
    onSelect,
    user,
    onOpenStore,
    onOpenDocs,
    gameCount,
    backupCount,
    ps5Connected,
}: {
    bridged?: boolean;
    route: StudioRoute;
    user?: import('../../types').AccountUser | null;
    onOpenStore: () => void;
    onSelect: (key: RailKey) => void;
    onOpenDocs: () => void;
    gameCount: number;
    backupCount: number;
    ps5Connected: boolean;
}) {
    const {update} = useModuleTransfer();
    const {requireLogin} = useAccess();
    const [slots, setSlots] = useState<RailSlots>();
    const [mobileOpen, setMobileOpen] = useState(false);
    const model: RailModel = {
        active: route.name === 'library' && route.view === 'store' ? 'store' : railForRoute(route),
        select(key) {
            setMobileOpen(false);
            switch (key) {
                case 'store': return onOpenStore();
                case 'modules': window.dispatchEvent(new Event('xc:modules')); return;
                case 'developer': return onOpenDocs();
                default: onSelect(key);
            }
        },
        account: () => user ? onSelect('account') : void requireLogin(uiText('管理个人主页和社区分享')),
        name: user?.name,
        signedIn: !!user,
        badges: {library: gameCount, saves: backupCount},
        status: {
            devices: ps5Connected ? uiText('PS5 任务进行中') : undefined,
            updates: update?.available ? uiText('发现新版本') : undefined,
        },
        mount: setSlots,
    };
    return <>
        {isMobile && <>
            <button className="mobile-menu-toggle" type="button" aria-label={uiText('应用导航')} aria-controls="xc-sidebar" aria-expanded={mobileOpen} onClick={() => setMobileOpen(!mobileOpen)}>☰</button>
            {mobileOpen && <button type="button" className="mobile-menu-backdrop" aria-label={uiText('关闭')} onClick={() => setMobileOpen(false)}/>}
        </>}
        <div className={mobileOpen ? 'mobile-rail-wrapper is-open' : 'mobile-rail-wrapper'}>
        <VueView component={RailView} value={model}/>
        </div>
        {slots && createPortal(<SupportAuthorLink bridged={bridged} sidebar/>, slots.support)}
        {slots && createPortal(<AccountAvatar className="studio-avatar" user={user}/>, slots.avatar)}
    </>;
}

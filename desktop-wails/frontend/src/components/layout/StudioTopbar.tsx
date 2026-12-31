import {useEffect, useState} from 'react';
import {createPortal} from 'react-dom';
import {uiText} from '../../i18n';
import {preferences} from '../../features/desktop/PersonalSettings';
import {InboxButton} from '../InboxButton';
import {WindowControls} from './WindowControls';
import {useTitlebarDoubleClick, useWindowControls} from '../../hooks/useWindowControls';
import type {useTheme} from '../../hooks/useTheme';
import {VueView} from '../../lib/vueView';
import type {Crumb, TitlebarModel, TitlebarSlots} from './navigation';
import TitlebarView from './TitlebarView.vue';

export type {Crumb} from './navigation';

export function StudioTopbar({
    tasks,
    crumbs,
    onOpenSearch,
    theme,
    bridged,
}: {
    tasks: React.ReactNode;
    crumbs: Crumb[];
    onOpenSearch?: () => void;
    theme: ReturnType<typeof useTheme>;
    bridged: boolean;
}) {
    const [slots, setSlots] = useState<TitlebarSlots>();
    const [searchKey, setKey] = useState(preferences().search);
    useEffect(() => {
        const update = () => setKey(preferences().search);
        window.addEventListener('xc:settings', update);
        return () => window.removeEventListener('xc:settings', update);
    }, []);
    const controls = useWindowControls(bridged);
    useTitlebarDoubleClick(controls);
    const model: TitlebarModel = {
        crumbs,
        searchKey: searchKey.toUpperCase(),
        search: onOpenSearch,
        mode: theme.mode,
        themeTitle: theme.label + uiText(' · 切换为') + ' ' + theme.nextLabel,
        cycle: theme.cycle,
        mount: setSlots,
    };
    return <>
        <VueView component={TitlebarView} value={model}/>
        {slots && createPortal(<>{tasks}{bridged && <InboxButton/>}</>, slots.tasks)}
        {slots && createPortal(<WindowControls controls={controls}/>, slots.controls)}
    </>;
}

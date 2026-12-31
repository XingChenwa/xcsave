import {useContext} from 'react';
import {VueView} from '../../lib/vueView';
import {language} from '../../i18n';
import {usePS5Backups} from '../../hooks/usePS5Backups';
import {usePS5Transfer} from '../../hooks/usePS5Transfer';
import {GameIconContext} from '../../components/ContentArtwork';
import {getThemes} from '../../theme/engine';
import type {WorkbenchActions} from './model';
import Workbench from './Workbench.vue';

// The desktop host owns open files and transfer sessions. Vue receives
// snapshots and invokes the same guarded actions as the rest of the app.
export function WorkbenchPage(actions: WorkbenchActions) {
    const storage = usePS5Backups();
    const {status} = usePS5Transfer();
    const icons = useContext(GameIconContext);
    return <VueView component={Workbench} value={{
        ...actions, ...storage, status, icons, language, theme: getThemes().active,
    }}/>;
}

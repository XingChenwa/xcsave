import {useTitlebarDoubleClick, useWindowControls} from '../../hooks/useWindowControls';
import {WindowControls} from './WindowControls';

/**
 * Minimal custom titlebar for the login/splash screens. The main application
 * uses StudioTopbar as its draggable titlebar instead.
 */
export function WindowChrome({dark = false, enabled = true}: {dark?: boolean; enabled?: boolean}) {
    const controls = useWindowControls(enabled);
    useTitlebarDoubleClick(controls);
    return (
        <div className={`window-chrome${dark ? ' is-dark' : ''}`} data-window-drag>
            <WindowControls controls={controls}/>
        </div>
    );
}

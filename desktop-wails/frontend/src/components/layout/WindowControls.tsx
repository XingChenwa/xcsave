import {isMac} from '../../lib/platform';
import {uiText} from '../../i18n';
import {Icon} from '../Icon';
import type {WindowControlsModel} from '../../hooks/useWindowControls';

export function WindowControls({controls}: {controls: WindowControlsModel}) {
    if (!controls.available) return null;
    const maximiseLabel = controls.maximized ? uiText("还原") : uiText("最大化");
    return (
        <div className={`window-controls${isMac ? ' is-mac' : ''}`} role="group" aria-label={uiText("窗口控制")} data-window-no-drag>
            <button
                type="button"
                className="window-control"
                title={uiText("最小化")}
                aria-label={uiText("最小化")}
                onClick={controls.minimize}
            >
                <Icon name="minimize" size={14}/>
            </button>
            <button
                type="button"
                className="window-control"
                title={maximiseLabel}
                aria-label={maximiseLabel}
                onClick={controls.toggleMaximise}
            >
                <Icon name={controls.maximized ? 'restore' : 'maximize'} size={13}/>
            </button>
            <button
                type="button"
                className="window-control is-close"
                title={uiText("关闭")}
                aria-label={uiText("关闭")}
                onClick={controls.close}
            >
                <Icon name="x" size={15}/>
            </button>
        </div>
    );
}

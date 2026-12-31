import {uiText} from '../i18n';
import type {ToastState} from '../types';
import {Icon} from './Icon';

/** Bottom-center transient feedback. Rendered with a key so each toast animates in. */
export function Toast({toast, onDismiss}: {toast: ToastState; onDismiss: () => void}) {
    if (!toast) return null;
    const error = toast.kind === 'error';
    return (
        <div className={`toast ${error ? 'is-error' : 'is-ok'}`} role={error ? 'alert' : 'status'}>
            <span className="toast-icon" aria-hidden="true">
                <Icon name={error ? 'alert' : 'check-circle'} size={17}/>
            </span>
            <span className="toast-text">{toast.text}</span>
            <button type="button" className="toast-close" onClick={onDismiss} aria-label={uiText("关闭提示")}>
                <Icon name="x" size={14}/>
            </button>
        </div>
    );
}

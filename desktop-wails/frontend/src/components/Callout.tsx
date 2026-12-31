import {uiText} from '../i18n';
import type {ReactNode} from 'react';
import {cx} from '../lib/format';
import {Icon, type IconName} from './Icon';

type Tone = 'info' | 'success' | 'warn' | 'danger';

const toneIcon: Record<Tone, IconName> = {
    info: 'info',
    success: 'check-circle',
    warn: 'alert',
    danger: 'alert',
};

/** Shared inline notice used for view notes, preview notices and errors. */
export function Callout({
    tone = 'info',
    title,
    icon,
    children,
    action,
    onDismiss,
    className,
    role,
}: {
    tone?: Tone;
    title?: ReactNode;
    icon?: IconName;
    children?: ReactNode;
    action?: ReactNode;
    onDismiss?: () => void;
    className?: string;
    role?: 'status' | 'alert' | 'note';
}) {
    return (
        <div
            className={cx('callout', `callout-${tone}`, className)}
            role={role ?? (tone === 'danger' ? 'alert' : 'status')}
        >
            <span className="callout-icon" aria-hidden="true">
                <Icon name={icon || toneIcon[tone]} size={18}/>
            </span>
            <div className="callout-body">
                {title && <div className="callout-title">{title}</div>}
                {children && <div className="callout-text">{children}</div>}
            </div>
            {action && <div className="callout-action">{action}</div>}
            {onDismiss && (
                <button type="button" className="callout-close" onClick={onDismiss} aria-label={uiText("关闭提示")}>
                    <Icon name="x" size={15}/>
                </button>
            )}
        </div>
    );
}

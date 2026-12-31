import {uiText} from '../i18n';
import type {ActionDef} from '../types';
import {tx} from '../lib/format';
import {Icon, sectionIcon} from './Icon';

/** Fixed page heading with category identity, progress note and section tools. */
export function ViewHeader({
    title,
    icon,
    groupLabel,
    subtitle,
    tools,
    onTool,
}: {
    title: string;
    en?: string;
    icon?: string;
    groupLabel?: string;
    subtitle?: string;
    tools: ActionDef[];
    onTool: (action: ActionDef) => void;
}) {
    return (
        <header className="view-header">
            <div className="view-header-inner">
                <div className="view-heading">
                    <span className="title-icon" aria-hidden="true">
                        <Icon name={sectionIcon(icon)} size={22}/>
                    </span>
                    <div className="view-heading-copy">
                        {groupLabel && (
                            <div className="eyebrow">
                                <span>{groupLabel}</span>
                            </div>
                        )}
                        <h1 className="page-title">{title}</h1>
                        {subtitle && <p className="page-subtitle" title={subtitle}>{subtitle}</p>}
                    </div>
                </div>
                {tools.length > 0 && (
                    <div className="page-tools">
                        {tools.map((tool, index) => {
                            const risky = Boolean(tool.experimental || tool.destructive);
                            const hint = tool.destructive
                                ? uiText("破坏性 / 恢复性操作")
                                : tool.experimental
                                    ? uiText("实验性操作，建议先保留原件备份")
                                    : undefined;
                            return (
                                <button
                                    type="button"
                                    key={index}
                                    className={`btn ${risky ? 'warn-soft' : 'soft'}`}
                                    title={hint}
                                    onClick={() => onTool(tool)}
                                >
                                    <Icon name={risky ? 'alert' : 'zap'} size={15}/>
                                    {tx(tool.label, uiText("工具"))}
                                </button>
                            );
                        })}
                    </div>
                )}
            </div>
        </header>
    );
}

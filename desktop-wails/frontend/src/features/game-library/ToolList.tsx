import {uiText} from '../../i18n';
import {Icon} from '../../components/Icon';
import {ModuleAuthors} from '../../components/ModuleAuthors';
import {needsBackupPicker} from '../../game-modules/workspaces';
import type {ExternalModuleInfo} from '../../types';
import {capabilityNames, isEditor, modeName} from './games';

export type ToolActions = {
    bridged: boolean;
    onLaunchExternalModule: (id: string, titleId?: string) => void;
    onStopExternalModule: (id: string) => void;
    onOpenWorkspace: (id: string) => void;
};
export function ToolList({
    tools,
    actions,
    titleId,
    preferred,
    choose,
}: {
    tools: ExternalModuleInfo[];
    actions: ToolActions;
    titleId?: string;
    preferred?: string;
    choose?: (id: string) => void;
}) {
    return (
        <div className="gl-tools">
            {tools.map((m) => {
                const label =
                    m.status === 'starting'
                        ? uiText("正在启动…")
                        : m.running
                          ? m.ui === 'none'
                              ? uiText("后台运行中")
                              : uiText("重新打开")
                          : needsBackupPicker(m)
                            ? uiText("选择存档")
                            : isEditor(m)
                              ? uiText("启动编辑器")
                              : uiText("启动工具");
                const art = m.iconDataUrl || m.coverDataUrl;
                const selected = preferred === m.id;
                return (
                    <article className="gl-tool" key={m.id}>
                        <span className="gl-tool-icon">
                            {art ? (
                                <img alt="" src={art} />
                            ) : (
                                <Icon name={m.ui === 'editor' ? 'sliders' : 'box'} size={21} />
                            )}
                        </span>
                        <div className="gl-copy">
                            <strong>
                                {m.name}
                                {m.running && <em>{uiText("运行中")}</em>}
                            </strong>
                            <small>
                                {modeName(m)} · v{m.version || '—'}
                                {m.capabilities?.length
                                    ? ' · ' + m.capabilities.map((c) => capabilityNames[c] || c).join(' / ')
                                    : ''}
                            </small>
                            <ModuleAuthors authors={m.authors} language={m.language} />
                            {!titleId && m.description && <p>{m.description}</p>}
                            {m.error && (
                                <p className="gl-error" role="alert">
                                    {m.error}
                                </p>
                            )}
                        </div>
                        <div className="gl-tool-buttons">
                            {choose && isEditor(m) && m.compatible && (
                                <button
                                    className="gl-link"
                                    type="button"
                                    aria-pressed={selected}
                                    onClick={() => choose(m.id)}
                                >
                                    {selected ? uiText("默认编辑器") : uiText("设为默认")}
                                </button>
                            )}
                            {m.running && m.kind === 'external' && (
                                <button
                                    className="btn sm"
                                    disabled={m.status === 'starting'}
                                    onClick={() => actions.onStopExternalModule(m.id)}
                                >
                                    {uiText("停止")}</button>
                            )}
                            <button
                                className="btn sm"
                                disabled={
                                    !actions.bridged ||
                                    !m.compatible ||
                                    m.status === 'starting' ||
                                    (m.running && (m.status === 'error' || m.ui === 'none'))
                                }
                                onClick={() =>
                                    m.kind === 'builtin'
                                        ? actions.onOpenWorkspace(m.id)
                                        : actions.onLaunchExternalModule(m.id, titleId)
                                }
                            >
                                {label}
                                <Icon name="chevron-right" size={14} />
                            </button>
                        </div>
                    </article>
                );
            })}
        </div>
    );
}

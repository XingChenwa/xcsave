import {Icon} from './Icon';
import {uiText} from '../i18n';
import {probeErrorLabel, serviceNodeTitle} from '../lib/serviceNodes';
import type {ServiceNodeReport} from '../types';
import './service-node.css';

type Props = {
    selected: string;
    report: ServiceNodeReport | null;
    loading: boolean;
    bridged: boolean;
    onOpen: () => void;
};

export function ServiceNodeCard({selected, report, loading, bridged, onOpen}: Props) {
    const current = selected === 'official' || selected === 'edgeone' ? serviceNodeTitle(selected) : '自动（原节点优先）';
    return (
        <section className="studio-card settings-card service-node-card">
            <div className="studio-section-head">
                <h2>{uiText('服务节点')}</h2>
            </div>
            <p className="settings-hint">
                {uiText('启动时会自动测速并让你选择线路；节点 2 不可用时自动回退节点 1 与官网备用。')}
            </p>
            <dl className="settings-facts">
                <div>
                    <dt>{uiText('当前节点')}</dt>
                    <dd>{uiText(current)}</dd>
                </div>
            </dl>
            {report && (
                <div className="service-node-summary" aria-label={uiText('上次测速结果')}>
                    {report.nodes.map((node) => (
                        <span key={node.id} className={node.available ? 'ok' : 'bad'}>
                            <b>{uiText(serviceNodeTitle(node.id))}</b>
                            <em>{node.available ? `${Math.max(0, Math.round(node.latencyMs))} ms` : uiText(probeErrorLabel(node))}</em>
                        </span>
                    ))}
                </div>
            )}
            <div className="service-node-card-actions">
                <button type="button" className="btn sm" disabled={!bridged || loading} onClick={onOpen}>
                    <Icon name="wifi" size={15} />
                    {loading ? uiText('正在测速…') : uiText('测速并切换节点')}
                </button>
                <span>{uiText('每次启动都会重新测速，由你确认使用的节点。')}</span>
            </div>
        </section>
    );
}

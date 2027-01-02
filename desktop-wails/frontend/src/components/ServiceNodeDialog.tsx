import {useEffect, useMemo, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {Icon} from './Icon';
import {uiText} from '../i18n';
import {initialNodeChoice, nodeMetadata, probeAddress, probeErrorLabel, SELECTABLE_NODE_IDS, type SelectableNodeID} from '../lib/serviceNodes';
import type {ServiceNodeReport} from '../types';
import '../pages/access.css';
import './service-node.css';

type Props = {
    report: ServiceNodeReport | null;
    loading: boolean;
    selecting: boolean;
    error?: string;
    onChoose: (id: SelectableNodeID) => void;
    onSkip: () => void;
    onRetry: () => void;
};

// The startup speed test only measures the two fixed xcsave API nodes. It
// never accepts an arbitrary URL, account token or cookie from the renderer.
export function ServiceNodeDialog({report, loading, selecting, error, onChoose, onSkip, onRetry}: Props) {
    const ref = useRef<HTMLDialogElement>(null);
    const [choice, setChoice] = useState<SelectableNodeID | ''>(() => initialNodeChoice(report));
    useEffect(() => {
        setChoice(initialNodeChoice(report));
    }, [report]);
    useEffect(() => {
        const dialog = ref.current;
        if (!dialog) return;
        if (!dialog.open) dialog.showModal();
        return () => {
            if (dialog.open) dialog.close();
        };
    }, []);

    const busy = loading || selecting;
    const byId = useMemo(() => new Map((report?.nodes ?? []).map((node) => [node.id, node])), [report]);
    const nodes = SELECTABLE_NODE_IDS.map((id) => ({id, probe: byId.get(id)}));
    const anyAvailable = nodes.some((node) => node.probe?.available);
    const confirmDisabled = busy || !choice || !nodes.some((node) => node.id === choice && node.probe?.available);
    const content = (
        <dialog
            ref={ref}
            className="access-prompt service-node-prompt"
            aria-labelledby="service-node-heading"
            onCancel={(event) => {
                event.preventDefault();
                if (!selecting) onSkip();
            }}
        >
            <button
                type="button"
                className="studio-icon-btn"
                aria-label={uiText('关闭节点选择')}
                disabled={selecting}
                onClick={onSkip}
            >
                <Icon name="x" size={17} />
            </button>
            <img src="/brand-icon.png" alt="" width={44} height={44} />
            <h2 id="service-node-heading">{uiText('选择服务节点')}</h2>
            <div className="service-node-toolbar">
                <span role="status" aria-live="polite">
                    {loading ? uiText('正在测速…') : report ? uiText('测速完成') : ''}
                </span>
                <button type="button" className="btn ghost sm" disabled={busy} onClick={onRetry}>
                    <Icon name="refresh" size={14} />
                    {uiText('重新测速')}
                </button>
            </div>
            {error && <p role="alert">{error}</p>}
            <div className="service-node-list" role="radiogroup" aria-label={uiText('选择服务节点')}>
                {nodes.map(({id, probe}) => {
                    const meta = nodeMetadata[id];
                    const available = Boolean(probe?.available);
                    const disabled = busy || !available;
                    const selected = choice === id;
                    const fastest = report?.fastest === id;
                    const current = report?.selected === id && available;
                    const savedUnavailable = report?.selected === id && !available;
                    const fallback = Boolean(probe?.viaFallback);
                    const address = probeAddress(probe);
                    return (
                        <label
                            key={id}
                            className={`service-node-option${selected ? ' selected' : ''}${disabled ? ' disabled' : ''}`}
                        >
                            <input
                                type="radio"
                                name="service-node"
                                value={id}
                                checked={selected}
                                disabled={disabled}
                                onChange={() => setChoice(id)}
                            />
                            <span className="service-node-radio" aria-hidden="true" />
                            <span className="service-node-body">
                                <span className="service-node-head">
                                    <strong>{uiText(meta.title)}</strong>
                                    <span className="service-node-badges">
                                        {fastest && <em className="service-node-badge fast">{uiText('测速最快')}</em>}
                                        {current && <em className="service-node-badge current">{uiText('当前使用')}</em>}
                                        {savedUnavailable && <em className="service-node-badge backup">{uiText('上次选择 · 不可用')}</em>}
                                        {fallback && <em className="service-node-badge backup">{uiText('官网备用')}</em>}
                                    </span>
                                </span>
                                <span className={`service-node-status${available ? ' ok' : ' bad'}`}>
                                    {probe ? (
                                        available ? (
                                            <>
                                                <b>{Math.max(0, Math.round(probe.latencyMs))} ms</b>
                                                {address && (
                                                    <span>
                                                        {uiText('解析 IP')} {address}
                                                        {probe.ips && probe.ips.length > 1 ? ` +${probe.ips.length - 1}` : ''}
                                                    </span>
                                                )}
                                            </>
                                        ) : (
                                            <>
                                                <b>{uiText('不可用')}</b>
                                                <span>{uiText(probeErrorLabel(probe))}</span>
                                            </>
                                        )
                                    ) : (
                                        <span>{loading ? uiText('正在测速…') : uiText('等待测速')}</span>
                                    )}
                                </span>
                            </span>
                        </label>
                    );
                })}
            </div>
            {!loading && report && !anyAvailable && (
                <p className="service-node-empty" role="alert">
                    {uiText('节点 1 和节点 2 当前都不可用。你可以先使用本地功能，稍后重新测速。')}
                </p>
            )}
            <footer>
                <button type="button" className="btn" disabled={selecting} onClick={onSkip}>
                    {uiText('仅使用本地功能')}
                </button>
                <button
                    type="button"
                    className="btn primary"
                    disabled={confirmDisabled}
                    onClick={() => {
                        if (choice) onChoose(choice);
                    }}
                >
                    {selecting ? uiText('正在切换…') : uiText('使用此节点')}
                </button>
            </footer>
            <small>
                {uiText('节点 2 不可用时会自动回退到节点 1 和官网备用。选择会保存，下次启动仍会重新测速。')}
            </small>
        </dialog>
    );
    return typeof document === 'undefined' ? content : createPortal(content, document.body);
}

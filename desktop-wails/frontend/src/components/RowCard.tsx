import {uiText} from '../i18n';
import {useEffect, useState} from 'react';
import type {ActionDef, ConditionMetric, RowDef} from '../types';
import {cx, tx} from '../lib/format';
import {faceUrl, playerFaceUrl, resolveVisualArt} from '../lib/assets';
import {ConditionSlider} from './ConditionSlider';
import {FaceAvatar} from './FaceAvatar';
import {Icon} from './Icon';

export type RowActionHandler = (action: ActionDef, title: string, subtitle?: string) => void;
export type MetricHandler = (metric: ConditionMetric, value: number) => Promise<boolean>;

export function rowHasArt(row: RowDef): boolean {
    return Boolean(resolveVisualArt(row.visual));
}

function leadFace(row: RowDef, title: string): {src: string; name: string} | null {
    if (row.npcLook?.faceHash) {
        return {src: faceUrl(row.npcLook.faceHash), name: title};
    }
    if (row.playerModel?.character) {
        return {src: playerFaceUrl(row.playerModel.character), name: row.playerModel.character};
    }
    // Engine condition rows only carry the character name; the two playable
    // protagonists have bundled portraits, so reuse them for a richer row.
    const conditionCharacter = row.conditionMetric?.character;
    if (conditionCharacter && /^(lucia|jason)$/i.test(conditionCharacter)) {
        return {src: playerFaceUrl(conditionCharacter), name: conditionCharacter};
    }
    return null;
}

function interactiveSlider(row: RowDef): boolean {
    const metric = row.conditionMetric;
    return Boolean(
        metric &&
        typeof metric.value === 'number' &&
        typeof metric.min === 'number' &&
        typeof metric.max === 'number' &&
        metric.max > metric.min &&
        Number.isFinite(metric.max - metric.min) &&
        metric.max - metric.min < 1e15,
    );
}

export function RowActionButton({action, title, subtitle, onAction}: {
    action: ActionDef;
    title: string;
    subtitle?: string;
    onAction: RowActionHandler;
}) {
    const risky = Boolean(action.experimental || action.destructive);
    const hint = action.destructive
        ? uiText("破坏性 / 恢复性操作")
        : action.experimental
            ? uiText("实验性操作，建议先保留原件备份")
            : undefined;
    return (
        <button
            type="button"
            className={cx('btn sm row-action', risky ? 'is-warn' : 'soft')}
            title={hint}
            onClick={() => onAction(action, title, subtitle)}
        >
            {risky ? <Icon name="alert" size={14}/> : action.fields?.length ? <Icon name="pencil" size={14}/> : null}
            <span>{tx(action.label, uiText("执行"))}</span>
            {action.go && <Icon name="chevron-right" size={14}/>}
        </button>
    );
}

function Artwork({src, alt}: {src: string; alt: string}) {
    const [broken, setBroken] = useState(false);
    useEffect(() => setBroken(false), [src]);
    if (broken) {
        return (
            <span className="art-fallback" aria-hidden="true">
                <Icon name="image" size={22}/>
            </span>
        );
    }
    return (
        <img
            className="art-img"
            src={src}
            alt={alt}
            loading="lazy"
            decoding="async"
            onError={() => setBroken(true)}
        />
    );
}

/** One engine row rendered as a list card or a gallery media card. */
export function RowCard({
    row,
    variant = 'list',
    onAction,
    onApplyMetric,
}: {
    row: RowDef;
    variant?: 'list' | 'media';
    onAction: RowActionHandler;
    onApplyMetric?: MetricHandler;
}) {
    const title = tx(row.title, uiText("（未命名）"));
    const subtitle = tx(row.subtitle, '');
    const actions = row.actions || [];
    const artSrc = resolveVisualArt(row.visual);
    const face = artSrc ? null : leadFace(row, title);
    const slider = interactiveSlider(row) && onApplyMetric ? row.conditionMetric : undefined;

    if (variant === 'media' && artSrc) {
        return (
            <article className="row-card is-media">
                <div className="media-art">
                    <Artwork src={artSrc} alt={title}/>
                </div>
                <div className="media-body">
                    <div className="row-main">
                        <h3 className="row-title">{title}</h3>
                        {subtitle && <p className="row-sub">{subtitle}</p>}
                    </div>
                    {actions.length > 0 && (
                        <div className="row-actions">
                            {actions.map((action, index) => (
                                <RowActionButton
                                    key={index}
                                    action={action}
                                    title={title}
                                    subtitle={subtitle}
                                    onAction={onAction}
                                />
                            ))}
                        </div>
                    )}
                </div>
            </article>
        );
    }

    return (
        <article className={cx('row-card', artSrc && 'has-art', face && 'has-face', slider && 'has-slider')}>
            {artSrc && (
                <div className="row-thumb">
                    <Artwork src={artSrc} alt={title}/>
                </div>
            )}
            {face && <FaceAvatar name={face.name} src={face.src}/>}
            <div className="row-main">
                <h3 className="row-title">{title}</h3>
                {subtitle && <p className="row-sub">{subtitle}</p>}
                {slider && onApplyMetric && (
                    <ConditionSlider metric={slider} onApply={onApplyMetric}/>
                )}
            </div>
            {actions.length > 0 && (
                <div className="row-actions">
                    {actions.map((action, index) => (
                        <RowActionButton
                            key={index}
                            action={action}
                            title={title}
                            subtitle={subtitle}
                            onAction={onAction}
                        />
                    ))}
                </div>
            )}
        </article>
    );
}

import {uiText} from '../i18n';
import {useCallback, useEffect, useRef, useState} from 'react';
import type {CSSProperties} from 'react';
import type {ConditionMetric} from '../types';
import {clampValue, fmtNum} from '../lib/format';

const COMMIT_KEYS = new Set([
    'ArrowLeft',
    'ArrowRight',
    'ArrowUp',
    'ArrowDown',
    'PageUp',
    'PageDown',
    'Home',
    'End',
]);

/**
 * Draggable slider bound to a condition metric (health, armor, relationship,
 * fitness level …). Dragging previews the value; releasing commits it once and
 * rolls the thumb back if the engine rejects the edit.
 */
export function ConditionSlider({metric, onApply}: {
    metric: ConditionMetric;
    onApply: (metric: ConditionMetric, value: number) => Promise<boolean>;
}) {
    const lo = metric.min as number;
    const hi = metric.max as number;
    const step = Number.isInteger(lo) && Number.isInteger(hi) && hi - lo <= 2000 ? 1 : (hi - lo) / 200;
    const [value, setValue] = useState<number>(() => clampValue(metric.value as number, lo, hi));
    const [committed, setCommitted] = useState<number>(() => clampValue(metric.value as number, lo, hi));
    const [saving, setSaving] = useState(false);
    const alive = useRef(true);

    useEffect(() => {
        alive.current = true;
        return () => {
            alive.current = false;
        };
    }, []);

    // Reflect external reloads (undo, section refresh) into the slider.
    useEffect(() => {
        const next = clampValue(metric.value as number, lo, hi);
        setValue(next);
        setCommitted(next);
    }, [metric.value, lo, hi]);

    const commit = useCallback(async (next: number) => {
        if (next === committed || saving) return;
        setSaving(true);
        const ok = await onApply(metric, next);
        if (!alive.current) return;
        if (ok) {
            setCommitted(next);
            setValue(next);
        } else {
            setValue(committed);
        }
        setSaving(false);
    }, [committed, metric, onApply, saving]);

    const pct = hi > lo ? ((value - lo) / (hi - lo)) * 100 : 0;

    return (
        <div className={`slider ${saving ? 'is-saving' : ''}`} title={metric.key}>
            <input
                type="range"
                className="slider-input"
                min={lo}
                max={hi}
                step={step}
                value={value}
                disabled={saving}
                aria-label={metric.key || uiText('状态')}
                style={{'--fill': `${pct}%`} as CSSProperties}
                onChange={(event) => setValue(Number(event.target.value))}
                onPointerUp={() => void commit(value)}
                onKeyUp={(event) => {
                    if (COMMIT_KEYS.has(event.key)) void commit(value);
                }}
                onBlur={() => {
                    if (value !== committed) void commit(value);
                }}
            />
            <output className="slider-value">
                {saving ? uiText("保存中…") : `${fmtNum(value)} / ${fmtNum(hi)}`}
            </output>
        </div>
    );
}

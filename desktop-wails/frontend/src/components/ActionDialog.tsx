import {uiText} from '../i18n';
import {Select} from './Select';
import {useEffect, useId} from 'react';
import type {DialogState} from '../types';
import {tx} from '../lib/format';
import {Callout} from './Callout';
import {Icon} from './Icon';

/**
 * Modal editor generated from an engine action's field definitions. Supports
 * selects, booleans (segmented control), numbers, text and JSON textareas, with
 * client-side validation errors shown inline.
 */
export function ActionDialog({
    state,
    onClose,
    onSubmit,
    onChange,
}: {
    state: NonNullable<DialogState>;
    onClose: () => void;
    onSubmit: () => void;
    onChange: (key: string, value: string) => void;
}) {
    const titleId = useId();
    const baseId = useId();
    const action = state.action;
    const fields = action.fields || [];
    const busy = Boolean(state.busy);
    const contextLine = [state.title, state.subtitle].filter(Boolean).join(' · ');

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || busy) return;
            event.preventDefault();
            onClose();
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [busy, onClose]);

    return (
        <div
            className="overlay"
            onMouseDown={(event) => {
                if (event.target === event.currentTarget && !busy) onClose();
            }}
        >
            <form
                className="dialog"
                role="dialog"
                aria-modal="true"
                aria-labelledby={titleId}
                onSubmit={(event) => {
                    event.preventDefault();
                    if (!busy) onSubmit();
                }}
            >
                <div className="dialog-head">
                    <span className="dialog-icon" aria-hidden="true">
                        <Icon name={action.destructive ? 'alert' : action.go ? 'arrow-right' : 'pencil'} size={19}/>
                    </span>
                    <div className="dialog-heading">
                        <h3 id={titleId}>{tx(action.label, uiText("编辑"))}</h3>
                        {contextLine && <p>{contextLine}</p>}
                    </div>
                    <button
                        type="button"
                        className="btn ghost icon-only sm dialog-close"
                        onClick={onClose}
                        disabled={busy}
                        aria-label={uiText("关闭对话框")}
                        title={uiText("关闭（Esc）")}
                    >
                        <Icon name="x" size={16}/>
                    </button>
                </div>

                <div className="dialog-fields">
                    {fields.map((field, index) => {
                        const label = tx(field.label, field.key);
                        const value = state.values[field.key] ?? '';
                        const fieldId = `${baseId}-${field.key.replace(/[^a-zA-Z0-9_-]/g, '_')}`;
                        const autoFocus = index === 0;

                        if (field.choices && field.choices.length > 0) {
                            return (
                                <div className="form-field" key={field.key}>
                                    <label className="form-label" htmlFor={fieldId}>{label}</label>
                                    <Select id={fieldId} label={label} className="form-input form-select"
                                        value={value} autoFocus={autoFocus} disabled={busy}
                                        onChange={choice => onChange(field.key, choice)}
                                        options={field.choices.map((choice, index) => ({
                                            value: String(index), label: tx(choice.label, String(choice.value)),
                                        }))}/>
                                </div>
                            );
                        }

                        if (typeof field.value === 'boolean') {
                            return (
                                <div className="form-field" key={field.key}>
                                    <span className="form-label" id={`${fieldId}-label`}>{label}</span>
                                    <div
                                        className="segmented"
                                        role="group"
                                        aria-labelledby={`${fieldId}-label`}
                                    >
                                        <button
                                            type="button"
                                            className={value === 'true' ? 'is-active' : ''}
                                            aria-pressed={value === 'true'}
                                            autoFocus={autoFocus}
                                            disabled={busy}
                                            onClick={() => onChange(field.key, 'true')}
                                        >
                                            {uiText("是")}</button>
                                        <button
                                            type="button"
                                            className={value === 'false' ? 'is-active' : ''}
                                            aria-pressed={value === 'false'}
                                            disabled={busy}
                                            onClick={() => onChange(field.key, 'false')}
                                        >
                                            {uiText("否")}</button>
                                    </div>
                                </div>
                            );
                        }

                        if (field.type === 'json') {
                            return (
                                <div className="form-field" key={field.key}>
                                    <label className="form-label" htmlFor={fieldId}>{label}</label>
                                    <textarea
                                        id={fieldId}
                                        className="form-input form-textarea"
                                        rows={5}
                                        spellCheck={false}
                                        value={value}
                                        autoFocus={autoFocus}
                                        disabled={busy}
                                        onChange={(event) => onChange(field.key, event.target.value)}
                                    />
                                    <p className="form-hint">{uiText("请填写合法的 JSON；对象和数组会按原结构写入。")}</p>
                                </div>
                            );
                        }

                        const numeric = field.type === 'int' || field.type === 'number';
                        const hasRange =
                            typeof field.min === 'number' &&
                            typeof field.max === 'number' &&
                            field.max - field.min < 1e15;
                        return (
                            <div className="form-field" key={field.key}>
                                <label className="form-label" htmlFor={fieldId}>{label}</label>
                                <input
                                    id={fieldId}
                                    className="form-input"
                                    type={numeric ? 'number' : 'text'}
                                    step={field.type === 'int' ? 1 : 'any'}
                                    inputMode={numeric ? 'decimal' : undefined}
                                    value={value}
                                    autoFocus={autoFocus}
                                    disabled={busy}
                                    onChange={(event) => onChange(field.key, event.target.value)}
                                />
                                {hasRange && (
                                    <p className="form-hint">
                                        {uiText("可填范围：")} {field.min} – {field.max}
                                    </p>
                                )}
                            </div>
                        );
                    })}
                </div>

                {(action.experimental || action.destructive) && (
                    <Callout
                        tone="warn"
                        icon={action.destructive ? 'alert' : 'flask'}
                        className="dialog-note"
                    >
                        {action.destructive
                            ? uiText("这是破坏性或恢复性操作，请确认后再保存。")
                            : uiText("这是实验性功能，建议先保留原始存档备份。")}
                    </Callout>
                )}

                {state.error && (
                    <Callout tone="danger" icon="alert" className="dialog-error">
                        {state.error}
                    </Callout>
                )}

                <p className="dialog-footnote">
                    <Icon name="shield" size={14}/>
                    {uiText("保存后仍可撤销，导出时才会写入文件。")}</p>

                <div className="dialog-actions">
                    <button type="button" className="btn ghost" onClick={onClose} disabled={busy}>
                        {uiText("取消")}</button>
                    <button type="submit" className="btn primary" disabled={busy}>
                        {busy && <span className="spinner" aria-hidden="true"/>}
                        {busy ? uiText("保存中…") : tx(action.label, uiText("保存修改"))}
                    </button>
                </div>
            </form>
        </div>
    );
}

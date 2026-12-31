import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import {fieldText} from './SectionTree';
import {ChoiceField} from './ChoiceField';
import {Fragment, useId} from 'react';
import {Icon} from '../../components/Icon';
import type {ModuleFormField, ModuleFormValue} from './types';
import {activeField, shown, crossSlotPatch, problem, type Values} from './fields';

export function ModuleFormFields({
    fields,
    values,
    busy,
    onChange,
    baseline,
    layout,
    siblings,
    onPatch,
}: {
    fields: ModuleFormField[];
    values: Values;
    busy?: boolean;
    onChange: (id: string, value: ModuleFormValue) => void;
    baseline?: Values;
    layout?: 'cards' | 'rows' | 'table';
    siblings?: Map<string, ModuleFormField[]>;
    onPatch?: (patch: Values) => void;
}) {
    const prefix = useId();
    return (
        <div
            className={
                'module-native-fields' +
                (layout === 'table' ? ' is-rows xc-table' : layout === 'rows' ? ' is-rows' : '')
            }
        >
            {fields.map((field, i) => {
                const id = prefix + '-module-field-' + field.id;
                const value = values[field.id];
                if (!shown(field, values)) return null;
                const disabled = busy || field.readOnly || !activeField(field, values);
                const set = (v: ModuleFormValue) => onChange(field.id, v);
                const warning = activeField(field, values) ? problem(field, value) : '';
                const numeric = field.type === 'integer' || field.type === 'number';
                const changed = baseline && baseline[field.id] !== value;
                const siblingsCount = field.syncKey ? siblings?.get(field.syncKey)?.length || 0 : 0;
                const patch = siblingsCount > 1 && siblings ? crossSlotPatch(field, values, siblings) : {};
                const count = Object.keys(patch).length;
                const step = field.step ?? (field.type === 'integer' ? 1 : 'any');
                const title = (
                    <>
                        {field.label}
                        {field.required && <span aria-hidden="true"> *</span>}
                        {field.readOnly && <small>{uiText("只读")}</small>}
                    </>
                );
                const validRange = numeric && (field.min != null || field.max != null);
                return (
                    <Fragment key={field.id}>
                        {field.section && field.section !== fields[i - 1]?.section && (
                            <h3 className="native-section">{field.section}</h3>
                        )}
                        <div
                            className={
                                'form-field' + (changed ? ' is-changed' : '') + (warning ? ' with-error' : '')
                            }
                            data-field={field.id}
                        >
                            <div className="native-label">
                                {field.type === 'boolean' ? (
                                    <label className="module-form-toggle" htmlFor={id}>
                                        <input
                                            id={id}
                                            type="checkbox"
                                            checked={value === true}
                                            disabled={disabled}
                                            onChange={(e) => set(e.target.checked)}
                                        />
                                        <span>{title}</span>
                                    </label>
                                ) : (
                                    <label className="form-label" htmlFor={id}>
                                        {title}
                                    </label>
                                )}
                                {validRange && (
                                    <small>
                                        {[
                                            field.min != null ? uiText("最低 ") + field.min : '',
                                            field.max != null ? uiText("最高 ") + field.max : '',
                                            field.step ? uiText("步长 ") + field.step : '',
                                        ]
                                            .filter(Boolean)
                                            .join(' · ')}
                                    </small>
                                )}
                                {field.help && <p className="settings-hint">{field.help}</p>}
                            </div>
                            {field.type !== 'boolean' && (
                                <div className="native-control">
                                    {['multiselect', 'search', 'images'].includes(field.control || '') ? (
                                        <ChoiceField
                                            field={field}
                                            id={id}
                                            value={value}
                                            disabled={disabled}
                                            set={set}
                                        />
                                    ) : field.type === 'select' ? (
                                        field.control === 'segments' ? (
                                            <div
                                                className="native-segments"
                                                role="group"
                                                aria-label={field.label}
                                                id={id}
                                            >
                                                {!field.required && (
                                                    <button
                                                        type="button"
                                                        aria-pressed={value == null}
                                                        onClick={() => set(null)}
                                                        disabled={disabled}
                                                    >
                                                        {uiText("未选择")}</button>
                                                )}
                                                {field.options?.map((o) => (
                                                    <button
                                                        type="button"
                                                        key={o.value}
                                                        disabled={disabled}
                                                        aria-pressed={o.value === value}
                                                        onClick={() => set(o.value)}
                                                    >
                                                        {o.label}
                                                    </button>
                                                ))}
                                            </div>
                                        ) : (
                                            <Select className="form-input" id={id} label={field.label}
                                                value={typeof value === 'string' ? value : ''}
                                                disabled={disabled} required={field.required} onChange={next => set(next || null)}
                                                options={[
                                                    {value: '', label: uiText("请选择"), disabled: field.required},
                                                    ...(field.options ?? []),
                                                ]}/>
                                        )
                                    ) : field.control === 'textarea' ? (
                                        <textarea
                                            className="form-input"
                                            rows={3}
                                            id={id}
                                            disabled={busy}
                                            readOnly={field.readOnly}
                                            required={field.required}
                                            value={String(value ?? '')}
                                            onChange={(e) => set(e.target.value)}
                                        />
                                    ) : (
                                        <>
                                            {field.control === 'slider' && (
                                                <input
                                                    type="range"
                                                    className="native-range"
                                                    aria-label={field.label + uiText(" 滑块")}
                                                    min={field.min}
                                                    max={field.max}
                                                    step={step}
                                                    value={typeof value === 'number' ? value : field.min}
                                                    disabled={disabled}
                                                    onChange={(e) => set(Number(e.target.value))}
                                                />
                                            )}
                                            <input
                                                className="form-input"
                                                id={id}
                                                type={numeric ? 'number' : 'text'}
                                                aria-invalid={!!warning}
                                                disabled={busy}
                                                readOnly={field.readOnly}
                                                required={field.required}
                                                min={field.min}
                                                max={field.max}
                                                step={step}
                                                value={
                                                    typeof value === 'number' || typeof value === 'string'
                                                        ? value
                                                        : ''
                                                }
                                                onChange={(e) =>
                                                    set(
                                                        !numeric
                                                            ? e.target.value
                                                            : e.target.value === ''
                                                              ? null
                                                              : Number(e.target.value),
                                                    )
                                                }
                                            />
                                        </>
                                    )}
                                    {field.unit && <span>{field.unit}</span>}
                                </div>
                            )}
                            {warning && (
                                <small className="native-warning" role="alert">
                                    {warning}
                                </small>
                            )}
                            {baseline && layout === 'table' && (
                                <small className="xc-before">
                                    {uiText("原值")} {fieldText(field, baseline[field.id])}
                                </small>
                            )}
                            {(changed || siblingsCount > 1) && (
                                <div className="native-ops">
                                    {changed && baseline && (
                                        <button
                                            type="button"
                                            disabled={disabled}
                                            onClick={() => set(baseline[field.id])}
                                        >
                                            <Icon name="undo" size={13} />
                                            {uiText("还原此项")}</button>
                                    )}
                                    {siblingsCount > 1 && (
                                        <button
                                            type="button"
                                            disabled={disabled || !count}
                                            onClick={() => onPatch?.(patch)}
                                        >
                                            {count
                                                ? uiText("应用到其他 ") + count + uiText(" 个槽位")
                                                : value == null || warning
                                                  ? uiText("填写后可跨槽应用")
                                                  : uiText("各槽位已一致")}
                                        </button>
                                    )}
                                </div>
                            )}
                        </div>
                    </Fragment>
                );
            })}
        </div>
    );
}

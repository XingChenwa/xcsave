import {uiText} from '../../i18n';
import {Select} from '../../components/Select';
import type {ModuleFormField, ModuleFormValue} from './types';
export function ChoiceField({
    field,
    value,
    set,
    disabled,
    id,
}: {
    field: ModuleFormField;
    value: ModuleFormValue;
    set: (v: ModuleFormValue) => void;
    disabled?: boolean;
    id: string;
}) {
    const options = field.options || [];
    if (field.control === 'search')
        return (
            <Select id={id} className="form-input" label={field.label} search="筛选选项"
                disabled={disabled} required={field.required} value={String(value ?? '')}
                onChange={next => set(next || null)}
                options={[
                    ...(!field.required || value == null ? [{value: '', label: uiText("请选择"), disabled: field.required}] : []),
                    ...options.map(o => ({...o, keywords: o.value})),
                ]}/>
        );
    const multi = field.control === 'multiselect';
    const chosen: string[] = multi ? JSON.parse(String(value || '[]')) : [String(value)];
    return (
        <div id={id} aria-label={field.label} role="group" className="xc-choice-grid">
            {options.map((o) => {
                const active = chosen.includes(o.value);
                return (
                    <button
                        type="button"
                        key={o.value}
                        disabled={disabled}
                        aria-pressed={active}
                        onClick={() =>
                            set(
                                multi
                                    ? JSON.stringify(
                                          active
                                              ? chosen.filter((v) => v !== o.value)
                                              : chosen.concat(o.value),
                                      )
                                    : active && !field.required
                                      ? null
                                      : o.value,
                            )
                        }
                    >
                        {o.image && <img loading="lazy" src={o.image} alt="" />}
                        {multi && (active ? '✓ ' : '＋ ')}
                        {o.label}
                    </button>
                );
            })}
        </div>
    );
}

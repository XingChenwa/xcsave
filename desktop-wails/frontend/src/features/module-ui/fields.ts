import {uiText} from '../../i18n';
import type {EditorCategory, ModuleFormField, ModuleFormValue} from './types';
export type Values = Record<string, ModuleFormValue>;

export function shown(f: ModuleFormField, v: Values) {
    return !f.visibleWhen || (v[f.visibleWhen.field] ?? null) === f.visibleWhen.equals;
}
export function activeField(f: ModuleFormField, v: Values) {
    return shown(f, v) && (!f.enabledWhen || (v[f.enabledWhen.field] ?? null) === f.enabledWhen.equals);
}
export function dependentDraft(fields: ModuleFormField[], baseline: Values, values: Values) {
    // Never submit a stale hidden value. A change of condition resets its dependants in the same undo step.
    const next = {...values};
    for (let i = 0; i < fields.length; i++) {
        let change = false;
        for (const f of fields)
            if ((f.enabledWhen || f.visibleWhen) && !activeField(f, next) && next[f.id] !== baseline[f.id]) {
                next[f.id] = baseline[f.id];
                change = true;
            }
        if (!change) break;
    }
    return next;
}
export function problem(field: ModuleFormField, value: ModuleFormValue) {
    if (field.control === 'multiselect' && field.required && value === '[]') return uiText("请至少选择一项");
    if (value == null || (field.type === 'text' && typeof value === 'string' && !value.trim()))
        return field.required ? uiText("此项必填") : '';
    if (typeof value === 'string' && field.maxLength && [...value].length > field.maxLength)
        return uiText("最多 ") + field.maxLength + uiText(" 个字符");
    if (typeof value === 'number') {
        if (field.type === 'integer' && !Number.isSafeInteger(value)) return uiText("请填写有效整数");
        if (field.min != null && value < field.min) return uiText("最小值为 ") + field.min;
        if (field.max != null && value > field.max) return uiText("最大值为 ") + field.max;
        if (field.step) {
            const n = (value - (field.min || 0)) / field.step;
            if (!Number.isFinite(n) || Math.abs(n - Math.round(n)) > 1e-7) return uiText("步长为 ") + field.step;
        }
    }
    return '';
}

export function syncTargets(categories: EditorCategory[]) {
    const index = new Map<string, ModuleFormField[]>();
    for (const field of categories.flatMap((c) => c.fields)) {
        if (!field.syncKey || field.readOnly) continue;
        const siblings = index.get(field.syncKey) || [];
        siblings.push(field);
        index.set(field.syncKey, siblings);
    }
    return index;
}

export function crossSlotPatch(
    field: ModuleFormField,
    values: Values,
    index: ReturnType<typeof syncTargets>,
) {
    const value = values[field.id];
    if (!field.syncKey || field.readOnly || value == null || problem(field, value)) return {};
    const targets = index.get(field.syncKey) || [];
    return Object.fromEntries(
        targets
            .filter(
                (other) =>
                    other.id !== field.id &&
                    !other.readOnly &&
                    activeField(other, values) &&
                    other.type === field.type &&
                    values[other.id] !== value &&
                    !problem(other, value),
            )
            .map((other) => [other.id, value]),
    );
}

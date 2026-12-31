import {uiText} from '../i18n';
import type {ActionDef, FieldDef} from '../types';
import {tx} from './format';

/** Turns the server field defaults into the string values the form controls use. */
export function initialValues(fields: FieldDef[]): Record<string, string> {
    const out: Record<string, string> = {};
    for (const field of fields) {
        if (field.choices && field.choices.length > 0) {
            const index = field.choices.findIndex((choice) => String(choice.value) === String(field.value));
            out[field.key] = String(index >= 0 ? index : 0);
        } else if (typeof field.value === 'boolean') {
            out[field.key] = field.value ? 'true' : 'false';
        } else {
            out[field.key] = field.value === undefined || field.value === null ? '' : String(field.value);
        }
    }
    return out;
}

/**
 * Builds an engine operation from a dialog form. Uses a "slot action body"
 * envelope: { ...body, ...fields, slot, action }.
 */
export function buildOperation(
    slot: string,
    action: ActionDef,
    values: Record<string, string>,
): {op?: Record<string, any>; error?: string} {
    const op: Record<string, any> = {...(action.body || {})};
    for (const field of action.fields || []) {
        const label = tx(field.label, field.key);
        const raw = (values[field.key] ?? '').trim();
        if (field.choices && field.choices.length > 0) {
            const index = Number(raw);
            if (!Number.isInteger(index) || index < 0 || index >= field.choices.length) {
                return {error: `「${label}${uiText("」选项无效")}`};
            }
            op[field.key] = field.choices[index].value;
        } else if (field.type === 'int' || field.type === 'number') {
            let parsed: number;
            if (field.type === 'int') {
                parsed = /^[+-]?\d+$/.test(raw) ? Number(raw) : NaN;
            } else {
                parsed = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/.test(raw) ? Number(raw) : NaN;
            }
            if (!Number.isFinite(parsed)) {
                return {error: `「${label}${uiText("」需要填写数字")}`};
            }
            if (typeof field.min === 'number' && parsed < field.min) {
                return {error: `「${label}${uiText("」不能小于 ")}${field.min}`};
            }
            if (typeof field.max === 'number' && parsed > field.max) {
                return {error: `「${label}${uiText("」不能大于 ")}${field.max}`};
            }
            op[field.key] = parsed;
        } else if (typeof field.value === 'boolean') {
            op[field.key] = raw === 'true';
        } else {
            op[field.key] = values[field.key] ?? '';
        }
    }
    op.slot = slot;
    op.action = action.action;
    return {op};
}

function fieldDisplay(field: FieldDef, raw: string): string {
    if (field.choices && field.choices.length > 0) {
        const index = Number(raw);
        const choice = Number.isInteger(index) ? field.choices[index] : undefined;
        return tx(choice?.label, String(choice?.value ?? raw));
    }
    if (typeof field.value === 'boolean') {
        return raw === 'true' ? uiText("是") : uiText("否");
    }
    return raw === '' ? uiText("（空）") : raw;
}

function fieldOldRaw(field: FieldDef): string {
    if (field.choices && field.choices.length > 0) {
        const index = field.choices.findIndex((choice) => String(choice.value) === String(field.value));
        return String(index >= 0 ? index : 0);
    }
    if (typeof field.value === 'boolean') return field.value ? 'true' : 'false';
    return field.value === undefined || field.value === null ? '' : String(field.value);
}

/** Compact, local-language change summary used by the pending-changes inspector. */
export function describeAction(action: ActionDef, values: Record<string, string>): string {
    const parts: string[] = [];
    for (const field of action.fields || []) {
        const oldRaw = fieldOldRaw(field);
        const newRaw = (values[field.key] ?? '').trim();
        if (oldRaw === newRaw) continue;
        parts.push(`${tx(field.label, field.key)} ${fieldDisplay(field, oldRaw)} → ${fieldDisplay(field, newRaw)}`);
    }
    return parts.join(' · ');
}

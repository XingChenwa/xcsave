import {uiText} from '../i18n';
import type {ModuleDef} from '../game-modules';
import type {SlotDef} from '../types';

type SlotLike = Pick<SlotDef, 'file' | 'inner' | 'name' | 'label'> | string | null | undefined;

function leafName(value?: string | null): string {
    if (!value) return '';
    const clean = value.split('\\').join('/');
    return clean.slice(clean.lastIndexOf('/') + 1);
}

function slotLeaf(slot: SlotLike): string {
    if (!slot) return '';
    if (typeof slot === 'string') return leafName(slot);
    return leafName(slot.file) || leafName(slot.inner) || leafName(slot.name) || leafName(slot.label);
}

/** Raw file leaf name of a slot, suitable for module manifest lookups and search. */
export function slotRawName(slot: SlotLike): string {
    return slotLeaf(slot);
}

/**
 * Best label already carried by the backend slot definition, falling back to
 * the raw file leaf. Module-declared labels are applied by
 * `slotDisplayNameForModule` / `slotLabelForModule`.
 */
export function slotDisplayName(slot: SlotLike): string {
    if (!slot) return '';
    if (typeof slot === 'string') return leafName(slot) || slot;
    return slot.label || slot.name || slot.inner || slotLeaf(slot) || slot.file || '';
}

/** Module-declared friendly label for a raw slot file, falling back to its leaf. */
export function slotLabelForModule(
    module: ModuleDef | null | undefined,
    rawFile: string | null | undefined,
): string {
    const leaf = leafName(rawFile);
    if (!leaf) return '';
    const labels = module?.slotLabels || {};
    if (Object.prototype.hasOwnProperty.call(labels, leaf)) return labels[leaf];
    const matched = Object.keys(labels).find(
        (candidate) => leafName(candidate).toLowerCase() === leaf.toLowerCase(),
    );
    return matched ? labels[matched] : leaf;
}

/** True when the module manifest marks this raw slot file as an autosave. */
export function slotIsAutosave(
    module: ModuleDef | null | undefined,
    rawFile: string | null | undefined,
): boolean {
    const leaf = leafName(rawFile).toLowerCase();
    if (!leaf) return false;
    return (module?.autosaveSlots || []).some(
        (candidate) => leafName(candidate).toLowerCase() === leaf,
    );
}

/**
 * Best UI name for a slot: a backend label when it is friendlier than the raw
 * file, otherwise the module manifest label, otherwise the raw leaf.
 */
export function slotDisplayNameForModule(
    module: ModuleDef | null | undefined,
    slot: SlotLike,
): string {
    if (!slot) return '';
    const raw = slotLeaf(slot);
    if (typeof slot !== 'string') {
        const label = (slot.label || '').trim();
        if (label && label !== raw) return label;
        const name = (slot.name || slot.inner || '').trim();
        if (name && name !== raw) return name;
    }
    return slotLabelForModule(module, raw) || slotDisplayName(slot) || raw;
}

/**
 * Friendly label for details/tooltips, keeping the raw file name visible when
 * the module or backend renamed the slot (for example autosave slots).
 */
export function slotDisplayWithRaw(
    module: ModuleDef | null | undefined,
    slot: SlotLike,
): string {
    const raw = slotRawName(slot);
    const label = slotDisplayNameForModule(module, slot) || raw;
    return label && raw && label !== raw ? `${label}（${raw}）` : (label || raw);
}

/** Normalized progress line; the backend is responsible for the wording. */
export function slotProgressText(progress?: string | null): string {
    return (progress || '').replace(/\s+/g, ' ').trim();
}

/** Short progress line for a decrypted backup, including GTA VI story percent when present. */
export function backupProgressSummary(slots?: {progress?: string}[] | null): string {
    const seen = new Set<string>();
    const lines: string[] = [];
    for (const slot of slots || []) {
        const text = slotProgressText(slot.progress);
        if (!text || seen.has(text)) continue;
        seen.add(text);
        lines.push(text);
    }
    if (lines.length === 0) return '';
    if (lines.length <= 3) return lines.join('、');
    return `${lines.slice(0, 3).join('、')}${uiText(" 等 ")}${lines.length}${uiText(" 个进度")}`;
}

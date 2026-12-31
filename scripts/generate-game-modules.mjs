#!/usr/bin/env node
/**
 * Generate the frontend game-module catalog from module manifests.
 *
 * Source of truth: desktop-wails/modules/<id>/module.json (+ its assets).
 * Output:
 *   desktop-wails/frontend/src/game-modules/generated/modules.ts
 *   desktop-wails/frontend/src/game-modules/generated/assets/<id>-cover.<ext>
 *   desktop-wails/frontend/src/game-modules/generated/assets/<id>-icon.<ext>
 *   desktop-wails/frontend/src/game-modules/generated/assets/<id>-hero.<ext>
 *
 * The script only compiles manifests and copies assets; it never compiles Go
 * code and never reads Go source. Run it through `npm run generate:modules`
 * (also wired to `predev` / `prebuild` in the frontend package).
 */
import {
    copyFileSync,
    existsSync,
    mkdirSync,
    readFileSync,
    readdirSync,
    realpathSync,
    rmSync,
    statSync,
    writeFileSync,
} from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(SCRIPT_DIR, '..');
const MODULES_DIR = path.join(REPO_ROOT, 'desktop-wails', 'modules');
const FRONTEND_DIR = path.join(REPO_ROOT, 'desktop-wails', 'frontend');
const GENERATED_DIR = path.join(FRONTEND_DIR, 'src', 'game-modules', 'generated');
const GENERATED_ASSETS_DIR = path.join(GENERATED_DIR, 'assets');
const OUTPUT_FILE = path.join(GENERATED_DIR, 'modules.ts');

const DEFAULT_MODULE_DOCS = 'docs/game-modules/README.zh-CN.md';
const MODULE_ID_PATTERN = /^[a-z0-9][a-z0-9._-]{1,47}$/;
const PLATFORM_IDS = new Set(['ps5', 'xbox', 'pc']);
const ART_MODES = new Set(['photo', 'logo']);
const ASSET_EXTENSIONS = new Set(['.png', '.jpg', '.jpeg', '.webp', '.avif', '.gif', '.svg', '.ico']);

class GeneratorError extends Error {}

function fail(message) {
    throw new GeneratorError(message);
}

function compareStrings(left, right) {
    return left < right ? -1 : left > right ? 1 : 0;
}

function localize(value, field, context) {
    if (value === undefined || value === null) return '';
    if (typeof value === 'string') return value.trim();
    if (typeof value === 'object' && !Array.isArray(value)) {
        for (const key of ['zh', 'en']) {
            if (value[key] === undefined || value[key] === null) continue;
            if (typeof value[key] !== 'string') {
                fail(`${context}: ${field}.${key} must be a string`);
            }
            const text = value[key].trim();
            if (text) return text;
        }
        const known = Object.keys(value).filter((key) => key !== 'zh' && key !== 'en');
        if (known.length > 0) {
            fail(`${context}: ${field} only supports "zh" and "en" (found ${known.join(', ')})`);
        }
        return '';
    }
    fail(`${context}: ${field} must be a string or a {zh, en} object`);
}

function requiredLocalized(value, field, context) {
    const text = localize(value, field, context);
    if (!text) fail(`${context}: ${field} is required`);
    return text;
}

function optionalLocalized(value, field, context) {
    return localize(value, field, context);
}

function stringArray(value, field, context) {
    if (value === undefined || value === null) return [];
    if (!Array.isArray(value)) fail(`${context}: ${field} must be an array of strings`);
    const result = [];
    for (const [index, item] of value.entries()) {
        if (typeof item !== 'string' || !item.trim()) {
            fail(`${context}: ${field}[${index}] must be a non-empty string`);
        }
        result.push(item.trim());
    }
    return result;
}

function slotLabelMap(value, context) {
    if (value === undefined || value === null) return undefined;
    if (typeof value !== 'object' || Array.isArray(value)) {
        fail(`${context}: slotLabels must be an object mapping raw slot files to labels`);
    }
    const entries = [];
    const seen = new Set();
    for (const [rawFile, labelValue] of Object.entries(value)) {
        if (!rawFile.trim()) fail(`${context}: slotLabels contains an empty key`);
        const key = rawFile.trim().toLowerCase();
        if (seen.has(key)) fail(`${context}: slotLabels contains duplicate key "${rawFile}"`);
        seen.add(key);
        const label = localize(labelValue, `slotLabels[${JSON.stringify(rawFile)}]`, context);
        if (!label) fail(`${context}: slotLabels[${JSON.stringify(rawFile)}] must not be empty`);
        entries.push([rawFile, label]);
    }
    entries.sort(([left], [right]) => compareStrings(left, right));
    return entries.length > 0 ? Object.fromEntries(entries) : undefined;
}

function validateModule(moduleDir, raw) {
    const dirName = path.basename(moduleDir);
    const context = `modules/${dirName}`;
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
        fail(`${context}: module.json must contain a JSON object`);
    }
    if (raw.schemaVersion !== 1) {
        fail(`${context}: schemaVersion must be 1 (found ${JSON.stringify(raw.schemaVersion)})`);
    }
    if (raw.default !== undefined && typeof raw.default !== 'boolean') {
        fail(`${context}: default must be a boolean`);
    }
    if (typeof raw.id !== 'string' || !MODULE_ID_PATTERN.test(raw.id)) {
        fail(`${context}: id must match ${MODULE_ID_PATTERN} (found ${JSON.stringify(raw.id)})`);
    }
    const id = raw.id;
    if (id !== dirName) {
        console.warn(`generate-game-modules: warning: ${context}: manifest id "${id}" differs from directory name`);
    }
    const name = requiredLocalized(raw.name, 'name', context);
    const shortName = optionalLocalized(raw.shortName, 'shortName', context) || name;
    const subtitle = optionalLocalized(raw.subtitle, 'subtitle', context);
    const description = optionalLocalized(raw.description, 'description', context);

    if (!Array.isArray(raw.platforms) || raw.platforms.length === 0) {
        fail(`${context}: platforms must be a non-empty array`);
    }
    const platforms = [];
    for (const [index, platform] of raw.platforms.entries()) {
        if (typeof platform !== 'string' || !PLATFORM_IDS.has(platform)) {
            fail(`${context}: platforms[${index}] must be one of ps5, xbox, pc`);
        }
        if (platforms.includes(platform)) {
            fail(`${context}: platforms contains duplicate value "${platform}"`);
        }
        platforms.push(platform);
    }

    if (typeof raw.version !== 'string' || !raw.version.trim()) {
        fail(`${context}: version is required`);
    }
    const version = raw.version.trim();

    if (raw.apiVersion !== undefined && raw.apiVersion !== 1) {
        fail(`${context}: apiVersion must be 1 (found ${JSON.stringify(raw.apiVersion)})`);
    }
    if (raw.entry !== undefined) {
        if (!raw.entry || typeof raw.entry !== 'object' || Array.isArray(raw.entry)) {
            fail(`${context}: entry must be an object`);
        }
        if (raw.entry.type !== 'go') {
            fail(`${context}: entry.type must be "go" (found ${JSON.stringify(raw.entry.type)})`);
        }
    }
    if (raw.capabilities !== undefined) stringArray(raw.capabilities, 'capabilities', context);

    const titleIds = stringArray(raw.titleIds, 'titleIds', context);
    const saveExtensions = stringArray(raw.saveExtensions, 'saveExtensions', context)
        .map((extension) => extension.replace(/^\./, '').toLowerCase())
        .filter(Boolean);

    let categoryCount = 0;
    if (raw.categoryCount !== undefined) {
        if (!Number.isInteger(raw.categoryCount) || raw.categoryCount < 0) {
            fail(`${context}: categoryCount must be a non-negative integer`);
        }
        categoryCount = raw.categoryCount;
    }

    let docs = DEFAULT_MODULE_DOCS;
    if (raw.docs !== undefined) {
        if (typeof raw.docs !== 'string' || !raw.docs.trim()) {
            fail(`${context}: docs must be a non-empty string when present`);
        }
        docs = raw.docs.trim();
    }

    let artMode;
    if (raw.artMode !== undefined) {
        if (typeof raw.artMode !== 'string' || !ART_MODES.has(raw.artMode)) {
            fail(`${context}: artMode must be "photo" or "logo"`);
        }
        artMode = raw.artMode;
    }

    let slotPattern;
    if (raw.slotPattern !== undefined) {
        if (typeof raw.slotPattern !== 'string' || !raw.slotPattern.trim()) {
            fail(`${context}: slotPattern must be a non-empty string when present`);
        }
        slotPattern = raw.slotPattern.trim();
        try {
            new RegExp(slotPattern);
        } catch (cause) {
            fail(`${context}: slotPattern is not a valid regular expression (${cause.message})`);
        }
    }

    const slotLabels = slotLabelMap(raw.slotLabels, context);
    const autosaveSlots = stringArray(raw.autosaveSlots, 'autosaveSlots', context);

    if (!raw.assets || typeof raw.assets !== 'object' || Array.isArray(raw.assets)) {
        fail(`${context}: assets.cover is required`);
    }
    if (typeof raw.assets.cover !== 'string' || !raw.assets.cover.trim()) {
        fail(`${context}: assets.cover is required`);
    }
    for (const field of ['cover', 'icon', 'hero']) {
        if (raw.assets[field] !== undefined && (typeof raw.assets[field] !== 'string' || !raw.assets[field].trim())) {
            fail(`${context}: assets.${field} must be a non-empty relative path`);
        }
    }
    // Resolve every asset before anything is written so a bad manifest never
    // clears the previously generated asset set.
    const coverAsset = resolveModuleAsset(moduleDir, id, 'cover', raw.assets.cover.trim());
    const iconAsset = raw.assets.icon
        ? resolveModuleAsset(moduleDir, id, 'icon', raw.assets.icon.trim())
        : null;
    const heroAsset = raw.assets.hero
        ? resolveModuleAsset(moduleDir, id, 'hero', raw.assets.hero.trim())
        : null;

    return {
        id,
        name,
        shortName,
        subtitle,
        description,
        platforms,
        version,
        categoryCount,
        default: raw.default === true,
        docs,
        artMode,
        slotPattern,
        slotLabels,
        autosaveSlots,
        titleIds,
        saveExtensions,
        assets: {
            cover: coverAsset,
            icon: iconAsset,
            hero: heroAsset,
        },
    };
}

function resolveModuleAsset(moduleDir, moduleId, field, relativePath) {
    const context = `modules/${moduleId}`;
    const normalized = relativePath.trim().replace(/\\/g, '/');
    if (normalized.startsWith('/') || /^[A-Za-z]:/.test(normalized) || normalized.includes(':')) {
        fail(`${context}: assets.${field} must be a relative path inside the module directory`);
    }
    if (normalized.split('/').some((segment) => segment === '..')) {
        fail(`${context}: assets.${field} must stay inside the module directory (found "..")`);
    }
    const candidate = path.resolve(moduleDir, normalized);
    const relative = path.relative(moduleDir, candidate);
    if (!relative || relative.startsWith('..') || path.isAbsolute(relative)) {
        fail(`${context}: assets.${field} must stay inside the module directory`);
    }
    if (!existsSync(candidate)) {
        fail(`${context}: assets.${field} not found at "${relativePath}"`);
    }
    let realModuleDir;
    let realCandidate;
    try {
        realModuleDir = realpathSync(moduleDir);
        realCandidate = realpathSync(candidate);
    } catch (cause) {
        fail(`${context}: cannot resolve assets.${field} "${relativePath}" (${cause.message})`);
    }
    const realRelative = path.relative(realModuleDir, realCandidate);
    if (!realRelative || realRelative.startsWith('..') || path.isAbsolute(realRelative)) {
        fail(`${context}: assets.${field} must stay inside the module directory`);
    }
    let stat;
    try {
        stat = statSync(realCandidate);
    } catch (cause) {
        fail(`${context}: cannot read assets.${field} "${relativePath}" (${cause.message})`);
    }
    if (!stat.isFile()) {
        fail(`${context}: assets.${field} must be a file ("${relativePath}")`);
    }
    const extension = path.extname(realCandidate).toLowerCase();
    if (!ASSET_EXTENSIONS.has(extension)) {
        fail(`${context}: assets.${field} has unsupported extension "${extension || '(none)'}"`);
    }
    return {source: realCandidate, extension, relativePath};
}

function moduleIdentifierBase(id, usedBases) {
    const parts = id.split(/[^A-Za-z0-9]+/).filter(Boolean);
    let base = parts
        .map((part, index) => (index === 0 ? part : part[0].toUpperCase() + part.slice(1)))
        .join('');
    if (!base) base = 'module';
    if (/^[0-9]/.test(base)) base = `m${base}`;
    let candidate = base;
    let suffix = 2;
    while (usedBases.has(candidate)) {
        candidate = `${base}${suffix}`;
        suffix += 1;
    }
    usedBases.add(candidate);
    return candidate;
}

function quote(value) {
    let out = "'";
    for (const char of value) {
        switch (char) {
            case '\\':
                out += '\\\\';
                break;
            case "'":
                out += "\\'";
                break;
            case '\n':
                out += '\\n';
                break;
            case '\r':
                out += '\\r';
                break;
            case '\t':
                out += '\\t';
                break;
            case '\u2028':
                out += '\\u2028';
                break;
            case '\u2029':
                out += '\\u2029';
                break;
            default:
                if (char < ' ') {
                    out += `\\u${char.codePointAt(0).toString(16).padStart(4, '0')}`;
                    break;
                }
                out += char;
        }
    }
    return `${out}'`;
}

function propertyKey(key) {
    return /^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key) ? key : quote(key);
}

function renderModule(module, imports) {
    const lines = [];
    const push = (line) => lines.push(`        ${line}`);
    push(`id: ${quote(module.id)},`);
    push(`name: ${quote(module.name)},`);
    push(`shortName: ${quote(module.shortName)},`);
    push(`subtitle: ${quote(module.subtitle)},`);
    push(`description: ${quote(module.description)},`);
    push(`platforms: [${module.platforms.map(quote).join(', ')}],`);
    push(`cover: ${imports.cover},`);
    push(`hero: ${imports.hero},`);
    push(`icon: ${imports.icon},`);
    if (module.artMode) push(`artMode: ${quote(module.artMode)},`);
    push(`categoryCount: ${module.categoryCount},`);
    push(`moduleDocs: ${quote(module.docs)},`);
    if (module.default) push('default: true,');
    push(`version: ${quote(module.version)},`);
    if (module.titleIds.length > 0) {
        push(`titleIds: [${module.titleIds.map(quote).join(', ')}],`);
    }
    if (module.saveExtensions.length > 0) {
        push(`saveExtensions: [${module.saveExtensions.map(quote).join(', ')}],`);
    }
    if (module.slotPattern) push(`slotPattern: ${quote(module.slotPattern)},`);
    if (module.slotLabels) {
        push('slotLabels: {');
        for (const [rawFile, label] of Object.entries(module.slotLabels)) {
            lines.push(`            ${propertyKey(rawFile)}: ${quote(label)},`);
        }
        push('},');
    }
    if (module.autosaveSlots.length > 0) {
        push(`autosaveSlots: [${module.autosaveSlots.map(quote).join(', ')}],`);
    }
    return `    {\n${lines.join('\n')}\n    },`;
}

function scanModules() {
    if (!existsSync(MODULES_DIR)) {
        fail(`modules directory not found: ${MODULES_DIR}`);
    }
    const manifests = [];
    for (const entry of readdirSync(MODULES_DIR, {withFileTypes: true})) {
        if (!entry.isDirectory()) continue;
        if (entry.name.startsWith('_') || entry.name.startsWith('.')) continue;
        const moduleDir = path.join(MODULES_DIR, entry.name);
        const manifestPath = path.join(moduleDir, 'module.json');
        if (!existsSync(manifestPath)) continue;
        let raw;
        try {
            raw = JSON.parse(readFileSync(manifestPath, 'utf8').replace(/^\uFEFF/, ''));
        } catch (cause) {
            fail(`modules/${entry.name}/module.json: invalid JSON (${cause.message})`);
        }
        const module = validateModule(moduleDir, raw);
        manifests.push({moduleDir, module});
    }
    manifests.sort((left, right) => {
        if (left.module.default !== right.module.default) {
            return left.module.default ? -1 : 1;
        }
        return compareStrings(left.module.id, right.module.id);
    });
    const seenIds = new Map();
    for (const entry of manifests) {
        if (seenIds.has(entry.module.id)) {
            fail(`duplicate module id "${entry.module.id}" in modules/${path.basename(seenIds.get(entry.module.id))} and modules/${path.basename(entry.moduleDir)}`);
        }
        seenIds.set(entry.module.id, entry.moduleDir);
    }
    return manifests;
}

function buildCatalog(manifests) {
    // Refresh generated assets so removed/renamed module assets never linger.
    rmSync(GENERATED_ASSETS_DIR, {recursive: true, force: true});
    mkdirSync(GENERATED_ASSETS_DIR, {recursive: true});

    const usedBases = new Set();
    const importLines = [];
    const copiedAssets = [];
    const moduleBlocks = [];
    const summary = [];

    for (const {module} of manifests) {
        const base = moduleIdentifierBase(module.id, usedBases);
        const coverAsset = module.assets.cover;
        const coverFile = `${module.id}-cover${coverAsset.extension}`;
        copyFileSync(coverAsset.source, path.join(GENERATED_ASSETS_DIR, coverFile));
        copiedAssets.push(coverFile);
        const coverName = `${base}Cover`;
        importLines.push(`import ${coverName} from ${quote(`./assets/${coverFile}`)};`);

        const icon = {name: coverName};
        if (module.assets.icon) {
            const iconAsset = module.assets.icon;
            const iconFile = `${module.id}-icon${iconAsset.extension}`;
            copyFileSync(iconAsset.source, path.join(GENERATED_ASSETS_DIR, iconFile));
            copiedAssets.push(iconFile);
            icon.name = `${base}Icon`;
            importLines.push(`import ${icon.name} from ${quote(`./assets/${iconFile}`)};`);
        }

        const hero = {name: coverName};
        if (module.assets.hero) {
            const heroAsset = module.assets.hero;
            const heroFile = `${module.id}-hero${heroAsset.extension}`;
            copyFileSync(heroAsset.source, path.join(GENERATED_ASSETS_DIR, heroFile));
            copiedAssets.push(heroFile);
            hero.name = `${base}Hero`;
            importLines.push(`import ${hero.name} from ${quote(`./assets/${heroFile}`)};`);
        }

        moduleBlocks.push(renderModule(module, {cover: coverName, icon: icon.name, hero: hero.name}));
        summary.push(`${module.id} (${module.name})`);
    }

    const header = [
        '// Code generated by scripts/generate-game-modules.mjs. DO NOT EDIT BY HAND.',
        '// Edit desktop-wails/modules/<id>/module.json (and its assets) instead, then run',
        '// `npm run generate:modules` (also run automatically by `npm run dev` / `npm run build`).',
        '// The cover/icon/hero files under ./assets are copied by the same script.',
        '',
        "import type {ModuleDef} from '../types';",
    ];
    if (importLines.length > 0) {
        header.push('', ...importLines);
    }
    const body = [
        '',
        'export const GENERATED_GAME_MODULES: ModuleDef[] = [',
        ...moduleBlocks,
        '];',
        '',
    ];
    const source = `${header.join('\n')}\n${body.join('\n')}`;
    writeFileSync(OUTPUT_FILE, source, 'utf8');
    return {summary, copiedAssets};
}

function main() {
    const manifests = scanModules();
    mkdirSync(GENERATED_DIR, {recursive: true});
    const {summary, copiedAssets} = buildCatalog(manifests);
    const relativeOutput = path.relative(REPO_ROOT, OUTPUT_FILE).replace(/\\/g, '/');
    const relativeAssets = path.relative(REPO_ROOT, GENERATED_ASSETS_DIR).replace(/\\/g, '/');
    console.log(`generate-game-modules: ${manifests.length} module(s) -> ${relativeOutput}`);
    console.log(`generate-game-modules: modules: ${summary.join(', ')}`);
    console.log(`generate-game-modules: ${copiedAssets.length} asset(s) -> ${relativeAssets} (${copiedAssets.join(', ')})`);
}

try {
    main();
} catch (cause) {
    if (cause instanceof GeneratorError) {
        console.error(`generate-game-modules: ${cause.message}`);
    } else {
        console.error(cause);
    }
    process.exitCode = 1;
}

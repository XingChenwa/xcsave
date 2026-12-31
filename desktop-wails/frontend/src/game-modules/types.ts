export type PlatformId = string;

export type PlatformDef = {
    id: PlatformId;
    label: string;
    shortLabel: string;
    description: string;
};

export type ModuleDef = {
    authors?: {name:string;url?:string}[];
    language?: string;
    id: string;
    name: string;
    /** Compact game label used in tags, pills and editor chrome. */
    shortName: string;
    subtitle: string;
    description: string;
    platforms: PlatformId[];
    cover: string;
    hero: string;
    /** Square module icon; generated covers for modules without their own icon. */
    icon?: string;
    artMode?: 'photo' | 'logo';
    categoryCount: number;
    /** Module README from manifest `docs`; falls back to the generic module guide. */
    moduleDocs: string;
    /** True for the module selected by default before a save is opened. */
    default?: boolean;
    version?: string;
    /** Platform game IDs (e.g. PS5 PPSA/CUSA) used to match saves and devices. */
    titleIds?: string[];
    /** File extensions (without dots) the module can open. */
    saveExtensions?: string[];
    /** Regex matching raw save-slot file names inside a save/import pack. */
    slotPattern?: string;
    /** Friendly labels for raw slot files, keyed by the raw file name. */
    slotLabels?: Record<string, string>;
    /** Raw slot file names the module declares as autosaves. */
    autosaveSlots?: string[];
};

export type LibraryPlatformFilter = 'all' | PlatformId;

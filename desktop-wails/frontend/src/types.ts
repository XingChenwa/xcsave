/* View-model types shared by the UI and the Wails service. */

export type LANAccessStatus = {
    platform: string;
    supported: boolean;
    state: 'idle' | 'requesting' | 'requested' | 'configured' | 'active' | 'error';
    temporary: boolean;
    interfaces: {name: string; address: string}[];
};

export type L10n = string | { zh?: string; en?: string } | null | undefined;

export type Choice = { value: unknown; label?: L10n };

export type FieldDef = {
    key: string;
    label?: L10n;
    value?: unknown;
    type?: string;
    min?: number;
    max?: number;
    choices?: Choice[];
};

export type ActionDef = {
    action?: string;
    go?: string;
    label?: L10n;
    body?: Record<string, any>;
    fields?: FieldDef[];
    experimental?: boolean;
    destructive?: boolean;
    submitDefaults?: boolean;
};

export type ConditionMetric = {
    key?: string;
    character?: string;
    value?: unknown;
    min?: unknown;
    max?: unknown;
};

export type RowDef = {
    title?: L10n;
    subtitle?: L10n;
    actions?: ActionDef[];
    category?: string;
    conditionMetric?: ConditionMetric;
    // NPC look metadata for the face avatar (see xcengine/npc.go).
    npcLook?: { id?: string; name?: string; who?: string; faceHash?: string };
    // Player character metadata for the protagonist avatar (see xcengine/view_world.go).
    playerModel?: { character?: string };
    // A visual item (vehicle / weapon) rendered by the legacy sidecar's _visualItem.
    visual?: { kind?: string; item?: any; image?: any; detail?: boolean };
};

export type CategoryDef = { value: string; label?: L10n };

export type ViewDef = {
    rows?: RowDef[];
    tools?: ActionDef[];
    total?: number;
    offset?: number;
    limit?: number;
    search?: boolean;
    categories?: CategoryDef[];
    progress?: string;
    note?: L10n;
    sfo?: unknown[];
};

export type SlotDef = {
    file: string;
    inner?: string;
    name?: string;
    label?: string;
    progress?: string;
    saveTitle?: string;
    size?: number;
    modified?: boolean;
};

export type SectionDef = { id: string; zh: string; en: string; icon: string };
export type GroupDef = { id: string; zh: string; en: string; sections: string[] };

export type OpenResult = {
    path: string;
    name: string;
    format?: string;
    slots: SlotDef[];
    groups: GroupDef[];
    sections: SectionDef[];
    pendingSections: SectionDef[];
};

export type AppMeta = {
    product: string;
    channel: string;
    version: string;
    build: string;
    artifactName: string;
};


export type AccountUser = {
    id: string;
    name: string;
    email: string;
    avatar?: string;
};

export type AccountStatus = {
    signedIn: boolean;
    user?: AccountUser | null;
    permissions: string[];
    error?: string;
    waiting: boolean;
};

export type AccountEmailChallenge = {challengeId: string; expiresAt: number; retryAfter: number};
export type MobileDocument = {id: string; name: string; size: number; createdAt: number};

export type AccountLoginStart = {
    browserOpened?:boolean;
    browserUrl: string;
    completeUrl?: string;
    loginId: string;
    interval: number;
    expiresAt: number;
};

export type AccountLoginPoll = {
    status: 'pending' | 'complete' | 'error' | string;
    message?: string;
    account: AccountStatus;
};

export type ServiceNodeID = 'auto' | 'official' | 'edgeone';
export type ServiceNodeOption = {
    id: ServiceNodeID;
    baseUrl: string;
    fallbackUrl?: string;
};
export type ServiceNodeProbe = {
    id: string;
    available: boolean;
    latencyMs: number;
    endpoint?: string;
    ip?: string;
    ips?: string[];
    viaFallback?: boolean;
    error?: string;
    statusCode?: number;
};
export type ServiceNodeReport = {
    nodes: ServiceNodeProbe[];
    selected: string;
    fastest: string;
    probedAt: number;
};

export type PS5Console = {
    remembered?: boolean;
    online?: boolean;
    host: string;
    name: string;
    type: string;
    hostId: string;
    firmware: string;
    version: string;
    requestPort?: string;
    network?: string;
    address?: string;
};

export type GarlicStatus = {
    provider?: string;
    signedIn: boolean;
    username: string;
    error?: string;
    waiting: boolean;
    remembered?: boolean;
    expiresAt?: number;
};

export type GarlicAuthStart = {
 browserOpened?: boolean;
    verificationUrl: string;
    userCode: string;
    interval: number;
    expiresAt: number;
};

export type GarlicAuthPoll = {
    status: string;
    message?: string;
    interval: number;
    account: GarlicStatus;
};

export type PS5PairingStatus = {
    sourceName?: string;
    state: string;
    message?: string;
    error?: string;
    host?: string;
    hostId?: string;
    name?: string;
    firmware?: string;
    version?: string;
    prefixSaved: boolean;
    pairedAt?: number;
};

export type PS5TransferUser = {
    id: string;
    name: string;
    saveCount: number;
};

export type PS5TransferSave = {
    id: number;
    path: string;
    titleId: string;
    titleName?: string;
    owner: string;
    size: number;
};

export type PS5TransferOtherTitle = {
    titleId: string;
    name: string;
    region?: string;
    platform?: string;
    saveCount: number;
};

export type PS5TransferTitle = {
    titleId: string;
    name?: string;
    moduleId?: string;
    moduleName?: string;
    saveCount: number;
    imageCount: number;
};

export type PS5DecryptScope = 'all' | 'game' | 'slot';
export type PS5DecryptChoice = {id: string; name: string; size: number};

export type PS5TransferStatus = {
    decryptScope?: PS5DecryptScope;
    decryptTitleId?: string;
    decryptChoices?: PS5DecryptChoice[];
    decryptSlot?: string;
    totalImages?: number;
    state: string;
    message?: string;
    error?: string;
    host?: string;
    hostId?: string;
    name?: string;
    firmware?: string;
    version?: string;
    moduleId?: string;
    moduleName?: string;
    raw?: boolean;
    workspacePath?: string;
    detectedTitles?: PS5TransferTitle[];
    users: PS5TransferUser[];
    saves: PS5TransferSave[];
    otherTitles: PS5TransferOtherTitle[];
    metadataSaved: boolean;
    operation?: string;
    owner?: string;
    ownerName?: string;
    downloadEntries: number;
    downloadEntriesDone: number;
    downloadBytes: number;
    downloadComplete: boolean;
    localSavePath?: string;
    decryptPhase?: string;
    decryptFiles: number;
    decryptFilesDone: number;
    decryptBytes: number;
    decryptTotalBytes: number;
    decryptResultBytes: number;
    decryptResultTotalBytes: number;
};

export type PS5UploadPreviewItem = {
    id: number;
    titleId: string;
    titleName?: string;
    fileCount: number;
    size: number;
};

export type PS5UploadPreviewImage = {
    index: number;
    prefix: string;
    name: string;
    remotePath: string;
    size: number;
    changedSlots?: string[];
};

export type PS5UploadPreview = {
    provider?:string;
    packPath: string;
    downloadDir: string;
    backupPath: string;
    host: string;
    hostId: string;
    firmware: string;
    name?: string;
    owner: string;
    ownerName?: string;
    /** Module that owns this import pack; used to resolve slot labels. */
    moduleId?: string;
    entries: PS5UploadPreviewItem[];
    changedImages: PS5UploadPreviewImage[];
    changedSlots: string[];
    totalImages: number;
    totalFiles: number;
    totalBytes: number;
    backupVerified: boolean;
    directImport?: boolean;
    confirmationToken: string;
};

export type PS5UploadStatus = {
    changedSaveNames?: string[];
    moduleId?: string;
    changedSlots?: string[];
    startedAt?: number;
    phaseStartedAt?: number;
    verifyRoundTrip?: boolean;
    state: string;
    message?: string;
    error?: string;
    operation?: string;
    host?: string;
    hostId?: string;
    name?: string;
    firmware?: string;
    owner?: string;
    ownerName?: string;
    changedImages: number;
    totalImages: number;
    encryptionDone: number;
    encryptionTotal: number;
    encryptionPhase?: string;
    encryptionFile?: string;
    encryptionUploadedBytes: number;
    encryptionUploadTotalBytes: number;
    encryptionDownloadedBytes: number;
    encryptionDownloadTotalBytes: number;
    filesDone: number;
    filesTotal: number;
    bytesDone: number;
    bytesTotal: number;
    file?: string;
    backupPath?: string;
    localSavePath?: string;
};

export type PS5BackupSlot = {
    name: string;
    label: string;
    image: string;
    progress?: string;
    size: number;
};

export type LibraryImage = {selected?: boolean; id: string; name: string; titleId: string; size: number};

export type PS5Backup = {
    localOnly?: boolean;
    decryptImages?: LibraryImage[];
    decryptSlot?: string;
    id: string;
    downloadDir: string;
    backupRoot: string;
    platform: string;
    gameId: string;
    owner: string;
    ownerName: string;
    titleId: string;
    titleName: string;
    createdAt: number;
    timestamp: string;
    host: string;
    hostId: string;
    hostName: string;
    firmware: string;
    images: number;
    slotCount: number;
    slots: PS5BackupSlot[];
    size: number;
    importedPath: string;
    hasImported: boolean;
    hasRawBackup: boolean;
    raw?: boolean;
    workspacePath?: string;
    hasWorkspace?: boolean;
};

export type RawWorkspaceImage = {
    index: number;
    prefix: string;
    leaf: string;
    entryId: number;
    titleId: string;
    title?: string;
    moduleId?: string;
    moduleName?: string;
    account?: string;
};

export type RawWorkspaceTitle = {
    titleId: string;
    name?: string;
    moduleId?: string;
    moduleName?: string;
    saveCount: number;
    imageCount: number;
};

export type RawWorkspaceManifest = {
    localOnly?: boolean;
    decryptScope?: string;
    schema: number;
    id: string;
    createdAt: number;
    host: string;
    hostId: string;
    hostName?: string;
    firmware: string;
    owner: string;
    ownerName?: string;
    downloadDir: string;
    workspaceDir: string;
    packPath: string;
    images: RawWorkspaceImage[];
    titles: RawWorkspaceTitle[];
};

export type RawWorkspaceSummary = {
    localOnly?: boolean;
    id: string;
    downloadDir: string;
    workspaceDir: string;
    packPath: string;
    titles: RawWorkspaceTitle[];
    images: number;
    owner: string;
    ownerName?: string;
    createdAt: number;
    moduleIds: string[];
};

export type HostBridgeInfo = {
    running: boolean;
    url?: string;
    token?: string;
    bridgeFile?: string;
    version: number;
};

export type ModuleFeatures = {
    capabilities?: string[];
    workspaceMode?: 'required' | 'optional' | 'none';
    gameNames?: Record<string, string>;
    titleIds?: string[];
};
export type ExternalModuleInfo = ModuleFeatures & {
    bundled?: boolean;
    pcEditorTitle?: string;
    pinned?:boolean; disabled?:boolean;
    heroDataUrl?: string;
    authors?: ModuleAuthor[];
    language?: string;
    homepage?: string;
    kind: 'builtin' | 'external';
    compatible: boolean;
    categoryCount: number;
    saveExtensions: string[];
    id: string;
    version: string;
    name: string;
    shortName: string;
    subtitle?: string;
    description?: string;
    platforms: string[];
    titleIds?: string[];
    ui?: string;
    permissions?: string[];
    moduleDocs?: string;
    coverDataUrl?: string;
    iconDataUrl?: string;
    url?: string;
    status: string;
    running: boolean;
    error?: string;
    logTail?: string;
    workspaceId?: string;
};

export type ModuleAuthor = {name: string; url?: string};
export type ModulePublisher = {
    id: string; name: string; avatar?: string; bio: string; accent: string;
    followers: number; following: number; followed: boolean; self: boolean; verified: boolean; shares: number; badges?:import('./components/ProfileBadges').ProfileBadge[];
};
export type ModuleRating = {average: number; count: number};
export type ModuleReview = {
    id: string; moduleId: string; author: ModulePublisher; rating: number; body: string; version: string;
    createdAt: number; updatedAt: number; self: boolean; hidden?: boolean; moderationNote?: string;
};
export type ModuleCommunity = {
    publisher?: ModulePublisher; rating: ModuleRating; reviews: ModuleReview[]; myReview?: ModuleReview;
    canReview: boolean; signedIn: boolean; nextCursor?: string;
    works: Array<{id: string; name: string; description: string; version: string; platforms: string[]}>;
};
export type DistributionRelease = {
    key: string; version: string; os: string; arch: string; downloadUrl: string;
    sha256: string; size: number; minHostVersion?: string; publishedAt: number;
    changelog?: string; artifactType?: 'installer' | 'portable';
};
export type AppLink = {id: number; moduleId: string; saveId: string};

export type StoreModule = ModuleFeatures & {
    pcEditorTitle?: string;
    publisher?: ModulePublisher; rating?: ModuleRating;
    category?:string; featured?:number; verified?:boolean;
    id: string; name: string; description: string; authors: ModuleAuthor[];
    language?: string; homepage?: string; coverUrl?: string; platforms: string[];
    release: DistributionRelease; installedVersion?: string; compatibilityError?: string;
    updateAvailable: boolean;
};
export type ModuleStoreSettings = {url: string; configured: boolean};
export type ModuleTransferStatus = {
    id: string; kind: 'module' | 'app' | ''; moduleId?: string; version: string;
    state: string; message?: string; error?: string; bytesDone: number; bytesTotal: number;
    path?: string; artifactType?: 'installer' | 'portable'; sha256?: string;
};
export type AppUpdate = {channel?:string; minimum?:string; required?:boolean; available: boolean; currentVersion: string; release?: DistributionRelease};

export type PS5StorageSettings = {
	legacyBackupRoots?: string[];
    diskFree?: number;
    diskTotal?: number;
    backupRoot: string;
    defaultBackupRoot: string;
    custom: boolean;
};

export type ToastState = {
    id: number;
    kind: 'ok' | 'error';
    text: string;
} | null;

export type DialogState = {
    action: ActionDef;
    title: string;
    subtitle?: string;
    values: Record<string, string>;
    error?: string;
    busy?: boolean;
} | null;

export type ThemeMode = 'system' | 'light' | 'dark';

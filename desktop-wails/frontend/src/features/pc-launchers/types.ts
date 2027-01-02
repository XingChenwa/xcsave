/** One selectable PC save launcher and its current local state. */
export type PCSaveLauncherInfo = {
    id: string;
    name: string;
    detail: string;
    detected: boolean;
    folder: string;
    defaultFolder: string;
    autoDetected: boolean;
    slots: number;
    running: boolean;
    writable: boolean;
    writeReason?: string;
    format: string;
    selected: boolean;
};

export type PCSaveLaunchersState = {
    launchers: PCSaveLauncherInfo[];
    selected: string;
    warnings: string[];
};

/** One source story slot compared against the target launcher. */
export type PCSaveSyncSlot = {
    slot: string;
    title: string;
    sourceTime: number;
    targetTime: number;
    sourceSize: number;
    targetSize: number;
    targetState: 'absent' | 'older' | 'newer' | 'same' | string;
    conflict: boolean;
    selected: boolean;
};

export type PCSaveSyncPreview = {
    source: string;
    target: string;
    sourceName: string;
    targetName: string;
    sourceFolder: string;
    targetFolder: string;
    slots: PCSaveSyncSlot[];
    backupDir: string;
    warnings: string[];
    running: boolean;
    runningReason?: string;
    error?: string;
};

export type PCSaveSyncEntry = {
    slot: string;
    version: number;
    targetTime: number;
};

export type PCSaveSyncResult = {
    source: string;
    target: string;
    targetFolder: string;
    backupDir: string;
    completed: PCSaveSyncEntry[];
    pending: string[];
    failed?: string;
    verified: boolean;
    storageCopied?: boolean;
};

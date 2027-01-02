import type {PCSaveRecord} from '../../../bindings/xcsavebeta/models';

export type VodkaOrigin = {launcher?: string; folder: string; provider: string; slot: string; version: number; digest: string; importDigest?: string; archiveDigest?: string};
export type VodkaSlot = {slot: string; provider: string; version: number; title: string; time: number; size: number; supported: boolean; why: string};
export type VodkaRecord = PCSaveRecord & {vodka?: VodkaOrigin};
export type VodkaLibraryState = {
    folder: string; saves: VodkaSlot[]; records: VodkaRecord[]; warnings: string[];
    running: boolean; writable: boolean; writeReason: string; keysReady: boolean; cancelled?: boolean; autoDetected?: boolean;
    launcher?: string; launcherName?: string; format?: string;
};
export type VodkaWritePreview = VodkaOrigin & {record: string; size: number; changed: boolean};
export type VodkaWriteResult = {version: number; backup: string; verified: boolean; digest: string};
export type VodkaVersionTemplate = {id: string; name: string; slot: string; version: number; size: number};
export type VodkaImportSelection = {sourceId: string; file: string; templateId: string; folder: string; provider: string; slot: string; expectedVersion?: number};
export type VodkaBatchEntry = VodkaWriteResult & {record: string; slot: string; unchanged?: boolean};
export type VodkaBatchResult = {total: number; completed: VodkaBatchEntry[]; failed?: string; pending: string[]; pendingSlots?: string[]};
export type VodkaOperationProgress = {id: string; kind: string; status: 'busy'|'done'|'error'|'cancel'; message: string; step: number; steps: number; startedAt: number; updatedAt: number};

import type {ClientLogSnapshot} from './features/desktop/ClientLogs';
import type {VodkaLibraryState, VodkaWritePreview, VodkaWriteResult, VodkaVersionTemplate, VodkaImportSelection, VodkaOperationProgress, VodkaBatchResult} from './features/vodka/types';
import type {PCSaveLaunchersState, PCSaveSyncPreview, PCSaveSyncResult} from './features/pc-launchers/types';
import {Desktop as DesktopService} from '../bindings/xcsavebeta';
import type {SaveSource} from '../bindings/xcsavebeta/models';
import {allowModuleStop} from './features/module-ui/sessionState';
import {cancelNativeCall} from './lib/nativeCancellation';
import type {ModuleUIPresentation, ModuleFormDocument, ModuleFormValue} from './features/module-ui/types';
import type {EditorPage,EditorQuery,EditorInvocation,EditorOptions,EditorState} from './features/module-ui/types';
import type {
    AccountLoginPoll,
    AccountLoginStart,
    AccountStatus,
    ServiceNodeOption,
    ServiceNodeReport,
    AppLink,
    AppMeta,
    ExternalModuleInfo,
    ModuleStoreSettings, StoreModule, ModuleTransferStatus, AppUpdate, ModuleCommunity,
    GarlicAuthStart,
    GarlicAuthPoll,
    GarlicStatus,
    OpenResult,
    PS5Backup,
    PS5Console,
    PS5PairingStatus,
    PS5StorageSettings,
    PS5TransferStatus,
    PS5DecryptScope,
    PS5UploadPreview,
    PS5UploadStatus,
    RawWorkspaceManifest,
    RawWorkspaceSummary,
    ViewDef,
    LANAccessStatus,
} from './types';


/**
 * Thin, typed seam in front of the generated Wails bindings. Keeping every
 * backend call here means UI components never talk to the bridge directly and
 * the generated bindings can be regenerated without touching the UI.
 */
export const backend = {
    async accountEmailCode(email: string, purpose: string) {
        return await DesktopService.AccountEmailCode(email, purpose) as import('./types').AccountEmailChallenge;
    },
    async accountPasswordLogin(email: string, password: string): Promise<AccountStatus> {
        return await DesktopService.AccountPasswordLogin(email, password) as AccountStatus;
    },
    async accountPasswordRegister(challenge: string, code: string, name: string, password: string, acceptedTerms: boolean): Promise<AccountStatus> {
        return await DesktopService.AccountPasswordRegister(challenge, code, name, password, acceptedTerms) as AccountStatus;
    },
    async accountPasswordReset(challenge: string, code: string, password: string): Promise<void> {
        await DesktopService.AccountPasswordReset(challenge, code, password);
    },
    async accountEmailVerify(challenge: string, code: string, purpose: string, name: string, acceptedTerms: boolean) {
        return await DesktopService.AccountEmailVerify(challenge, code, purpose, name, acceptedTerms) as AccountStatus;
    },
    async accountDelete(challenge: string, code: string) {
        return await DesktopService.AccountDelete(challenge, code) as AccountStatus;
    },
    async mobileDocuments() {return await DesktopService.MobileDocuments() as import('./types').MobileDocument[];},
    async importMobileDocument() {return await DesktopService.ImportMobileDocument() as import('./types').MobileDocument | null;},
    async exportMobileDocument(id: string) {return await DesktopService.ExportMobileDocument(id);},
    async exportMobilePS5Backup(id: string) {return await DesktopService.ExportMobilePS5Backup(id);},
    async removeMobileDocument(id: string) {await DesktopService.RemoveMobileDocument(id);},
    async vodkaOperationProgress(): Promise<VodkaOperationProgress> {return await DesktopService.VodkaOperationProgress() as unknown as VodkaOperationProgress;},
    async inspectVodkaPS5Source(path = ''): Promise<SaveSource> {return await DesktopService.InspectVodkaPS5Source(path) as unknown as SaveSource;},
    async inspectVodkaTemplate(path = ''): Promise<VodkaVersionTemplate> {return await DesktopService.InspectVodkaTemplate(path) as unknown as VodkaVersionTemplate;},
    async prepareVodkaImport(selection: VodkaImportSelection): Promise<string> {return await DesktopService.PrepareVodkaImport(selection) as string;},
    async prepareVodkaImports(source: string, folder: string, provider: string, files: string[]): Promise<string[]> {return await DesktopService.PrepareVodkaImports(source,folder,provider,files) as string[];},
    async previewVodkaSaves(ids: string[]): Promise<VodkaWritePreview[]> {return await DesktopService.PreviewVodkaSaves(ids) as unknown as VodkaWritePreview[];},
    async writeVodkaSaves(ids: string[]): Promise<VodkaBatchResult> {return await DesktopService.WriteVodkaSaves(ids) as unknown as VodkaBatchResult;},
    async exportVodkaCollection(ids: string[]): Promise<boolean> {return await DesktopService.ExportVodkaCollection(ids) as boolean;},
    async exportVodkaVersion(id: string): Promise<boolean> {return await DesktopService.ExportVodkaVersion(id) as boolean;},
    async vodkaSaveLibrary(): Promise<VodkaLibraryState> {return await DesktopService.VodkaSaveLibrary() as unknown as VodkaLibraryState;},
    async selectVodkaFolder(path: string): Promise<VodkaLibraryState> {return await DesktopService.SelectVodkaFolder(path) as unknown as VodkaLibraryState;},
    async prepareVodkaSave(folder: string, provider: string, slot: string, module: string): Promise<string> {return await DesktopService.PrepareVodkaSave(folder,provider,slot,module) as string;},
    async chooseVodkaASAV(module: string): Promise<string> {return await DesktopService.ChooseVodkaASAV(module) as string;},
    async previewVodkaSave(id: string): Promise<VodkaWritePreview> {return await DesktopService.PreviewVodkaSave(id) as unknown as VodkaWritePreview;},
    async writeVodkaSave(id: string): Promise<VodkaWriteResult> {return await DesktopService.WriteVodkaSave(id) as unknown as VodkaWriteResult;},
    openVodkaBackups: () => DesktopService.OpenVodkaBackups(),
    selectVodkaKeys: (path = '') => DesktopService.SelectVodkaKeys(path),
    async pcSaveLaunchers(): Promise<PCSaveLaunchersState> {return await DesktopService.PCSaveLaunchers() as unknown as PCSaveLaunchersState;},
    async selectPCSaveLauncher(id: string): Promise<PCSaveLaunchersState> {return await DesktopService.SelectPCSaveLauncher(id) as unknown as PCSaveLaunchersState;},
    async selectPCSaveLauncherFolder(id: string, path = ''): Promise<PCSaveLaunchersState> {return await DesktopService.SelectPCSaveLauncherFolder(id, path) as unknown as PCSaveLaunchersState;},
    async previewPCSaveSync(source: string, target: string): Promise<PCSaveSyncPreview> {return await DesktopService.PreviewPCSaveSync(source, target) as unknown as PCSaveSyncPreview;},
    async syncPCSaves(source: string, target: string, slots: string[]): Promise<PCSaveSyncResult> {return await DesktopService.SyncPCSaves(source, target, slots) as unknown as PCSaveSyncResult;},
    async lanAccessStatus(): Promise<LANAccessStatus> {return await DesktopService.LANAccessStatus() as unknown as LANAccessStatus;},
    async requestLANAccess(): Promise<LANAccessStatus> {return await DesktopService.RequestLANAccess() as unknown as LANAccessStatus;},
    async releaseLANAccess(): Promise<LANAccessStatus> {return await DesktopService.ReleaseLANAccess() as unknown as LANAccessStatus;},
    openLANSettings: DesktopService.OpenLANSettings,
    openLANFirewallSettings: DesktopService.OpenLANFirewallSettings,
    readThemeArchive: DesktopService.ReadThemeArchive,
    exportThemeArchive: DesktopService.ExportThemeArchive,
    themeStoreCatalog: DesktopService.ThemeStoreCatalog,
    themeStoreCover: DesktopService.ThemeStoreCover,
    themeStorePackage: DesktopService.ThemeStorePackage,
    pcSaveLibrary: DesktopService.PCSaveLibrary,
    searchPCSaves: DesktopService.SearchPCSaves,
    selectPCSaveFolder: DesktopService.SelectPCSaveFolder,
    preparePCASAV: DesktopService.PreparePCASAV,
    exportPCASAV: DesktopService.ExportPCASAV,
    backupPCSave: DesktopService.BackupPCSave,
    exportPCSave: DesktopService.ExportPCSave,
    openPCSaveFolder: DesktopService.OpenPCSaveFolder,
    previewPCSave: DesktopService.PreviewPCSave,
    previewPCShare: DesktopService.PreviewPCShare,
    preparePCShareModule: DesktopService.PreparePCShareModule,
    applyPCSave: DesktopService.ApplyPCSave,
    preparePCModule: DesktopService.PreparePCModule,
    agreementAccepted: DesktopService.AgreementAccepted,
    acceptAgreement: DesktopService.AcceptAgreement,
    async pendingAppLink(): Promise<AppLink> {return await DesktopService.PendingAppLink() as unknown as AppLink;},
    installExitBlocker: DesktopService.InstallExitBlocker,
    async acknowledgeAppLink(id: number): Promise<void> {await DesktopService.AcknowledgeAppLink(id);},
	async moduleEditorPage(id:string,session:string,q:EditorQuery):Promise<EditorPage> {return await DesktopService.ModuleEditorPage(id,session,q) as unknown as EditorPage;},
	async moduleEditorOptions(id:string,session:string,instruction:EditorInvocation):Promise<EditorOptions> {return await DesktopService.ModuleEditorOptions(id,session,instruction) as unknown as EditorOptions;},
	async moduleEditorAction(id:string,session:string,instruction:EditorInvocation):Promise<EditorState> {return await DesktopService.ModuleEditorAction(id,session,instruction) as unknown as EditorState;},
	async moduleEditorHistory(id:string,session:string,revision:string,operation:string):Promise<EditorState> {return await DesktopService.ModuleEditorHistory(id,session,revision,operation) as unknown as EditorState;},
	async saveModuleEditor(id:string,session:string,revision:string):Promise<EditorState> {return await DesktopService.SaveModuleEditor(id,session,revision) as unknown as EditorState;},
	pickModuleEditorPath: DesktopService.PickModuleEditorPath,
	prepareModuleEditorReturn: DesktopService.PrepareModuleEditorReturn,
    async ps5ReplacementIdentity(workspaceID: string) {
        return DesktopService.PS5ReplacementIdentity(workspaceID);
    },
    async setPS5ReplacementAccount(workspaceID: string, account: string) {
        return DesktopService.SetPS5ReplacementAccount(workspaceID, account);
    },
    libraryProgress: DesktopService.LibraryProgress,
    async clientLogs(since = 0): Promise<ClientLogSnapshot | null> {return await DesktopService.ClientLogs(since) as ClientLogSnapshot | null;},
    setSaveLogs: DesktopService.SetSaveLogs,
    clearClientLogs: DesktopService.ClearClientLogs,
    exportFilteredClientLogs: DesktopService.ExportFilteredClientLogs,
    exportClientLogs: DesktopService.ExportClientLogs,
    reportClientEvent: DesktopService.ReportClientEvent,
    saveVersions: DesktopService.SaveVersions,
    updateSaveVersion: DesktopService.UpdateSaveVersion,
    restoreSaveVersion: DesktopService.RestoreSaveVersion,
    moduleManagement: DesktopService.ModuleManagement,
    manageModule: DesktopService.ManageModule,
    inspectLocalModule: DesktopService.InspectLocalModule,
    installLocalModule: DesktopService.InstallLocalModule,
    openAvatarSettings: DesktopService.OpenAvatarSettings,
    communityProfile: DesktopService.CommunityProfile,
    editCommunityProfile: DesktopService.EditCommunityProfile,
    followAuthor: DesktopService.FollowAuthor,
    openSupportAuthor: DesktopService.OpenSupportAuthor,
    openHTTPS: DesktopService.OpenHTTPS,
    async contributors() {
        const rows = await DesktopService.Contributors() as Array<{name?: string; role?: string; note?: string; link?: string}> | null;
        return (rows ?? []).flatMap(item => {
            const name = (item?.name || '').trim();
            if (!name) return [];
            return [{name, role: (item.role || '').trim(), note: (item.note || '').trim(), link: (item.link || '').trim()}];
        });
    },
    async moduleCommunity(id: string, cursor=''): Promise<ModuleCommunity> {return await DesktopService.ModuleCommunity(id,cursor) as unknown as ModuleCommunity;},
    saveModuleReview: DesktopService.SaveModuleReview,
    deleteModuleReview: DesktopService.DeleteModuleReview,
    saveExperience: DesktopService.SaveExperience,
    configureShell: DesktopService.ConfigureShell,
    notifyTask: DesktopService.NotifyTask,
    exitShell: DesktopService.ExitShell,

    gameDirectory: DesktopService.GameDirectory,
    libraryTitles: DesktopService.LibraryTitles,
    sameGameTitles: DesktopService.SameGameTitles,
    messages: DesktopService.Messages,
    feedbackThreads: DesktopService.FeedbackThreads,
    feedbackMessages: DesktopService.FeedbackMessages,
    sendFeedbackMessage: DesktopService.SendFeedbackMessage,
    openMailSettings: DesktopService.OpenMailSettings,
    readMessages: DesktopService.ReadMessages,
    feedback: DesktopService.Feedback,
    submitFeedback: DesktopService.SubmitFeedback,
    storeDownloadRoute: DesktopService.StoreDownloadRoute,
    setStoreDownloadRoute: DesktopService.SetStoreDownloadRoute,
    saveReaction: DesktopService.SaveReaction,
    sharedSaves: DesktopService.SharedSaves,
    sharedSavesPage: DesktopService.SharedSavesPage,
    deleteSharedSave: DesktopService.DeleteSharedSave,
    inspectSaveSource: DesktopService.InspectSaveSource,
    async adoptSaveSource(key: string, titleId: string, account: string): Promise<PS5Backup> {
        return normalizePS5Backup(await DesktopService.AdoptSaveSource(key, titleId, account));
    },
    inspectLibraryCollection: DesktopService.InspectLibraryCollection,
    ps5ReturnDiagnostic: DesktopService.PS5ReturnDiagnostic,
    pickSaveSource: DesktopService.PickSaveSource,
    downloadSharedSave: DesktopService.DownloadSharedSave,
    closeSaveSource: DesktopService.CloseSaveSource,
    exportSaveSource: DesktopService.ExportSaveSource,
    submitSave: DesktopService.SubmitSave,
    saveTargets: DesktopService.SaveTargets,
    replaceSaveFile: (workspace: string, target: string, previous: string, key: string, file: string, convert = false) =>
        DesktopService.ReplaceSaveFileWithConversion(workspace, target, previous, key, file, convert),
    replaceSaveBatch: (workspace: string, key: string, folder: string, expected: Parameters<typeof DesktopService.ReplaceSaveBatch>[3], convert = false) =>
        DesktopService.ReplaceSaveBatchWithConversion(workspace, key, folder, expected, convert),
    async exportModuleValues(id: string, sessionId: string, values: Record<string, ModuleFormValue>): Promise<boolean> {
        return await DesktopService.ExportModuleValues(id, sessionId, values);
    },
    async moduleUIPresentations(): Promise<ModuleUIPresentation[]> { return (await DesktopService.ModuleUIPresentations() as unknown as ModuleUIPresentation[] | null) ?? []; },
    async moduleForm(id: string, sessionId: string): Promise<ModuleFormDocument> { return await DesktopService.ModuleForm(id, sessionId) as unknown as ModuleFormDocument; },
    async saveModuleForm(id: string, sessionId: string, values: Record<string, ModuleFormValue>): Promise<ModuleFormDocument> { return await DesktopService.SaveModuleForm(id, sessionId, values) as unknown as ModuleFormDocument; },
    async moduleStoreSettings(): Promise<ModuleStoreSettings> { return await DesktopService.ModuleStoreSettings() as unknown as ModuleStoreSettings; },

    async availableModules(): Promise<StoreModule[]> { return (await DesktopService.AvailableModules() as unknown as StoreModule[] | null) ?? []; },
    async startModuleInstall(id: string, version: string): Promise<ModuleTransferStatus> { return await DesktopService.StartModuleInstall(id, version) as unknown as ModuleTransferStatus; },
    async moduleTransferStatus(): Promise<ModuleTransferStatus> { return await DesktopService.ModuleTransferStatus() as unknown as ModuleTransferStatus; },
    async cancelModuleTransfer(): Promise<ModuleTransferStatus> { return await DesktopService.CancelModuleTransfer() as unknown as ModuleTransferStatus; },
    async checkAppUpdate(channel='stable'): Promise<AppUpdate> { return await DesktopService.CheckUpdateChannel(channel) as unknown as AppUpdate; },
    async startAppUpdateDownload(version: string,channel='stable'): Promise<ModuleTransferStatus> { return await DesktopService.StartChannelDownload(version,channel) as unknown as ModuleTransferStatus; },
    async installDownloadedUpdate(): Promise<void> { await DesktopService.InstallDownloadedUpdate(); },
    async openDownloadedUpdateFolder(): Promise<void> { await DesktopService.OpenDownloadedUpdateFolder(); },
    async openModuleSubmissionPage(): Promise<void> { await DesktopService.OpenModuleSubmissionPage(); },
    async moduleCatalog(): Promise<ExternalModuleInfo[]> {
        const rows = await DesktopService.ModuleCatalog() as unknown as Partial<ExternalModuleInfo>[] | null;
        return (rows ?? []).map(normalizeExternalModule);
    },

    async openModulesFolder(): Promise<void> {
        await DesktopService.OpenModulesFolder();
    },

    async appInfo(): Promise<AppMeta> {
        return (await DesktopService.AppInfo()) as unknown as AppMeta;
    },

    async externalModules(): Promise<ExternalModuleInfo[]> {
        const rows = (await DesktopService.ExternalModules()) as unknown as Partial<ExternalModuleInfo>[] | null;
        return (rows ?? []).map(normalizeExternalModule);
    },

    async launchExternalModule(id: string, workspaceId = ''): Promise<ExternalModuleInfo> {
        return normalizeExternalModule(
            (await DesktopService.LaunchExternalModule(id, workspaceId)) as unknown as Partial<ExternalModuleInfo> | null,
        );
    },

    async stopExternalModule(id: string): Promise<boolean> {
        if (!(await allowModuleStop(id))) return false;
        const result = normalizeExternalModule(
            (await DesktopService.StopExternalModule(id)) as unknown as Partial<ExternalModuleInfo> | null,
        );
        if (result.running) throw new Error(result.error || '停止模块失败');
        return true;
    },

    async openSave(): Promise<OpenResult> {
        const raw = (await DesktopService.OpenSave()) as unknown as Partial<OpenResult> | null;
        return normalizeOpen(raw);
    },

    async openPath(path: string): Promise<OpenResult> {
        const raw = (await DesktopService.OpenPath(path)) as unknown as Partial<OpenResult> | null;
        return normalizeOpen(raw);
    },

    async view(slot: string, section: string, query: Record<string, string>): Promise<ViewDef | null> {
        return (await DesktopService.View(slot, section, query)) as unknown as ViewDef | null;
    },

    async apply(slot: string, operations: Record<string, any>[]): Promise<Record<string, any> | null> {
        return (await DesktopService.Apply(slot, operations)) as unknown as Record<string, any> | null;
    },

    async undo(slot: string): Promise<Record<string, any> | null> {
        return (await DesktopService.Undo(slot)) as unknown as Record<string, any> | null;
    },

    async redo(slot: string): Promise<Record<string, any> | null> {
        return (await DesktopService.Redo(slot)) as unknown as Record<string, any> | null;
    },

    async exportSave(slot: string): Promise<{path: string; bytes: number; format?: string}> {
        return (await DesktopService.ExportSave(slot)) as unknown as {path: string; bytes: number; format?: string};
    },

    async accountStatus(): Promise<AccountStatus> {
        return normalizeAccountStatus(await DesktopService.AccountStatus() as unknown as Partial<AccountStatus> | null);
    },

    async accountLoginStart(): Promise<AccountLoginStart> {
        const raw = (await DesktopService.AccountLoginStart()) as unknown as Partial<AccountLoginStart> | null;
        return {
            browserUrl: raw?.browserUrl ?? '',
            completeUrl: raw?.completeUrl ?? '',
            browserOpened:Boolean(raw?.browserOpened),
            loginId: raw?.loginId ?? '',
            interval: raw?.interval ?? 3,
            expiresAt: raw?.expiresAt ?? 0,
        };
    },

    async accountLoginPoll(): Promise<AccountLoginPoll> {
        const raw = (await DesktopService.AccountLoginPoll()) as unknown as {
            status?: string;
            message?: string;
            account?: Partial<AccountStatus> | null;
        } | null;
        return {
            status: raw?.status ?? 'error',
            message: raw?.message,
            account: normalizeAccountStatus(raw?.account),
        };
    },

    async accountLoginCancel(): Promise<AccountStatus> {
        return normalizeAccountStatus(await DesktopService.AccountLoginCancel() as unknown as Partial<AccountStatus> | null);
    },

    async accountLogout(): Promise<AccountStatus> {
        return normalizeAccountStatus(await DesktopService.AccountLogout() as unknown as Partial<AccountStatus> | null);
    },

    async accountRefresh(): Promise<AccountStatus> {
        return normalizeAccountStatus(await DesktopService.AccountRefresh() as unknown as Partial<AccountStatus> | null);
    },

    async serviceNodeOptions(): Promise<ServiceNodeOption[]> {
        const rows = (await DesktopService.ServiceNodeOptions()) as unknown as Partial<ServiceNodeOption>[] | null;
        return (rows ?? []).map((row) => ({
            id: row.id === 'official' || row.id === 'edgeone' || row.id === 'auto' ? row.id : 'auto',
            baseUrl: row.baseUrl ?? '',
            fallbackUrl: row.fallbackUrl,
        }));
    },

    async probeServiceNodes(): Promise<ServiceNodeReport> {
        return normalizeServiceNodeReport(await DesktopService.ProbeServiceNodes() as unknown as Partial<ServiceNodeReport> | null);
    },

    async selectServiceNode(id: string): Promise<void> {
        await DesktopService.SelectServiceNode(id);
    },

    async discoverPS5(target = ''): Promise<PS5Console[]> {
        const rows = (await DesktopService.DiscoverPS5(target)) as unknown as Partial<PS5Console>[] | null;
        return (rows ?? []).map((row) => ({
            remembered: Boolean(row.remembered),
            online: Boolean(row.online),
            host: row.host ?? '',
            name: row.name ?? 'PS5',
            type: row.type ?? 'PS5',
            hostId: row.hostId ?? '',
            firmware: row.firmware ?? '',
            version: row.version ?? '',
            requestPort: row.requestPort ?? '',
            network: row.network ?? '',
            address: row.address ?? '',
        }));
    },

    async selectSaveProvider(provider:string): Promise<GarlicStatus> {
        return normalizeGarlicStatus(await DesktopService.SelectSaveProvider(provider));
    },
    retryMoonReceipts: () => DesktopService.RetryMoonReceipts(),
    downloadSaveServiceResult: DesktopService.DownloadSaveServiceResult,
    openSaveServiceResults: DesktopService.OpenSaveServiceResults,
    saveServiceStats: DesktopService.SaveServiceStats,
    saveServiceJobs: DesktopService.SaveServiceJobs,
    async garlicStatus(): Promise<GarlicStatus> {
        return normalizeGarlicStatus(await DesktopService.GarlicStatus() as unknown as Partial<GarlicStatus> | null);
    },

    async garlicAuthStart(remember = true): Promise<GarlicAuthStart> {
        const raw = (await DesktopService.GarlicAuthStart(remember)) as unknown as Partial<GarlicAuthStart> | null;
        return {
            browserOpened: Boolean(raw?.browserOpened),
            verificationUrl: raw?.verificationUrl ?? '',
            userCode: raw?.userCode ?? '',
            interval: raw?.interval ?? 3,
            expiresAt: raw?.expiresAt ?? 0,
        };
    },

    async garlicAuthPoll(): Promise<GarlicAuthPoll> {
        const raw = (await DesktopService.GarlicAuthPoll()) as unknown as {
            status?: string;
            message?: string;
            interval?: number;
            account?: Partial<GarlicStatus> | null;
        } | null;
        return {
            status: raw?.status ?? 'error',
            message: raw?.message,
            interval: raw?.interval ?? 3,
            account: normalizeGarlicStatus(raw?.account),
        };
    },

    async garlicAuthCancel(): Promise<GarlicStatus> {
        return normalizeGarlicStatus(await DesktopService.GarlicAuthCancel() as unknown as Partial<GarlicStatus> | null);
    },

    async garlicLogout(): Promise<GarlicStatus> {
        return normalizeGarlicStatus(await DesktopService.GarlicLogout() as unknown as Partial<GarlicStatus> | null);
    },

    async ps5PairingStatus(): Promise<PS5PairingStatus> {
        return normalizePS5Pairing(await DesktopService.PS5PairingStatus() as unknown as Partial<PS5PairingStatus> | null);
    },

    async startPS5Pairing(console: PS5Console): Promise<PS5PairingStatus> {
        const raw = await DesktopService.StartPS5Pairing(
            console.host,
            console.hostId,
            console.firmware,
            console.version,
            console.name,
        ) as unknown as Partial<PS5PairingStatus> | null;
        return normalizePS5Pairing(raw);
    },

    async cancelPS5Pairing(): Promise<PS5PairingStatus> {
        return normalizePS5Pairing(await DesktopService.CancelPS5Pairing() as unknown as Partial<PS5PairingStatus> | null);
    },

    forgetPS5Pairing: (hostID: string) => DesktopService.ForgetPS5Pairing(hostID),
    async ps5PairingAvailable(hostID: string, firmware: string): Promise<boolean> {
        return Boolean(await DesktopService.PS5PairingAvailable(hostID, firmware));
    },

    async ps5TransferStatus(): Promise<PS5TransferStatus> {
        return normalizePS5Transfer(await DesktopService.PS5TransferStatus() as unknown as Partial<PS5TransferStatus> | null);
    },

    async startPS5Transfer(console: PS5Console): Promise<PS5TransferStatus> {
        const raw = await DesktopService.StartPS5Transfer(
            console.host,
            console.hostId,
            console.firmware,
            console.version,
            console.name,
        ) as unknown as Partial<PS5TransferStatus> | null;
        return normalizePS5Transfer(raw);
    },

    async startPS5Download(owner: string, scope: PS5DecryptScope, titleId: string): Promise<PS5TransferStatus> {
        return normalizePS5Transfer(await DesktopService.StartPS5Download(owner, scope, titleId) as unknown as Partial<PS5TransferStatus> | null);
    },

    async startPS5DirectImport(workspacePath: string, owner: string): Promise<PS5TransferStatus> {
        return normalizePS5Transfer(await DesktopService.StartPS5DirectImport(workspacePath, owner) as unknown as Partial<PS5TransferStatus> | null);
    },

    async choosePS5Decrypt(choiceId: string): Promise<PS5TransferStatus> {
        return normalizePS5Transfer(await DesktopService.ChoosePS5Decrypt(choiceId) as unknown as Partial<PS5TransferStatus> | null);
    },

    async cancelPS5Transfer(): Promise<PS5TransferStatus> {
        return normalizePS5Transfer(await DesktopService.CancelPS5Transfer() as unknown as Partial<PS5TransferStatus> | null);
    },

    async preparePS5Upload(packPath: string): Promise<PS5UploadPreview> {
        return normalizePS5UploadPreview(
            await DesktopService.PreparePS5Upload(packPath) as unknown as Partial<PS5UploadPreview> | null,
        );
    },

    async startPS5Upload(packPath: string, confirmationToken: string, verifyRoundTrip = false): Promise<PS5UploadStatus> {
        return normalizePS5UploadStatus(
            await DesktopService.StartPS5Upload(packPath, confirmationToken, verifyRoundTrip) as unknown as Partial<PS5UploadStatus> | null,
        );
    },

    async ps5UploadStatus(): Promise<PS5UploadStatus> {
        return normalizePS5UploadStatus(
            await DesktopService.PS5UploadStatus() as unknown as Partial<PS5UploadStatus> | null,
        );
    },

    async cancelPS5Upload(): Promise<PS5UploadStatus> {
        return normalizePS5UploadStatus(
            await DesktopService.CancelPS5Upload() as unknown as Partial<PS5UploadStatus> | null,
        );
    },

    async importPS5Local(source: string): Promise<PS5Backup> {
        return normalizePS5Backup(await DesktopService.ImportPS5Local(source));
    },
    async importMobilePS5Document(id = ''): Promise<PS5Backup | null> {
        const row = await DesktopService.ImportMobilePS5Document(id);
        return row ? normalizePS5Backup(row) : null;
    },
    async decryptPS5Backup(id: string, scope: string, title: string, image: string, signal: AbortSignal): Promise<PS5Backup> {
        if (signal.aborted) throw signal.reason ?? new DOMException('Operation aborted', 'AbortError');
        const job = DesktopService.DecryptPS5Backup(id, scope, title, image);
        const cancel = () => cancelNativeCall(job);
        signal.addEventListener('abort', cancel, {once: true});
        try {
            return normalizePS5Backup(await job);
        } finally {
            signal.removeEventListener('abort', cancel);
        }
    },
    async ps5Backups(): Promise<PS5Backup[]> {
        const rows = (await DesktopService.PS5Backups()) as unknown as Partial<PS5Backup>[] | null;
        return (rows ?? []).map(normalizePS5Backup);
    },

    async ps5RawWorkspaces(): Promise<RawWorkspaceSummary[]> {
        const rows = (await DesktopService.PS5RawWorkspaces()) as unknown as Partial<RawWorkspaceSummary>[] | null;
        return (rows ?? []).map(normalizeRawWorkspaceSummary);
    },

    async ps5ExistingRawWorkspace(path: string): Promise<RawWorkspaceManifest> {
        return normalizeRawWorkspaceManifest(
            (await DesktopService.PS5ExistingRawWorkspace(path)) as unknown as Partial<RawWorkspaceManifest> | null,
        );
    },

    async ps5RawWorkspace(path: string): Promise<RawWorkspaceManifest> {
        return normalizeRawWorkspaceManifest(
            (await DesktopService.PS5RawWorkspace(path)) as unknown as Partial<RawWorkspaceManifest> | null,
        );
    },

    async backupExistingWorkspace(path: string): Promise<string> {
        return await DesktopService.BackupExistingWorkspace(path);
    },

    async exportExistingWorkspace(path: string): Promise<string> {
        return await DesktopService.ExportExistingWorkspace(path);
    },

    async openRawWorkspaceFolder(path: string): Promise<void> {
        await DesktopService.OpenRawWorkspaceFolder(path);
    },

    async ps5StorageSettings(): Promise<PS5StorageSettings> {
        return normalizePS5StorageSettings(
            await DesktopService.PS5StorageSettings() as unknown as Partial<PS5StorageSettings> | null,
        );
    },

    async setPS5BackupRoot(root: string): Promise<PS5StorageSettings> {
        return normalizePS5StorageSettings(
            await DesktopService.SetPS5BackupRoot(root) as unknown as Partial<PS5StorageSettings> | null,
        );
    },

    async choosePS5BackupRoot(): Promise<string> {
        return (await DesktopService.ChoosePS5BackupRoot() as unknown as string | null) ?? '';
    },
};

function normalizeOpen(raw: Partial<OpenResult> | null): OpenResult {
    return {
        path: raw?.path ?? '',
        name: raw?.name ?? '',
        format: raw?.format,
        slots: raw?.slots ?? [],
        groups: (raw?.groups ?? []).map((group) => ({...group, sections: group.sections ?? []})),
        sections: raw?.sections ?? [],
        pendingSections: raw?.pendingSections ?? [],
    };
}

function normalizeAccountStatus(raw: Partial<AccountStatus> | null | undefined): AccountStatus {
    const user = raw?.user;
    return {
        signedIn: Boolean(raw?.signedIn),
        user: user ? {
            id: user.id ?? '',
            name: user.name ?? '',
            email: user.email ?? '',
            avatar: user.avatar ?? '',
        } : null,
        permissions: raw?.permissions ?? [],
        error: raw?.error ?? '',
        waiting: Boolean(raw?.waiting),
    };
}

function normalizeServiceNodeReport(raw: Partial<ServiceNodeReport> | null | undefined): ServiceNodeReport {
    return {
        nodes: (raw?.nodes ?? []).map((node) => ({
            id: node.id ?? '',
            available: Boolean(node.available),
            latencyMs: Math.max(0, Number(node.latencyMs) || 0),
            endpoint: node.endpoint ?? '',
            ip: node.ip ?? '',
            ips: Array.isArray(node.ips) ? node.ips.filter((value): value is string => typeof value === 'string') : [],
            viaFallback: Boolean(node.viaFallback),
            error: node.error ?? '',
            statusCode: Number(node.statusCode) || 0,
        })),
        selected: raw?.selected ?? 'auto',
        fastest: raw?.fastest ?? '',
        probedAt: Number(raw?.probedAt) || 0,
    };
}

function normalizeGarlicStatus(raw: Partial<GarlicStatus> | null | undefined): GarlicStatus {
    return {
        provider: raw?.provider === 'garlic' ? 'garlic' : 'moon',
        signedIn: Boolean(raw?.signedIn),
        username: raw?.username ?? '',
        error: raw?.error ?? '',
        waiting: Boolean(raw?.waiting),
        remembered: Boolean(raw?.remembered),
        expiresAt: raw?.expiresAt ?? 0,
    };
}

function normalizePS5Pairing(raw: Partial<PS5PairingStatus> | null | undefined): PS5PairingStatus {
    return {
        state: raw?.state ?? 'idle',
        message: raw?.message ?? '',
        error: raw?.error ?? '',
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        name: raw?.name ?? '',
        firmware: raw?.firmware ?? '',
        version: raw?.version ?? '',
        sourceName: raw?.sourceName ?? '',
        prefixSaved: Boolean(raw?.prefixSaved),
        pairedAt: raw?.pairedAt,
    };
}

function normalizePS5Transfer(raw: Partial<PS5TransferStatus> | null | undefined): PS5TransferStatus {
    return {
        state: raw?.state ?? 'idle',
        message: raw?.message ?? '',
        error: raw?.error ?? '',
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        name: raw?.name ?? '',
        firmware: raw?.firmware ?? '',
        version: raw?.version ?? '',
        moduleId: raw?.moduleId ?? '',
        moduleName: raw?.moduleName ?? '',
        raw: Boolean(raw?.raw),
        workspacePath: raw?.workspacePath ?? '',
        detectedTitles: (raw?.detectedTitles ?? []).map((title) => ({
            titleId: title.titleId ?? '',
            name: title.name ?? '',
            moduleId: title.moduleId ?? '',
            moduleName: title.moduleName ?? '',
            saveCount: title.saveCount ?? 0,
            imageCount: title.imageCount ?? 0,
        })),
        users: (raw?.users ?? []).map((user) => ({
            id: user.id ?? '',
            name: user.name ?? '',
            saveCount: user.saveCount ?? 0,
        })),
        saves: (raw?.saves ?? []).map((save) => ({
            id: save.id ?? 0,
            path: save.path ?? '',
            titleId: save.titleId ?? '',
            titleName: save.titleName ?? '',
            owner: save.owner ?? '',
            size: save.size ?? 0,
        })),
        otherTitles: (raw?.otherTitles ?? []).map((title) => ({
            titleId: title.titleId ?? '',
            name: title.name ?? '',
            region: title.region ?? '',
            platform: title.platform ?? '',
            saveCount: title.saveCount ?? 0,
        })),
        metadataSaved: Boolean(raw?.metadataSaved),
        operation: raw?.operation ?? '',
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        downloadEntries: raw?.downloadEntries ?? 0,
        downloadEntriesDone: raw?.downloadEntriesDone ?? 0,
        downloadBytes: raw?.downloadBytes ?? 0,
        downloadComplete: Boolean(raw?.downloadComplete),
        localSavePath: raw?.localSavePath ?? '',
        decryptScope: raw?.decryptScope,
        decryptTitleId: raw?.decryptTitleId ?? '',
        decryptSlot: raw?.decryptSlot ?? '',
        decryptChoices: raw?.decryptChoices ?? [],
        totalImages: raw?.totalImages ?? 0,
        decryptPhase: raw?.decryptPhase ?? '',
        decryptFiles: raw?.decryptFiles ?? 0,
        decryptFilesDone: raw?.decryptFilesDone ?? 0,
        decryptBytes: raw?.decryptBytes ?? 0,
        decryptTotalBytes: raw?.decryptTotalBytes ?? 0,
        decryptResultBytes: raw?.decryptResultBytes ?? 0,
        decryptResultTotalBytes: raw?.decryptResultTotalBytes ?? 0,
    };
}

function normalizePS5UploadPreview(raw: Partial<PS5UploadPreview> | null | undefined): PS5UploadPreview {
    return {
        packPath: raw?.packPath ?? '',
        downloadDir: raw?.downloadDir ?? '',
        backupPath: raw?.backupPath ?? '',
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        firmware: raw?.firmware ?? '',
        name: raw?.name ?? '',
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        moduleId: raw?.moduleId ?? '',
        entries: (raw?.entries ?? []).map((entry) => ({
            id: entry.id ?? 0,
            titleId: entry.titleId ?? '',
            titleName: entry.titleName ?? '',
            fileCount: entry.fileCount ?? 0,
            size: entry.size ?? 0,
        })),
        changedImages: (raw?.changedImages ?? []).map((image) => ({
            index: image.index ?? 0,
            prefix: image.prefix ?? '',
            name: image.name ?? '',
            remotePath: image.remotePath ?? '',
            size: image.size ?? 0,
            changedSlots: image.changedSlots ?? [],
        })),
        changedSlots: raw?.changedSlots ?? [],
        totalImages: raw?.totalImages ?? 0,
        totalFiles: raw?.totalFiles ?? 0,
        totalBytes: raw?.totalBytes ?? 0,
        backupVerified: Boolean(raw?.backupVerified),
        directImport: Boolean(raw?.directImport),
        provider: raw?.provider || 'garlic',
        confirmationToken: raw?.confirmationToken ?? '',
    };
}

function normalizePS5UploadStatus(raw: Partial<PS5UploadStatus> | null | undefined): PS5UploadStatus {
    return {
        moduleId: raw?.moduleId ?? '',
        changedSlots: raw?.changedSlots ?? [],
        changedSaveNames: raw?.changedSaveNames ?? [],
        startedAt: raw?.startedAt ?? 0,
        phaseStartedAt: raw?.phaseStartedAt ?? 0,
        verifyRoundTrip: Boolean(raw?.verifyRoundTrip),
        state: raw?.state ?? 'idle',
        message: raw?.message ?? '',
        error: raw?.error ?? '',
        operation: raw?.operation ?? '',
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        name: raw?.name ?? '',
        firmware: raw?.firmware ?? '',
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        changedImages: raw?.changedImages ?? 0,
        totalImages: raw?.totalImages ?? 0,
        encryptionDone: raw?.encryptionDone ?? 0,
        encryptionTotal: raw?.encryptionTotal ?? 0,
        encryptionPhase: raw?.encryptionPhase ?? '',
        encryptionFile: raw?.encryptionFile ?? '',
        encryptionUploadedBytes: raw?.encryptionUploadedBytes ?? 0,
        encryptionUploadTotalBytes: raw?.encryptionUploadTotalBytes ?? 0,
        encryptionDownloadedBytes: raw?.encryptionDownloadedBytes ?? 0,
        encryptionDownloadTotalBytes: raw?.encryptionDownloadTotalBytes ?? 0,
        filesDone: raw?.filesDone ?? 0,
        filesTotal: raw?.filesTotal ?? 0,
        bytesDone: raw?.bytesDone ?? 0,
        bytesTotal: raw?.bytesTotal ?? 0,
        file: raw?.file ?? '',
        backupPath: raw?.backupPath ?? '',
        localSavePath: raw?.localSavePath ?? '',
    };
}

function normalizePS5Backup(raw: Partial<PS5Backup> | Awaited<ReturnType<typeof DesktopService.ImportPS5Local>> | null | undefined): PS5Backup {
    return {
        id: raw?.id ?? '',
        downloadDir: raw?.downloadDir ?? '',
        backupRoot: raw?.backupRoot ?? '',
        platform: raw?.platform ?? 'ps5',
        gameId: raw?.gameId ?? '',
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        titleId: raw?.titleId ?? '',
        titleName: raw?.titleName ?? '',
        createdAt: raw?.createdAt ?? 0,
        timestamp: raw?.timestamp ?? '',
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        hostName: raw?.hostName ?? '',
        firmware: raw?.firmware ?? '',
        localOnly: !!raw?.localOnly,
        decryptImages: raw?.decryptImages ?? [],
        decryptSlot: raw?.decryptSlot ?? '',
        images: raw?.images ?? 0,
        slotCount: raw?.slotCount ?? 0,
        slots: (raw?.slots ?? []).map((slot) => ({
            name: slot.name ?? '',
            label: slot.label ?? '',
            image: slot.image ?? '',
            progress: slot.progress ?? '',
            size: slot.size ?? 0,
        })),
        size: raw?.size ?? 0,
        importedPath: raw?.importedPath ?? '',
        hasImported: Boolean(raw?.hasImported),
        hasRawBackup: Boolean(raw?.hasRawBackup),
        raw: Boolean(raw?.raw),
        workspacePath: raw?.workspacePath ?? '',
        hasWorkspace: Boolean(raw?.hasWorkspace ?? raw?.workspacePath),
    };
}

function normalizeRawWorkspaceTitle(raw: Partial<RawWorkspaceManifest['titles'][number]> | null | undefined) {
    return {
        titleId: raw?.titleId ?? '',
        name: raw?.name ?? '',
        moduleId: raw?.moduleId ?? '',
        moduleName: raw?.moduleName ?? '',
        saveCount: raw?.saveCount ?? 0,
        imageCount: raw?.imageCount ?? 0,
    };
}

function normalizeRawWorkspaceManifest(
    raw: Partial<RawWorkspaceManifest> | null | undefined,
): RawWorkspaceManifest {
    return {
        localOnly: !!raw?.localOnly,
        decryptScope: raw?.decryptScope,
        schema: raw?.schema ?? 0,
        id: raw?.id ?? '',
        createdAt: raw?.createdAt ?? 0,
        host: raw?.host ?? '',
        hostId: raw?.hostId ?? '',
        hostName: raw?.hostName ?? '',
        firmware: raw?.firmware ?? '',
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        downloadDir: raw?.downloadDir ?? '',
        workspaceDir: raw?.workspaceDir ?? '',
        packPath: raw?.packPath ?? '',
        images: (raw?.images ?? []).map((image) => ({
            index: image.index ?? 0,
            prefix: image.prefix ?? '',
            leaf: image.leaf ?? '',
            entryId: image.entryId ?? 0,
            titleId: image.titleId ?? '',
            title: image.title ?? '',
            moduleId: image.moduleId ?? '',
            moduleName: image.moduleName ?? '',
            account: image.account ?? '',
        })),
        titles: (raw?.titles ?? []).map(normalizeRawWorkspaceTitle),
    };
}

function normalizeRawWorkspaceSummary(
    raw: Partial<RawWorkspaceSummary> | null | undefined,
): RawWorkspaceSummary {
    return {
        localOnly: !!raw?.localOnly,
        id: raw?.id ?? '',
        downloadDir: raw?.downloadDir ?? '',
        workspaceDir: raw?.workspaceDir ?? '',
        packPath: raw?.packPath ?? '',
        titles: (raw?.titles ?? []).map(normalizeRawWorkspaceTitle),
        images: raw?.images ?? 0,
        owner: raw?.owner ?? '',
        ownerName: raw?.ownerName ?? '',
        createdAt: raw?.createdAt ?? 0,
        moduleIds: raw?.moduleIds ?? [],
    };
}

function normalizeExternalModule(raw: Partial<ExternalModuleInfo> | null | undefined): ExternalModuleInfo {
    return {
        disabled: raw?.disabled, pinned: raw?.pinned,
        authors: raw?.authors ?? [],
        language: raw?.language ?? '',
        homepage: raw?.homepage ?? '',
        kind: raw?.kind === 'builtin' ? 'builtin' : 'external',
        compatible: raw?.compatible ?? false,
        categoryCount: raw?.categoryCount ?? 0,
        saveExtensions: raw?.saveExtensions ?? [],
        id: raw?.id ?? '',
        version: raw?.version ?? '',
        name: raw?.name ?? '',
        shortName: raw?.shortName ?? raw?.name ?? '',
        subtitle: raw?.subtitle ?? '',
        description: raw?.description ?? '',
        platforms: raw?.platforms ?? [],
        titleIds: raw?.titleIds ?? [],
        gameNames: raw?.gameNames ?? {},
        heroDataUrl: raw?.heroDataUrl ?? '',
        capabilities: raw?.capabilities ?? [],
        workspaceMode: raw?.workspaceMode,
        pcEditorTitle: raw?.pcEditorTitle,
        ui: raw?.ui ?? 'external',
        permissions: raw?.permissions ?? [],
        moduleDocs: raw?.moduleDocs ?? '',
        coverDataUrl: raw?.coverDataUrl ?? '',
        iconDataUrl: raw?.iconDataUrl ?? '',
        url: raw?.url ?? '',
        status: raw?.status ?? 'stopped',
        running: Boolean(raw?.running),
        error: raw?.error ?? '',
        logTail: raw?.logTail ?? '',
        workspaceId: raw?.workspaceId ?? '',
    };
}

function normalizePS5StorageSettings(raw: Partial<PS5StorageSettings> | null | undefined): PS5StorageSettings {
    return {
        backupRoot: raw?.backupRoot ?? '',
        defaultBackupRoot: raw?.defaultBackupRoot ?? '',
        custom: Boolean(raw?.custom),
    };
}

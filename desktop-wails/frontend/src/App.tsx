import {PS5ImportDialog} from './components/PS5ImportDialog';
import {libraryPS5ReturnPlan} from './features/ps5-workflow/return-target';
import {UploadDialog} from './components/UploadDialog';
import {UpdateDownloadHelp,isUpdateDownloadFailure,updateDownloadFailureText} from './features/module-store/UpdateDownloadHelp';
import {uiText, useLanguage} from './i18n';
import {editingText, hasShortcutModifier, isMac, isMobile, pcSavesEnabled} from './lib/platform';
import {useShell, preferences} from './features/desktop/PersonalSettings';
import {ClientLogs} from './features/desktop/ClientLogs';
import {MobileAccessNotice} from './features/desktop/MobileAccessNotice';
import {ModuleManager} from './features/desktop/ModuleManager';
import {TaskCenter} from './features/desktop/TaskCenter';
import {ContextMenus} from './features/desktop/Tools';
import {lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore} from 'react';
import './App.css';
import {SaveCommunity, SaveDialog, type SaveFlow, type SaveSelection} from './pages/SaveCommunity';
import {AccountCenter, UpdatesPage} from './pages/AccountCenter';
import {copyDraft, getThemes, queueThemeDraft, stopThemeTrial, watchThemes} from './theme/engine';
import type {StoreTheme} from './theme/store';
import {VueView} from './lib/vueView';
import {openLink, website} from './lib/links';
import ThemeStore from './pages/ThemeStore.vue';
import './studio.css';
import './components/layout/sidebar.css';
import './shell.css';
import {ActionDialog} from './components/ActionDialog';
import {Callout} from './components/Callout';
import {GlobalSearch, type SearchEntry} from './components/GlobalSearch';
import {ModuleBackupPicker} from './components/ModuleBackupPicker';
import {backupByPath, matchesTitle, needsBackupPicker, supportsPCSave} from './game-modules/workspaces';
import {PCSavePage} from './pages/PCSavePage';
import type {SaveSource} from '../bindings/xcsavebeta/models';
import {RawWorkspaceDialog} from './components/RawWorkspaceDialog';
import {allowModuleExit} from './features/module-ui/sessionState';
import {ArtworkCatalogContext, GameIconContext} from './components/ContentArtwork';
import {UpdateGate, UpdateHint} from './features/module-store/UpdateNotice';
import {ModuleTransferProvider} from './features/module-store/ModuleTransferProvider';
import {ModuleTransferBanner} from './features/module-store/ModuleTransferBanner';
import {ModuleUIHost, ModuleWorkspaceTabs} from './features/module-ui/ModuleUIHost';
import {useModuleUI} from './features/module-ui/useModuleUI';
import type {ModuleUIPresentation} from './features/module-ui/types';
import {backend} from './api';
import {AppRail, StudioTopbar, type Crumb} from './components/layout';
import {Toast} from './components/Toast';
import {useAccount} from './hooks/useAccount';
import {usePS5Backups} from './hooks/usePS5Backups';
import {isPS5TransferActive, usePS5Transfer} from './hooks/usePS5Transfer';
import {useRecentSaves} from './hooks/useRecentSaves';
import {useSaveWorkspace} from './hooks/useSaveWorkspace';
import {useStudioRouter} from './hooks/useStudioRouter';
import {useTheme} from './hooks/useTheme';
import {useAppLinks} from './hooks/useAppLinks';
import {HostStateProvider} from './hooks/HostStateProvider';
import {useModuleCatalog} from './hooks/useModuleCatalog';
import {useServiceNodes} from './hooks/useServiceNodes';
import {ServiceNodeDialog} from './components/ServiceNodeDialog';
import {installedCount, supportsLocalEditor} from './game-modules/installed';
import {cleanError} from './lib/format';
import {slotDisplayNameForModule, slotLabelForModule, slotProgressText, slotRawName} from './lib/slots';
import {DEFAULT_LIBRARY_PLATFORM, gameIdForRoute, type RailKey, type StudioRoute, type WorkspaceTab} from './lib/routes';
import {
    DEFAULT_GAME_ID,
    defaultModule,
    moduleById,
    moduleFormats,
    moduleShortName,
    type LibraryPlatformFilter,
} from './game-modules';
import type {PS5Backup} from './types';
import {EditorPage} from './pages/EditorPage';
import {GameWorkspacePage} from './pages/GameWorkspacePage';
import {GuidedSavePage} from './pages/GuidedSavePage';
import {DevicesPage} from './pages/DevicesPage';
import {AccountAccess, LoginSplash} from './pages/LoginPage';
import {SavesPage} from './pages/SavesPage';
import {SettingsPage} from './pages/SettingsPage';
import {WorkbenchPage} from './features/workbench';
import {useGameLibrary} from './features/game-library/useGameLibrary';
import {GameLibraryPage} from './features/game-library';

const ModuleGuideDialog = lazy(async () => ({
    default: (await import('./components/ModuleGuideDialog')).ModuleGuideDialog,
}));

const MobileApp = lazy(() => import('./features/mobile/MobileApp'));

export default function App() {
    if (isMobile) return <Suspense fallback={<div role="status">正在打开 xcsave…</div>}><MobileApp/></Suspense>;
    return <DesktopApp/>;
}

function DesktopApp() {
    const ws = useSaveWorkspace();
    return (
        <HostStateProvider enabled={ws.bridged}>
            <StudioApp ws={ws} />
        </HostStateProvider>
    );
}

function StudioApp({ws}: {ws: ReturnType<typeof useSaveWorkspace>}) {
    const locale = useLanguage();
    const themeState = useSyncExternalStore(watchThemes, getThemes);
    const account = useAccount(ws.bridged);
    useShell(ws.bridged, ws.pendingCount);
    const [manager, showManager] = useState(false);
    const [logsOpen, setLogsOpen] = useState(false);
    useEffect(() => {
        const open = () => {showManager(false);setLogsOpen(true);};
        window.addEventListener('xc:logs', open);
        return () => window.removeEventListener('xc:logs', open);
    }, []);
    useEffect(() => {
        if(ws.bridged) void backend.reportClientEvent('ready', '').catch(() => {});
    }, [ws.bridged]);
    useEffect(() => {
        const open = () => showManager(true);
        window.addEventListener('xc:modules', open);
        return () => window.removeEventListener('xc:modules', open);
    }, []);
    const theme = useTheme();
    const recentSaves = useRecentSaves();
    const {route, navigate} = useStudioRouter();
    useEffect(() => {
        if (route.name !== 'workbench') stopThemeTrial();
        else if (getThemes().trial) {
            document.querySelector('.app-content .desk')?.scrollIntoView({block:'start',behavior:'instant'});
        }
    }, [route.name]);
    const [appLinkRevision, setAppLinkRevision] = useState(0);
    useAppLinks(ws.bridged, link => {
        showManager(false);
        setLogsOpen(false);
        setAppLinkRevision(link.id);
        if (link.saveId) navigate({name: 'community', save: link.saveId});
        else navigate({name: 'library', platform: 'all', view: 'store', module: link.moduleId});
    }, message => ws.notify('error', message));
    const backupsState = usePS5Backups();
    const ps5Transfer = usePS5Transfer();
    const ps5Connected = isPS5TransferActive(ps5Transfer.status);
    const [openedGameId, setOpenedGameId] = useState<string>(DEFAULT_GAME_ID);
    const [lastWorkspaceTab, setLastWorkspaceTab] = useState<WorkspaceTab>('overview');
    const [searchOpen, setSearchOpen] = useState(false);
    const [pickerId, setPickerId] = useState('');
    const [pickerTitle, setPickerTitle] = useState('');
    const [saveFlow, setSaveFlow] = useState<SaveFlow | null>(null);
    const [pcShare, setPCShare] = useState<SaveSource>();
    useEffect(() => {
        if (route.name !== 'pc') setPCShare(undefined);
    }, [route.name]);
    useEffect(() => () => {
        if (pcShare) void backend.closeSaveSource(pcShare.id);
    }, [pcShare]);
    const importRequestSequence=useRef(0);
    const [pendingReplacement, setPendingReplacement] = useState<(SaveSelection & {requestId:number}) | null>(null);
    const [shareRevision, setShareRevision] = useState(0);
    const [rawWorkspacePath, setRawWorkspacePath] = useState('');
    const [libraryReturnPath,setLibraryReturnPath]=useState('');
    const [autoReturnPS5, setAutoReturnPS5] = useState(false);
    const [guideOpen, setGuideOpen] = useState(false);
    const editorOrigin = useRef<StudioRoute>({name: 'saves'});
    const currentRoute = useRef(route);
    currentRoute.current = route;
    const [moduleBrowserSession,setModuleBrowserSession] = useState('');
    const openModuleEditor = useCallback((item: ModuleUIPresentation) => {
        if (currentRoute.current.name !== 'module-editor') editorOrigin.current = currentRoute.current;
        setRawWorkspacePath('');
        setPickerId('');
        showManager(false);
        if (item.mode==='editor') {setModuleBrowserSession('');navigate({name: 'module-editor', moduleId: item.id, sessionId: item.sessionId});}
        else setModuleBrowserSession(JSON.stringify([item.id,item.sessionId]));
    }, [navigate]);
    const moduleUI = useModuleUI(ws.bridged, openModuleEditor);
    const activeModuleUI = route.name === 'module-editor'
        ? moduleUI.sessions.find(item => item.id === route.moduleId && item.sessionId === route.sessionId)
        : undefined;
    const {opened, slot, sectionId} = ws;
    const booting = !ws.bridgeChecked;
    const modules = useModuleCatalog(ws.bridged);
    // Revalidate account and module data after a node switch so a startup
    // failure on the previous route does not remain cached in the UI.
    const serviceNodes = useServiceNodes(ws.bridged, () => {
        void account.refresh();
        void modules.refresh();
    });
    const canEditLocal = supportsLocalEditor(modules.catalog);
    const openModuleGuide = useCallback(() => setGuideOpen(true), []);

    const library = useGameLibrary(
        {
            catalog: modules.catalog,
            backups: backupsState.backups,
            recent: recentSaves.recent,
            device: ps5Transfer.status,
        },
        account.status?.user?.id || 'local',
        ws.bridged,
    );
    const gameIcons = useMemo(
        () =>
            Object.fromEntries(
                library.profiles
                    .filter((profile) => profile.icon)
                    .map((profile) => [profile.titleId.toUpperCase(), profile.icon as string]),
            ),
        [library.profiles],
    );
    const picker = modules.catalog.find((module) => module.id === pickerId);
    const launchExternalModule = useCallback(
        async (id: string, titleId?: string, standalone = false) => {
            const module = modules.catalog.find((item) => item.id === id);
            if (module && !standalone && !module.running && supportsPCSave(module) &&
                (!module.platforms.includes('ps5') || /^(GTA6|GTAVI)$/i.test(titleId || ''))) {
                navigate({name: 'pc', module: id});
                return;
            }
            if (
                module &&
                !standalone &&
                (needsBackupPicker(module) ||
                    (module.running && titleId && module.workspaceId && matchesTitle(module, titleId)))
            ) {
                setPickerTitle(titleId || '');
                setPickerId(id);
                void backupsState.refresh();
                return;
            }
            try {
                const info = await backend.launchExternalModule(id);
                ws.notify('ok', `${uiText("模块已启动：")}${info.name}`);
                await modules.refresh();
            } catch (cause) {
                ws.notify('error', cleanError(cause));
            }
        },
        [modules.catalog, modules.refresh, backupsState.refresh, navigate, ws],
    );

    const launchWithBackup = async (backup: PS5Backup) => {
        if (!picker) throw new Error(uiText("编辑器已卸载，请刷新游戏库"));
        const manifest = await backend.ps5RawWorkspace(backup.workspacePath || backup.downloadDir);
        if (
            !manifest.id ||
            !manifest.titles.some(
                (title) =>
                    matchesTitle(picker, title.titleId) &&
                    title.titleId.toUpperCase() === backup.titleId.toUpperCase() &&
                    (!pickerTitle || pickerTitle.toUpperCase() === title.titleId.toUpperCase()),
            )
        ) {
            throw new Error(uiText("工作区中的游戏与所选编辑器不匹配，请选择其他备份"));
        }
        await backend.launchExternalModule(picker.id, manifest.id);
        setPickerId('');
        recentSaves.addWorkspace(manifest, picker);
        void modules.refresh();
        void backupsState.refresh();
    };

    const stopExternalModule = useCallback(
        async (id: string) => {
            try {
                const stopped=await backend.stopExternalModule(id);
                if (stopped) await modules.refresh();
                return stopped;
            } catch (cause) {
                ws.notify('error', cleanError(cause));
                return false;
            }
        },
        [modules.refresh, ws],
    );

    const routeGameId = gameIdForRoute(route);
    const routeModule = moduleById(routeGameId || openedGameId) || defaultModule();
    const openedModule = moduleById(openedGameId) || defaultModule();
    const libraryPlatform: LibraryPlatformFilter =
        route.name === 'library' ? route.platform || DEFAULT_LIBRARY_PLATFORM : DEFAULT_LIBRARY_PLATFORM;
    const workspaceTab: WorkspaceTab =
        route.name === 'workspace' ? route.tab || 'overview' : lastWorkspaceTab;

    const activeSlot = useMemo(() => opened?.slots.find((item) => item.file === slot), [opened, slot]);

    const activeSection = useMemo(
        () => opened?.sections.find((section) => section.id === sectionId),
        [opened, sectionId],
    );

    /* ---------- route guards ---------- */

    useEffect(() => {
        const gameId = gameIdForRoute(route);
        if (gameId && !moduleById(gameId)) {
            navigate({name: 'library', platform: DEFAULT_LIBRARY_PLATFORM}, {replace: true});
        }
    }, [navigate, route]);

    useEffect(() => {
        if (route.name === 'workspace' && route.tab) setLastWorkspaceTab(route.tab);
    }, [route]);

    useEffect(() => {
        if (booting) setSearchOpen(false);
    }, [booting]);

    useEffect(() => {
        if (route.name !== 'editor' || !ws.bridgeChecked) return;
        if (opened || ws.busyOpen) return;
        const gameId = moduleById(route.gameId) ? route.gameId : openedGameId;
        navigate({name: 'workspace', gameId, tab: lastWorkspaceTab}, {replace: true});
    }, [lastWorkspaceTab, navigate, opened, openedGameId, route, ws.bridgeChecked, ws.busyOpen]);

    /* ---------- navigation ---------- */

    const openLibrary = useCallback(
        (platform: LibraryPlatformFilter = DEFAULT_LIBRARY_PLATFORM) => {
            navigate({name: 'library', platform});
        },
        [navigate],
    );

    const openSaves = useCallback(() => navigate({name: 'saves'}), [navigate]);
    const openDevices = useCallback(() => navigate({name: 'devices'}), [navigate]);

    const handleRailSelect = useCallback(
        (key: RailKey) => {
            if (key === 'library') {
                const gameId = gameIdForRoute(route);
                const platform: LibraryPlatformFilter =
                    route.name === 'library'
                        ? route.platform || DEFAULT_LIBRARY_PLATFORM
                        : moduleById(gameId || openedGameId)?.platforms[0] || DEFAULT_LIBRARY_PLATFORM;
                navigate({name: 'library', platform});
                return;
            }
            if (key === 'workbench') navigate({name: 'workbench'});
            else if (key === 'saves') navigate({name: 'saves'});
            else if (key === 'pc') navigate({name: 'pc'});
            else if (key === 'guided-save') navigate({name: 'guided-save'});
            else if (key === 'devices') navigate({name: 'devices'});
            else if (key === 'settings' || key === 'account' || key === 'updates' || key === 'community' || key === 'themes')
                navigate({name: key});
        },
        [navigate, openedGameId, route],
    );

    const resolveGameId = useCallback(
        (requested?: string) => {
            return moduleById(requested)?.id || openedGameId || defaultModule().id;
        },
        [openedGameId],
    );

    /* ---------- open / edit ---------- */

    const openSaveAndEdit = useCallback(
        async (requestedGameId?: string) => {
            if (!canEditLocal) {
                openSaves();
                return;
            }
            const gameId = resolveGameId(requestedGameId);
            const result = await ws.open();
            if (!result) return;
            recentSaves.add(result, gameId);
            setOpenedGameId(gameId);
            navigate({name: 'editor', gameId});
        },
        [canEditLocal, navigate, openSaves, recentSaves, resolveGameId, ws],
    );

    const openImportedAndEdit = useCallback(
        async (path: string, requestedGameId?: string) => {
            const backup = backupByPath(backupsState.backups, path);
            if (backup && (backup.raw || backup.hasWorkspace || !canEditLocal)) {
                setRawWorkspacePath(backup.workspacePath || backup.downloadDir);
                return;
            }
            if (!canEditLocal) {
                if (/(^|[\\/])imported\.zip$/i.test(path)) setRawWorkspacePath(path);
                else {
                    ws.notify('error', uiText("请从存档库选择完整备份，再使用匹配的编辑器打开"));
                    openSaves();
                }
                return;
            }
            const gameId = resolveGameId(requestedGameId);
            const result = await ws.openByPath(path);
            if (!result) return;
            recentSaves.add(result, gameId);
            setOpenedGameId(gameId);
            navigate({name: 'editor', gameId});
        },
        [backupsState.backups, canEditLocal, navigate, openSaves, recentSaves, resolveGameId, ws],
    );

    const openRecentAndEdit = useCallback(
        (entry: (typeof recentSaves.recent)[number]) => openImportedAndEdit(entry.path, entry.gameId),
        [openImportedAndEdit],
    );

    const openBackupAndEdit = useCallback(
        async (backup: PS5Backup) => {
            if (
                backup.hasWorkspace ||
                backup.workspacePath ||
                (backup.hasImported &&
                    (backup.raw ||
                        !canEditLocal ||
                        modules.catalog.some((m) => matchesTitle(m, backup.titleId))))
            ) {
                setRawWorkspacePath(backup.workspacePath || backup.downloadDir);
                return;
            }
            if (!backup.hasImported || !backup.importedPath) {
                ws.notify('error', uiText("请在存档库中选择这份备份，点击「解密存档」生成可编辑副本"));
                return;
            }
            await openImportedAndEdit(backup.importedPath, backup.gameId);
        },
        [openImportedAndEdit, canEditLocal, modules.catalog, ws],
    );

    const continueEditing = useCallback(() => {
        if (opened) navigate({name: 'editor', gameId: openedModule.id});
    }, [navigate, opened, openedModule.id]);

    const openWorkspaceForModule = useCallback(
        (requestedGameId?: string) => {
            const gameId =
                moduleById(requestedGameId)?.id || routeGameId || openedGameId || defaultModule().id;
            setLastWorkspaceTab('overview');
            navigate({name: 'workspace', gameId, tab: 'overview'});
        },
        [navigate, openedGameId, routeGameId],
    );

    const backToWorkspace = useCallback(() => {
        const gameId = route.name === 'editor' ? route.gameId : openedGameId;
        navigate({name: 'workspace', gameId, tab: lastWorkspaceTab});
    }, [lastWorkspaceTab, navigate, openedGameId, route]);

    const openSection = useCallback(
        (section: string) => {
            if (!opened) return;
            ws.selectSection(section);
            const gameId = route.name === 'workspace' ? route.gameId : openedGameId;
            navigate({name: 'editor', gameId});
        },
        [navigate, opened, openedGameId, route, ws],
    );

    const handleWorkspaceTabChange = useCallback(
        (tab: WorkspaceTab) => {
            if (route.name !== 'workspace') return;
            setLastWorkspaceTab(tab);
            navigate({name: 'workspace', gameId: route.gameId, tab}, {replace: true});
        },
        [navigate, route],
    );

    const openEditorFromLibrary = useCallback(
        (gameId: string) => {
            const target = moduleById(gameId)?.id || defaultModule().id;
            if (opened && openedGameId === target) {
                navigate({name: 'editor', gameId: target});
                return;
            }
            void openSaveAndEdit(target);
        },
        [navigate, openSaveAndEdit, opened, openedGameId],
    );

    /* ---------- global search ---------- */

    const searchEntries = useMemo<SearchEntry[]>(() => {
        const entries: SearchEntry[] = [];
        const currentGameId = routeGameId || openedGameId;
        const currentModule = moduleById(currentGameId) || defaultModule();
        const currentPlatform = currentModule.platforms[0] || DEFAULT_LIBRARY_PLATFORM;
        const currentFormats = moduleFormats(currentModule);

        const command = (
            id: string,
            title: string,
            subtitle: string,
            icon: SearchEntry['icon'],
            run: () => void | Promise<void>,
            keywords: string[] = [],
        ) => {
            entries.push({
                id: `command:${id}`,
                group: uiText("命令"),
                title,
                subtitle,
                icon,
                keywords,
                run,
            });
        };

        command('workbench', uiText("工作台"), uiText("返回存档工作台总览"), 'home', () => navigate({name: 'workbench'}), [
            'home',
            'workbench',
            uiText("首页"),
        ]);
        command(
            'library',
            uiText("游戏库"),
            uiText("浏览游戏、存档和编辑器"),
            'gamepad',
            () => openLibrary(currentPlatform),
            ['games', 'library', currentModule.shortName, currentModule.name],
        );
        command('saves', uiText("存档库"), uiText("本机最近打开与 PS5 备份"), 'folder', openSaves, [
            'saves',
            'backup',
            uiText("备份"),
        ]);
        if (pcSavesEnabled) command('pc', uiText("PC 存档"), uiText("本地存档备份、替换与模块副本"), 'monitor',
            () => navigate({name: 'pc'}), ['PC', 'GTA6', 'GTA VI', 'SARC', 'backup']);
        command('devices', uiText("设备"), uiText("PS5 配对、读取与传输"), 'console', openDevices, [
            'ps5',
            'device',
            uiText("配对"),
            uiText("传输"),
        ]);
        command('account', uiText("用户中心"), uiText("账号资料和我的分享"), 'user', () => navigate({name: 'account'}), [
            uiText("账号"),
            uiText("个人资料"),
        ]);
        command(
            'community',
            uiText("存档分享"),
            uiText("下载社区存档或分享自己的存档"),
            'share',
            () => navigate({name: 'community'}),
            [uiText("分享"), uiText("社区")],
        );
        command('updates', uiText("软件更新"), uiText("检查版本和安装更新"), 'download', () => navigate({name: 'updates'}), [
            uiText("升级"),
            uiText("版本"),
        ]);
        command('client-logs', uiText("客户端日志"), uiText("查看、筛选和导出诊断记录"), 'file',
            () => setLogsOpen(true), [uiText("日志"), 'logs', uiText("诊断"), uiText("排查")]);
        command('themes', uiText("主题商店"), uiText("浏览、预览和安装主题"), 'settings', () => navigate({name:'themes'}), [
            'theme', 'appearance', 'skin', '主题', '壁纸', '皮肤',
        ]);
        command('settings', uiText("设置"), uiText("主题、存储和桌面偏好"), 'settings', () => navigate({name: 'settings'}), [
            'settings',
            uiText("主题"),
            uiText("存储"),
        ]);
        if (ws.bridged && canEditLocal && !ws.busyOpen) {
            command(
                'open',
                uiText("打开存档"),
                currentFormats ? `${uiText("从 ")}${currentFormats}${uiText(" 导入并编辑")}` : uiText("从存档文件导入并编辑"),
                'file',
                () => openSaveAndEdit(currentGameId),
                ['open', 'import', uiText("打开文件"), uiText("存档"), ...(currentModule.saveExtensions || [])],
            );
        }
        if (opened) {
            command(
                'continue',
                uiText("继续编辑当前存档"),
                `${opened.name} · ${opened.sections.length}${uiText(" 个编辑分类")}`,
                'pencil',
                continueEditing,
                ['continue', 'editor', uiText("继续"), opened.name],
            );
            command(
                'workspace',
                uiText("打开游戏工作区"),
                `${currentModule.shortName}${uiText(" · 存档与分类概览")}`,
                'layers',
                () => openWorkspaceForModule(currentModule.id),
                ['workspace', uiText("工作区"), currentModule.shortName, currentModule.name],
            );
        }
        command('docs', uiText("模块安装与使用指南"), uiText("安装编辑器、选择存档与开发接入说明"), 'code', openModuleGuide, [
            'docs',
            'module',
            uiText("模块"),
            uiText("接入"),
        ]);
        command(
            'theme',
            uiText("切换主题"),
            `${uiText("当前：")}${theme.label}${uiText("，切换为")}${theme.nextLabel}`,
            theme.resolved === 'dark' ? 'sun' : 'moon',
            theme.cycle,
            ['theme', 'dark', 'light', uiText("深色"), uiText("浅色"), uiText("主题")],
        );

        for (const game of library.games) {
            const item = game.current;
            entries.push({
                id: 'library:' + game.id,
                group: uiText("游戏"),
                title: item.name,
                icon: 'gamepad',
                subtitle:
                    item.platform.toUpperCase() +
                    ' · ' +
                    item.titleId +
                    ' · ' +
                    item.backups.length +
                    uiText(" 份备份"),
                keywords: game.editions.flatMap((e) => [e.titleId, e.alias, e.name, e.platform]),
                run: () => navigate({name: 'library', platform: 'all', game: item.key}),
            });
        }
        for (const item of modules.catalog.filter((entry) => entry.compatible)) {
            entries.push({
                id: `module:${item.id}`,
                group: uiText("模块"),
                title: item.name,
                subtitle: `${item.platforms.join(' / ').toUpperCase()} · ${item.kind === 'external' ? uiText("外部编辑器") : uiText("内置编辑器")}`,
                icon: 'gamepad',
                keywords: [
                    item.shortName,
                    item.subtitle || '',
                    item.description || '',
                    item.id,
                    ...item.platforms,
                    `${item.categoryCount}${uiText(" 个分类")}`,
                ],
                run: () =>
                    item.kind === 'external'
                        ? launchExternalModule(item.id)
                        : openWorkspaceForModule(item.id),
            });
        }

        if (opened) {
            for (const item of opened.slots) {
                const raw = slotRawName(item);
                const declared = slotLabelForModule(currentModule, raw);
                const name =
                    slotDisplayNameForModule(currentModule, item) || declared || item.name || item.file;
                const progress = slotProgressText(item.progress);
                const rawDetail = raw && raw !== name ? raw : '';
                entries.push({
                    id: `slot:${item.file}`,
                    group: uiText("当前存档槽"),
                    title: `${name}${item.file === slot ? uiText("（当前）") : ''}`,
                    subtitle: [rawDetail, progress, opened.name].filter(Boolean).join(' · '),
                    icon: 'file',
                    keywords: [
                        name,
                        declared,
                        raw,
                        item.label || '',
                        item.inner || '',
                        item.name || '',
                        item.file,
                        item.progress || '',
                        item.saveTitle || '',
                    ],
                    run: () => {
                        ws.switchSlot(item.file);
                        navigate({name: 'editor', gameId: currentModule.id});
                    },
                });
            }

            const groupBySection = new Map<string, string>();
            for (const group of opened.groups) {
                for (const section of group.sections) groupBySection.set(section, group.zh || group.id);
            }
            for (const item of opened.sections) {
                const groupLabel = groupBySection.get(item.id) || uiText('编辑分类');
                entries.push({
                    id: `section:${item.id}`,
                    group: uiText("编辑分类"),
                    title: item.zh || item.id,
                    subtitle: [groupLabel, item.en, item.id === sectionId ? uiText("当前分类") : '']
                        .filter(Boolean)
                        .join(' · '),
                    icon: 'sliders',
                    keywords: [item.id, item.zh || '', item.en || '', groupLabel],
                    run: () => {
                        ws.selectSection(item.id);
                        navigate({name: 'editor', gameId: currentModule.id});
                    },
                });
            }
        }

        for (const item of recentSaves.recent) {
            entries.push({
                id: `recent:${item.path}`,
                group: uiText("最近打开"),
                title: item.primaryLabel || item.name,
                subtitle: [
                    item.editorName || moduleShortName(item.gameId),
                    item.slotCount ? `${item.slotCount}${uiText(" 个存档槽")}` : '',
                    item.primaryProgress,
                    item.name,
                ]
                    .filter(Boolean)
                    .join(' · '),
                icon: 'history',
                keywords: [
                    item.name,
                    item.path,
                    item.format || '',
                    item.primaryLabel || '',
                    item.primaryProgress || '',
                    item.gameId,
                ],
                run: () => openRecentAndEdit(item),
            });
        }

        for (const item of backupsState.backups) {
            const backupModule = moduleById(item.gameId) || defaultModule();
            const slotLabels = Array.from(
                new Set(
                    item.slots
                        .map((slotInfo) =>
                            slotDisplayNameForModule(backupModule, {
                                file: slotInfo.name,
                                label: slotInfo.label,
                            }),
                        )
                        .filter(Boolean),
                ),
            );
            entries.push({
                id: `backup:${item.id}`,
                group: uiText("PS5 备份"),
                title: item.titleName || uiText('PS5 存档'),
                subtitle: [
                    item.ownerName || item.owner || uiText('未知用户'),
                    item.timestamp,
                    `${item.slotCount}${uiText(" 个存档槽")}`,
                    item.hasImported ? '' : uiText("无导入包"),
                    slotLabels.length > 0 ? `${uiText("槽位：")}${slotLabels.slice(0, 4).join('、')}` : '',
                    item.slots.map((slotInfo) => slotInfo.progress).filter(Boolean).slice(0, 3).join('、'),
                ]
                    .filter(Boolean)
                    .join(' · '),
                icon: 'folder',
                disabled: !item.hasImported,
                keywords: [
                    item.titleName,
                    item.titleId,
                    item.ownerName || '',
                    item.owner || '',
                    item.timestamp,
                    item.hostName,
                    item.gameId,
                    item.downloadDir,
                    item.hasImported ? uiText("已导入") : uiText("无导入包"),
                    ...slotLabels,
                    ...item.slots.map((slotInfo) => slotInfo.name).filter(Boolean),
                    ...item.slots.map((slotInfo) => slotInfo.progress || '').filter(Boolean),
                ],
                run: () => openBackupAndEdit(item),
            });
        }

        return entries;
    }, [
        locale,
        backupsState.backups,
        canEditLocal,
        modules.catalog,
        launchExternalModule,
        library.games,
        openModuleGuide,
        continueEditing,
        navigate,
        openBackupAndEdit,
        openDevices,
        openLibrary,
        openRecentAndEdit,
        openSaveAndEdit,
        openSaves,
        openWorkspaceForModule,
        opened,
        openedGameId,
        recentSaves.recent,
        routeGameId,
        sectionId,
        slot,
        theme.cycle,
        theme.label,
        theme.nextLabel,
        theme.resolved,
        ws,
    ]);

    /* ---------- global shortcuts ---------- */

    useEffect(() => {
        if (booting) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (document.querySelector('.pairing-overlay, .overlay, dialog[open]')) return;
            if (event.defaultPrevented || event.isComposing || !hasShortcutModifier(event)) return;
            const key = event.key.toLowerCase();
            const typing = editingText(event.target);
            if (isMac && typing) return;

            const prefs = preferences();
            if (!event.shiftKey && (key === prefs.modules || key === prefs.tasks)) {
                event.preventDefault();
                if (key === prefs.modules) showManager(true);
                else window.dispatchEvent(new Event('xc:tasks'));
                return;
            }
            if (key === prefs.search && !event.shiftKey) {
                event.preventDefault();
                setSearchOpen((previous) => !previous);
                return;
            }
            if (searchOpen) return;
            if (key === 'o' && !event.shiftKey) {
                if (ws.dialog) return;
                event.preventDefault();
                if (ws.bridged && !ws.busyOpen) {
                    void openSaveAndEdit(gameIdForRoute(route) || openedGameId);
                }
                return;
            }
            if (key === 'z' && !event.shiftKey) {
                if (ws.dialog || route.name !== 'editor' || typing) return;
                event.preventDefault();
                void ws.undoLast();
            }
            if (key === 'z' && event.shiftKey) {
                if (ws.dialog || route.name !== 'editor' || typing) return;
                event.preventDefault();
                void ws.redoLast();
            }
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [booting, openSaveAndEdit, openedGameId, route, searchOpen, ws]);

    /* ---------- breadcrumbs ---------- */

    const crumbs = useMemo<Crumb[]>(() => {
        switch (route.name) {
            case 'workbench':
                return [{label: uiText("工作台")}];
            case 'library':
                return [{label: route.view === 'store' ? uiText("模块商店") : uiText("游戏库")}];
            case 'saves':
                return [{label: uiText("存档库")}];
            case 'pc':
                return [{label: uiText("PC 存档")}];
            case 'guided-save':
                return [{label: uiText('引导式存档')}];
            case 'devices':
                return [{label: uiText("设备")}];
            case 'account':
                return [{label: uiText("用户中心")}];
            case 'updates':
                return [{label: uiText("软件更新")}];
            case 'community':
                return [{label: uiText("存档分享")}];
            case 'themes':
                return [{label: uiText("主题商店")}];
            case 'settings':
                return [{label: uiText("设置")}];
            case 'module-editor':
                return [
                    {label: uiText("游戏库"), onClick: () => openLibrary(DEFAULT_LIBRARY_PLATFORM)},
                    {label: activeModuleUI?.name || uiText('编辑器')},
                ];
            case 'workspace': {
                const module = moduleById(route.gameId) || defaultModule();
                const platform = module.platforms[0] || 'ps5';
                return [{label: uiText("游戏库"), onClick: () => openLibrary(platform)}, {label: module.shortName}];
            }
            case 'editor': {
                const module = moduleById(route.gameId) || openedModule;
                const platform = module.platforms[0] || 'ps5';
                return [
                    {label: uiText("游戏库"), onClick: () => openLibrary(platform)},
                    {
                        label: module.shortName,
                        onClick: () =>
                            navigate({name: 'workspace', gameId: module.id, tab: lastWorkspaceTab}),
                    },
                    {label: activeSection?.zh || uiText('编辑器')},
                ];
            }
        }
    }, [locale, activeSection?.zh, activeModuleUI?.name, lastWorkspaceTab, navigate, openLibrary, openedModule, route]);

    const showGlobalError = Boolean(ws.error) && route.name !== 'editor';
    const activePage = route.name === 'editor' || route.name === 'module-editor' ? 'editor' : 'page';

    if (booting) {
        return <LoginSplash />;
    }

    const renderPage = () => {
        switch (route.name) {
            case 'module-editor':
                return null; // Persistent module pages are mounted beside this page below.
            case 'workbench':
                return (
                    <WorkbenchPage
                        onOpenPC={() => navigate({name: 'pc'})}
                        catalog={modules.catalog}
                        onLaunchModule={(id) => void launchExternalModule(id)}
                        onOpenDocs={openModuleGuide}
                        bridged={ws.bridged}
                        busyOpen={ws.busyOpen}
                        opened={opened}
                        activeSlot={activeSlot}
                        activeGameId={openedGameId}
                        recent={recentSaves.recent}
                        onOpen={() => void openSaveAndEdit(openedGameId)}
                        onOpenRecent={(entry) => void openRecentAndEdit(entry)}
                        onOpenGame={(gameId) => void openSaveAndEdit(gameId)}
                        onOpenBackup={(backup) => void openBackupAndEdit(backup)}
                        onContinue={continueEditing}
                        onOpenWorkspace={(gameId) => openWorkspaceForModule(gameId)}
                        onOpenLibrary={() => openLibrary(DEFAULT_LIBRARY_PLATFORM)}
                        onOpenStore={() => navigate({name: 'library', view: 'store', platform: 'all'})}
                        onOpenSettings={() => navigate({name: 'settings'})}
                        onOpenSaves={openSaves}
                        onOpenDevices={openDevices}
                    />
                );
            case 'library':
                return (
                    <GameLibraryPage
                        onPC={() => navigate({name: 'pc'})}
                        key={route.view + ':' + (route.module || '') + ':' + appLinkRevision}
                        view={route.view}
                        storeModule={route.module}
                        onClearStoreModule={() => navigate({name:'library',view:'store',platform:'all'}, {replace:true})}
                        library={library}
                        selected={route.game}
                        catalog={modules.catalog}
                        loading={modules.loading || backupsState.loading}
                        catalogError={modules.error || backupsState.error}
                        onRefresh={() => {
                            void modules.refresh();
                            void backupsState.refresh();
                        }}
                        onOpenDocs={openModuleGuide}
                        onOpenDevices={openDevices}
                        bridged={ws.bridged}
                        busyOpen={ws.busyOpen}
                        revision={shareRevision}
                        platform={libraryPlatform}
                        onSaveFlow={setSaveFlow}
                        onStore={(game) =>
                            navigate({
                                name: 'library',
                                view: 'store',
                                platform: game ? game.split(':')[0] : 'all',
                                game: game?.split(':')[1],
                            })
                        }
                        onSelectGame={(game) =>
                            navigate(
                                {
                                    name: 'library',
                                    platform:
                                        game && !game.startsWith(libraryPlatform + ':')
                                            ? 'all'
                                            : libraryPlatform,
                                    game,
                                },
                                {replace: true},
                            )
                        }
                        onPlatformChange={(platform) =>
                            navigate({name: 'library', platform, view: route.view}, {replace: true})
                        }
                        onOpenBackup={(b) => void openBackupAndEdit(b)}
                        onOpenWorkspace={openWorkspaceForModule}
                        onLaunchExternalModule={(id, title) => void launchExternalModule(id, title)}
                        onStopExternalModule={(id) => void stopExternalModule(id)}
                    />
                );
            case 'pc':
                return <PCSavePage key={route.module} bridged={ws.bridged} catalog={modules.catalog}
                    share={pcShare} onShare={setPCShare}
                    onCommunity={() => navigate({name:'community', pc:true})}
                    preferred={route.module} onRefresh={modules.refresh}
                    onStore={() => navigate({name:'library',view:'store',platform:'pc',game:'GTA6'})}
                    onStandalone={id => void launchExternalModule(id, undefined, true)}
                    onStop={stopExternalModule}/>;
            case 'saves':
                return (
                    <SavesPage
                        initialHost={route.host}
                        initialLegacyHost={route.legacyHost}
                        editors={modules.catalog.filter(entry=>entry.kind==='external')}
                        onRefreshEditors={modules.refresh}
                        onEditorLaunched={recentSaves.addWorkspace}
                        onScopeChange={host => navigate({name:'saves',...(host?{host}:{})},{replace:true})}
                        onReplace={(b) => setSaveFlow({mode: 'local', path: b.downloadDir, intent: 'use'})}
                        onImportPS5={(backup) => {
                            const plan=libraryPS5ReturnPlan(backup);
                            if(plan.mode==='return')setLibraryReturnPath(plan.path);
                            else setSaveFlow({mode:'local',path:plan.path,intent:'ps5',targetHostId:backup.hostId});
                        }}
                        canEditLocal={canEditLocal}
                        onOpenDevices={openDevices}
                        recent={recentSaves.recent}
                        bridged={ws.bridged}
                        busyOpen={ws.busyOpen}
                        onOpen={() => void openSaveAndEdit(openedGameId)}
                        onOpenRecent={(entry) => void openRecentAndEdit(entry)}
                        onOpenBackup={openBackupAndEdit}
                        onRemoveRecent={recentSaves.remove}
                    />
                );
            case 'guided-save':
                return <GuidedSavePage bridged={ws.bridged}/>;
            case 'devices':
                return (
                    <DevicesPage
                        initialHostId={route.host}
                        bridged={ws.bridged}
                        onNavigate={navigate}
                        onOpenImported={(path) => void openImportedAndEdit(path, openedGameId)}
                        onOpenRawWorkspace={(path) => {
                            setAutoReturnPS5(false);
                            setRawWorkspacePath(path);
                        }}
                    />
                );
            case 'account':
                return (
                    <AccountCenter
                        status={account.status}
                        meta={ws.meta}
                        backups={backupsState.backups.length}
                        modules={installedCount(modules.catalog)}
                        navigate={handleRailSelect}
                        refresh={account.refresh}
                        logout={async () => (await allowModuleExit()) && account.logout()}
                        bridged={ws.bridged}
                        revision={shareRevision}
                        open={setSaveFlow}
                    />
                );
            case 'community':
                return (
                    <SaveCommunity
                        key={'community:' + (route.pc ? 'pc' : route.save || '') + ':' + appLinkRevision}
                        initialPC={route.pc}
                        selectedSave={route.save}
                        clearSelectedSave={() => navigate({name: 'community'})}
                        onAddGame={(titleId, name) => {
                            library.add({platform: 'ps5', titleId, name});
                            navigate({name: 'library', game: 'ps5:' + titleId.toUpperCase()});
                        }}
                        bridged={ws.bridged}
                        revision={shareRevision}
                        open={setSaveFlow}
                    />
                );
            case 'updates':
                return <UpdatesPage meta={ws.meta} bridged={ws.bridged} pending={ws.pendingCount} />;
            case 'themes':
                return <VueView component={ThemeStore} value={{
                    language: locale, plugins: getThemes(),
                    onManage: () => navigate({name:'settings'}),
                    onCustomize: (loaded:StoreTheme) => {
                        queueThemeDraft(copyDraft(loaded, locale));
                        navigate({name:'settings'});
                    },
                    onSubmit: () => void openLink(website + '/submit?tab=themes', ws.bridged)
                        .catch(err => ws.notify('error', cleanError(err))),
                }}/>;
            case 'settings':
                return (
                    <SettingsPage
                        openThemeStore={() => navigate({name:'themes'})}
                        showThemeTrial={() => navigate({name:'workbench'})}
                        pendingEdits={ws.pendingCount}
                        meta={ws.meta}
                        bridged={ws.bridged}
                        bridgeChecked={ws.bridgeChecked}
                        theme={theme}
                        serviceNodeSelected={serviceNodes.selected}
                        serviceNodeReport={serviceNodes.report}
                        serviceNodeLoading={serviceNodes.loading}
                        onOpenServiceNodes={serviceNodes.openChooser}
                    />
                );
            case 'workspace':
                return (
                    <GameWorkspacePage
                        module={routeModule}
                        tab={workspaceTab}
                        onTabChange={handleWorkspaceTabChange}
                        opened={opened}
                        activeSlot={activeSlot}
                        recent={recentSaves.recent}
                        bridged={ws.bridged}
                        busyOpen={ws.busyOpen}
                        exporting={ws.exporting}
                        pendingCount={ws.pendingCount}
                        onOpen={() => void openSaveAndEdit(routeModule.id)}
                        onOpenRecent={(entry) => void openRecentAndEdit(entry)}
                        onOpenBackup={(backup) => void openBackupAndEdit(backup)}
                        onContinue={continueEditing}
                        onOpenSection={openSection}
                        onExport={() => void ws.exportSave()}
                        onOpenLibrary={() => openLibrary(routeModule.platforms[0] || 'ps5')}
                        onOpenDocs={openModuleGuide}
                    />
                );
            case 'editor':
                return opened ? (
                    <EditorPage
                        ws={ws}
                        module={routeModule}
                        gameLabel={routeModule.shortName}
                        onBackToWorkspace={backToWorkspace}
                        onOpenAnother={() => void openSaveAndEdit(routeModule.id)}
                    />
                ) : null;
        }
    };

    return (
        <AccountAccess account={account} enabled={ws.bridged}>
            <ModuleTransferProvider
                enabled={ws.bridged}
                onModuleInstalled={modules.refresh}
                currentVersion={ws.meta?.version}
            >
                <UpdateHint open={() => navigate({name: 'updates'})} />
                {themeState.trial && route.name === 'workbench' && <div className="theme-trial" role="status">
                    <span>{locale === 'en' ? 'Previewing' : '正在试用'} · {themeState.trial}</span>
                    <button type="button" onClick={() => {stopThemeTrial(); navigate({name:'settings'});}}>
                        {locale === 'en' ? 'Back to editor' : '返回编辑'}
                    </button>
                </div>}
                <UpdateGate
                    workspace={ws}
                    running={modules.catalog.filter((m) => m.running).map((m) => m.id)}
                    stop={stopExternalModule}
                />
                <ArtworkCatalogContext.Provider value={modules.catalog}>
                <GameIconContext.Provider value={gameIcons}>
                    <div className="app-frame">
                        <AppRail
                            bridged={ws.bridged}
                            route={route}
                            onSelect={handleRailSelect}
                            user={account.status?.signedIn ? account.status.user : null}
                            onOpenStore={() => navigate({name: 'library', view: 'store', platform: 'all'})}
                            onOpenDocs={openModuleGuide}
                            gameCount={library.games.length}
                            backupCount={backupsState.backups.length}
                            ps5Connected={ps5Connected}
                        />
                        <div className="app-body">
                            <ContextMenus />
                            {logsOpen && <ClientLogs bridged={ws.bridged} close={() => setLogsOpen(false)}/>}
                            {manager && (
                                <ModuleManager
                                    onPC={() => {showManager(false); navigate({name: 'pc'});}}
                                    catalog={modules.catalog}
                                    bridged={ws.bridged}
                                    refresh={modules.refresh}
                                    close={() => showManager(false)}
                                    launch={(id) => {
                                        showManager(false);
                                        void launchExternalModule(id);
                                    }}
                                    store={() => {
                                        showManager(false);
                                        navigate({name: 'library', view: 'store', platform: 'all'});
                                    }}
                                />
                            )}
                            <StudioTopbar
                                tasks={
                                    <TaskCenter
                                        key={account.status?.user?.id}
                                        user={account.status?.user?.id || 'local'}
                                        enabled={ws.bridged}
                                        go={(name) => navigate({name})}
                                    />
                                }
                                crumbs={crumbs}
                                onOpenSearch={() => setSearchOpen(true)}
                                theme={theme}
                                                                bridged={ws.bridged}
                            />

                            <ModuleWorkspaceTabs sessions={moduleUI.sessions} route={route} onOpen={openModuleEditor}/>

                            <ModuleTransferBanner
                                onOpenModules={() =>
                                    navigate({name: 'library', view: 'store', platform: 'all'})
                                }
                                onOpenUpdates={() => navigate({name: 'updates'})}
                            />

                            {!ws.bridged && ws.bridgeChecked && (
                                <div className="studio-banner">
                                    <Callout tone="warn" icon="monitor" title={uiText("当前是浏览器预览")}>
                                        {uiText("本地引擎不可用，打开存档与编辑功能已停用。请运行xcsave 客户端 体验完整功能。")}</Callout>
                                </div>
                            )}

                            {showGlobalError && (
                                <div className="studio-banner">
                                    <Callout tone="danger" title={uiText("操作没有完成")} onDismiss={ws.dismissError}>
                                        {updateDownloadFailureText(cleanError(ws.error))}
                                        {isUpdateDownloadFailure(ws.error)&&<UpdateDownloadHelp bridged={ws.bridged}/>}
                                    </Callout>
                                </div>
                            )}

                            <div className={`app-content ${activePage === 'editor' ? 'is-editor' : ''}`}>
                                {route.name !== 'settings' && <MobileAccessNotice bridged={ws.bridged}/>}
                                {renderPage()}
                                <ModuleUIHost
                                    browserSession={moduleBrowserSession}
                                    onBrowserClose={()=>setModuleBrowserSession('')}
                                    sessions={moduleUI.sessions}
                                    route={route}
                                    loading={moduleUI.loading}
                                    loadError={moduleUI.error}
                                    onChanged={modules.refresh}
                                    onBack={() => navigate(editorOrigin.current)}
                                />
                            </div>
                        </div>

                        {ws.dialog && (
                            <ActionDialog
                                state={ws.dialog}
                                onClose={ws.closeDialog}
                                onSubmit={() => void ws.submitDialog()}
                                onChange={ws.updateDialogValue}
                            />
                        )}

                        {picker && (
                            <ModuleBackupPicker
                                key={picker.id}
                                module={picker}
                                onPC={supportsPCSave(picker) ? () => {
                                    setPickerId('');
                                    navigate({name: 'pc', module: picker.id});
                                } : undefined}
                                titleId={pickerTitle}
                                onStandalone={() => {
                                    setPickerId('');
                                    void launchExternalModule(picker.id, undefined, true);
                                }}
                                backups={backupsState.backups}
                                loading={backupsState.loading}
                                error={backupsState.error}
                                onRefresh={backupsState.refresh}
                                onSelect={launchWithBackup}
                                onCancel={() => setPickerId('')}
                                onDownload={() => {
                                    setPickerId('');
                                    openDevices();
                                }}
                            />
                        )}
                        {saveFlow && (
                            <SaveDialog
                                flow={saveFlow}
                                onPC={pcSavesEnabled ? source => {
                                    setSaveFlow(null);
                                    setRawWorkspacePath('');
                                    setPCShare(source);
                                    navigate({name: 'pc'});
                                } : undefined}
                                backups={backupsState.backups}
                                close={() => setSaveFlow(null)}
                                connectPS5={selection => {
                                    if (pendingReplacement) void backend.closeSaveSource(pendingReplacement.source.id);
                                    setPendingReplacement({...selection,requestId:++importRequestSequence.current});
                                    setSaveFlow(null);
                                    setRawWorkspacePath('');
                                }}
                                workspace={(dir) => {
                                    setSaveFlow(null);
                                    setRawWorkspacePath(dir);
                                }}
                                published={(item) => {
                                    setRawWorkspacePath('');
                                    setSaveFlow(null);
                                    setShareRevision((n) => n + 1);
                                    navigate({name: 'account'});
                                    ws.notify('ok', uiText(item?.status === 'approved' ? "存档分享已公开，可在我的分享中查看" : "分享已提交，可在我的分享中查看状态"));
                                }}
                            />
                        )}
                        {pendingReplacement&&<PS5ImportDialog key={pendingReplacement.requestId} selection={pendingReplacement} bridged={ws.bridged} onClose={()=>{
                            void backend.closeSaveSource(pendingReplacement.source.id);
                            setPendingReplacement(null);
                            void backupsState.refresh();
                        }}/>}
                        {libraryReturnPath&&<UploadDialog open packPath={libraryReturnPath} onNotice={ws.notify} onClose={()=>{setLibraryReturnPath('');void backupsState.refresh();}}/>}
                        <RawWorkspaceDialog
                            onReplace={(localOnly) => setSaveFlow({mode: 'local', path: rawWorkspacePath, intent: localOnly ? 'ps5' : 'replace'})}
                            onLaunched={recentSaves.addWorkspace}
                            modules={modules.catalog.filter((entry) => entry.kind === 'external')}
                            onRefreshModules={modules.refresh}
                            open={Boolean(rawWorkspacePath)}
                            workspacePath={rawWorkspacePath}
                            autoReturn={autoReturnPS5}
                            onAutoReturnConsumed={() => setAutoReturnPS5(false)}
                            onClose={() => {
                                setRawWorkspacePath('');
                                setAutoReturnPS5(false);
                                void backupsState.refresh();
                            }}
                            onNotice={ws.notify}
                        />

                        {guideOpen && (
                            <Suspense fallback={null}>
                                <ModuleGuideDialog
                                    open
                                    bridged={ws.bridged}
                                    onClose={() => setGuideOpen(false)}
                                    onNotice={ws.notify}
                                />
                            </Suspense>
                        )}
                        <Toast key={ws.toast?.id ?? 'none'} toast={ws.toast} onDismiss={ws.dismissToast} />
                        <GlobalSearch
                            open={searchOpen}
                            entries={searchEntries}
                            onClose={() => setSearchOpen(false)}
                        />
                    </div>
                </GameIconContext.Provider>
                </ArtworkCatalogContext.Provider>
            </ModuleTransferProvider>
            {serviceNodes.open && (
                <ServiceNodeDialog
                    report={serviceNodes.report}
                    loading={serviceNodes.loading}
                    selecting={serviceNodes.selecting}
                    error={serviceNodes.error}
                    onChoose={(id) => void serviceNodes.choose(id)}
                    onSkip={serviceNodes.skip}
                    onRetry={() => void serviceNodes.probe()}
                />
            )}
        </AccountAccess>
    );
}

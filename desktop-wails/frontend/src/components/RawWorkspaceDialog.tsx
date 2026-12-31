import {uiText} from '../i18n';
import {systemVersion} from '../lib/format';
import {useCallback, useEffect, useId, useRef, useState} from 'react';
import {matchesTitle} from '../game-modules/workspaces';
import {backend} from '../api';
import {cleanError, relativeTime} from '../lib/format';
import type {ExternalModuleInfo, RawWorkspaceManifest} from '../types';
import {UploadDialog} from './UploadDialog';
import {Icon} from './Icon';

export function RawWorkspaceDialog({
    open,
    workspacePath,
    onClose,
    onNotice,
    modules,
    onRefreshModules,
    onReplace,
    onLaunched,
    autoReturn,
    onAutoReturnConsumed,
    inline=false,
    editorOnly=false,
    expectedTitleId,
    expectedOwner,
    expectedHostId,
}: {
    open: boolean;
    workspacePath: string;
    onClose: () => void;
    onNotice?: (kind: 'ok' | 'error', text: string) => void;
    modules: ExternalModuleInfo[];
    onRefreshModules: () => Promise<void>;
    onReplace:(localOnly: boolean)=>void;
    onLaunched: (workspace: RawWorkspaceManifest, module: ExternalModuleInfo) => void;
    autoReturn?: boolean;
    onAutoReturnConsumed?: () => void;
    inline?:boolean;
    editorOnly?:boolean;
    expectedTitleId?:string;
    expectedOwner?:string;
    expectedHostId?:string;
}) {
    const headingId=useId();
    const [manifest, setManifest] = useState<RawWorkspaceManifest | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [uploadOpen, setUploadOpen] = useState(false);
    const [openingFolder, setOpeningFolder] = useState(false);
    const [launchingId, setLaunchingId] = useState('');
    const loadSequence = useRef(0);

    const load = useCallback(async () => {
        if (!open || !workspacePath) return;
        const ticket = ++loadSequence.current;
        setLoading(true);
        setError('');
        setManifest(null);
        try {
            const next = await (editorOnly?backend.ps5ExistingRawWorkspace(workspacePath):backend.ps5RawWorkspace(workspacePath));
            if(editorOnly){
                const same=(left:string,right:string)=>left.trim().toLowerCase()===right.trim().toLowerCase();
                if(!next.id||(expectedTitleId&&expectedTitleId.toUpperCase()!=='UNKNOWN'&&!next.titles.some(title=>same(title.titleId,expectedTitleId)))||
                    (expectedOwner&&next.owner&&!same(next.owner,expectedOwner))||(expectedHostId&&next.hostId&&!same(next.hostId,expectedHostId)))throw new Error(uiText('工作区与所选备份不匹配，请返回重新选择。'));
            }
            if (ticket === loadSequence.current) setManifest(next);
        } catch (cause) {
            if (ticket !== loadSequence.current) return;
            setError(cleanError(cause));
            setManifest(null);
        } finally {
            if (ticket === loadSequence.current) setLoading(false);
        }
    }, [open, workspacePath,editorOnly,expectedTitleId,expectedOwner,expectedHostId]);

    useEffect(() => {
        void load();
        return () => { loadSequence.current += 1; };
    }, [load]);

    useEffect(() => {
        setUploadOpen(false);
    }, [open, workspacePath]);

    useEffect(() => {
        if (editorOnly || !open || !autoReturn || !manifest || manifest.localOnly) return;
        setUploadOpen(true);
        onAutoReturnConsumed?.();
    }, [open, autoReturn, manifest, onAutoReturnConsumed,editorOnly]);

    if (!open) return null;

    const matchingModules = manifest
        ? modules.filter(module => manifest.titles.filter(title=>!editorOnly||!expectedTitleId||expectedTitleId.toUpperCase()==='UNKNOWN'||title.titleId.toUpperCase()===expectedTitleId.toUpperCase()).some(title =>
            matchesTitle(module, title.titleId) || (module.workspaceMode !== 'none' && module.platforms.includes('ps5') && !module.titleIds?.length && title.moduleId === module.id)))
        : [];

    const openFolder = async () => {
        if (!manifest) return;
        setOpeningFolder(true);
        try {
            await backend.openRawWorkspaceFolder(manifest.workspaceDir || workspacePath);
        } catch (cause) {
            onNotice?.('error', cleanError(cause));
        } finally {
            setOpeningFolder(false);
        }
    };

    const launchModule = async (moduleId: string) => {
        if (!manifest) return;
        setLaunchingId(moduleId);
        try {
            const info = await backend.launchExternalModule(moduleId, manifest.id);
            onLaunched(manifest, info);
            onNotice?.('ok', `${uiText("已启动模块：")}${info.name}`);
        } catch (cause) {
            onNotice?.('error', cleanError(cause));
        } finally {
            await onRefreshModules();
            setLaunchingId('');
        }
    };

    const stopModule = async (moduleId: string) => {
        setLaunchingId(moduleId);
        try { await backend.stopExternalModule(moduleId); }
        catch (cause) { onNotice?.('error', cleanError(cause)); }
        finally { await onRefreshModules(); setLaunchingId(''); }
    };

    return (
        <>
            <div className={inline?'raw-workspace-inline':'pairing-overlay'} role="presentation">
                <section
                    className="pairing-dialog transfer-dialog transfer-dialog-wide raw-workspace-dialog"
                    role={inline?'region':'dialog'}
                    aria-modal={inline?undefined:true}
                    aria-labelledby={headingId}
                >
                    <header className="pairing-dialog-head">
                        <span className="pairing-dialog-mark">
                            <Icon name="folder" size={24}/>
                        </span>
                        <div className="pairing-dialog-title">
                            <h2 id={headingId}>{uiText(editorOnly?'选择编辑器':'存档工作区')}</h2>
                        </div>
                        <button type="button" className="pairing-close" aria-label={uiText("关闭")} onClick={onClose}>
                            <Icon name="x" size={18}/>
                        </button>
                    </header>

                    {loading && (
                        <div className="pairing-active-status" role="status">
                            <div className="pairing-spinner" aria-hidden="true"/>
                            <p>{uiText(editorOnly?'正在读取可编辑工作区…':'正在准备可编辑副本…')}</p>
                        </div>
                    )}

                    {!loading && error && (
                        <div className="pairing-result" role="alert">
                            <span className="pairing-result-icon is-error">
                                <Icon name="alert" size={28}/>
                            </span>
                            <h3>{uiText("无法读取 Raw 工作区")}</h3>
                            <p>{error}</p>
                            <button type="button" className="btn sm" onClick={() => void load()}>
                                <Icon name="refresh" size={15}/>
                                {uiText("重试")}</button>
                        </div>
                    )}

                    {!loading && !error && manifest && (
                        <>
                            <div className="transfer-ready-banner" role="status">
                                <span className="pairing-result-icon is-success">
                                    <Icon name="folder" size={26}/>
                                </span>
                                <div>
                                    <strong>{manifest.titles.map(title => title.name || title.titleId).join('、') || uiText('存档工作区')}</strong>
                                    <p>
                                        {editorOnly?uiText('编辑器将打开这份可编辑工作区，请在其中选择同名文件。'):manifest.localOnly ? uiText("本次编辑使用本地副本，保存不会更改导入的原文件。") : uiText("本次编辑使用所选备份的副本。保存后可在这里检查修改并传回 PS5，原始备份保持不变。")}
                                    </p>
                                </div>
                            </div>

                            <div className="raw-workspace-meta">
                                <div>
                                    <span>{manifest.localOnly ? uiText("来源") : uiText("控制台用户")}</span>
                                    <strong>{manifest.ownerName || manifest.owner || uiText('未知用户')}</strong>
                                    {!manifest.localOnly && <small>ID {manifest.owner}</small>}
                                </div>
                                <div>
                                    <span>{uiText("镜像 / 游戏")}</span>
                                    <strong>{manifest.images.length} {uiText("个镜像 ·")} {manifest.titles.length} {uiText("个游戏")}</strong>
                                    <small>{manifest.createdAt ? relativeTime(manifest.createdAt * 1000) : ''}</small>
                                </div>
                                <div>
                                    <span>{manifest.localOnly ? uiText("使用方式") : uiText("从 PS5")}</span>
                                    <strong>{editorOnly?uiText('本地编辑'):manifest.localOnly ? uiText("本地编辑 / 导入到自己的 PS5") : manifest.hostName || manifest.host || 'PS5'}</strong>
                                    <small>{systemVersion(undefined,manifest.firmware)}{manifest.host ? ` · ${manifest.host}` : ''}</small>
                                </div>
                            </div>

                            <div className="transfer-section">
                                <div className="transfer-section-head">
                                    <span>{uiText("选择编辑器")}</span>
                                    <span>{matchingModules.length} {uiText("个匹配模块")}</span>
                                </div>
                                {matchingModules.length > 0 ? (
                                    <div className="transfer-title-list">
                                        {matchingModules.map((module) => (
                                            <div className="transfer-title-chip" key={module.id}>
                                                <div>
                                                    <strong>{module.name}</strong>
                                                    <small>v{module.version} · {!module.compatible ? uiText("不可用") : module.running ? uiText("运行中") : uiText("未运行")}</small>
                                                    {module.running && module.workspaceId !== manifest.id && <small>{uiText("编辑器正在运行，请先保存并停止，再关联当前存档。")}</small>}
                                                    {module.error && <small role="alert">{module.error}</small>}
                                                </div>
                                                <span>
                                                    {module.running && (module.workspaceId !== manifest.id || module.status === 'error') ? (
                                                        <button type="button" className="btn sm" disabled={launchingId !== ''} onClick={() => void stopModule(module.id)}>{uiText("已保存，停止模块")}</button>
                                                    ) : <button
                                                        type="button"
                                                        className="btn primary sm"
                                                        disabled={launchingId !== '' || !module.compatible || module.status === 'starting'}
                                                        onClick={() => void launchModule(module.id)}
                                                    >
                                                        <Icon name="monitor" size={14}/>
                                                        {launchingId === module.id
                                                            ? uiText("正在启动…")
                                                            : (module.running ? uiText("打开模块") : uiText("打开编辑器"))}
                                                    </button>}
                                                </span>
                                            </div>
                                        ))}
                                    </div>
                                ) : (
                                    <p className="transfer-empty">
                                        {editorOnly?uiText('尚未安装匹配的编辑器，请到模块商店安装后刷新。'):<>{uiText("未找到支持")} {manifest.titles.map(title => title.titleId).join("、")} {uiText("的编辑器。仍可直接导入替换单个文件，或在模块商店安装编辑器。")}</>}</p>
                                )}
                                <p className="transfer-empty">
                                    {manifest.titles.map(title => title.titleId).join(" · ")}
                                </p>
                            </div>

                            <div className="transfer-section">
                                <div className="transfer-section-head">
                                    <span>{uiText("工作区路径")}</span>
                                    <span>{uiText("本地副本")}</span>
                                </div>
                                <p className="raw-workspace-path" title={manifest.workspaceDir}>
                                    {manifest.workspaceDir || workspacePath}
                                </p>
                                {!editorOnly&&<p className="transfer-empty">
                                    {manifest.localOnly ? uiText("选择「导入到自己的 PS5」，先配对再选择目标用户。目标 PSN 账号可以不填。导入后可直接传回，不必先备份主机上的当前存档。") : uiText("请先在编辑器内保存。选择「传回 PS5」后，确认修改内容再传输。")}
                                </p>}
                            </div>

                            <div className="pairing-dialog-actions">
                                {!editorOnly&&<button type="button" className="btn" onClick={() => onReplace(!!manifest.localOnly)}><Icon name="upload" size={15}/>{manifest.localOnly ? uiText("导入到自己的 PS5") : uiText("导入替换")}</button>}
                                <button type="button" className="btn" onClick={onClose}>
                                    {uiText(inline?'返回选择':'关闭')}</button>
                                <button
                                    type="button"
                                    className="btn"
                                    disabled={openingFolder}
                                    onClick={() => void openFolder()}
                                >
                                    <Icon name="folder" size={15}/>
                                    {openingFolder ? uiText("正在打开…") : uiText("打开工作区文件夹")}
                                </button>
                                {!editorOnly&&!manifest.localOnly && <button
                                    type="button"
                                    className={`btn${matchingModules.length === 0 ? ' primary' : ''}`}
                                    disabled={!manifest.workspaceDir}
                                    onClick={() => setUploadOpen(true)}
                                >
                                    <Icon name="upload" size={15}/>
                                    {uiText("传回 PS5")}</button>}
                            </div>

                            {!editorOnly&&<UploadDialog
                                open={uploadOpen && open}
                                packPath={manifest.workspaceDir || workspacePath}
                                onClose={() => {
                                    setUploadOpen(false);
                                    void load();
                                }}
                                onNotice={onNotice}
                            />}
                        </>
                    )}
                </section>
            </div>
        </>
    );
}

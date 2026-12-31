import {uiText} from '../i18n';
import {useCallback, useEffect, useState} from 'react';
import {backend} from '../api';
import {cleanError, isCancelled} from '../lib/format';
import {Icon} from './Icon';
import type {PS5StorageSettings} from '../types';
import {usePS5Backups} from '../hooks/usePS5Backups';

/**
 * Configurable common save root. Default:
 * %USERPROFILE%\Documents\xcsave\save
 * PS5 downloads are stored under <root>\ps5\<user id>\<Title ID>\<timestamp>\.
 */
export function StorageSettingsCard({bridged}: {bridged: boolean}) {
    const {refresh: refreshBackups} = usePS5Backups();
    const [settings, setSettings] = useState<PS5StorageSettings | null>(null);
    const [value, setValue] = useState('');
    const [busy, setBusy] = useState<'load' | 'choose' | 'save' | 'reset' | null>(null);
    const [error, setError] = useState('');
    const [notice, setNotice] = useState('');

    const load = useCallback(async () => {
        if (!bridged) return;
        setBusy('load');
        setError('');
        try {
            const storage = await backend.ps5StorageSettings();
            setSettings(storage);
            setValue(storage.backupRoot);
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            setBusy(null);
        }
    }, [bridged]);

    useEffect(() => {
        void load();
    }, [load]);

    const choose = async () => {
        if (!bridged) return;
        setBusy('choose');
        setError('');
        setNotice('');
        try {
            const selected = await backend.choosePS5BackupRoot();
            if (selected) {
                setValue(selected);
                setNotice(uiText("已选择目录，点击「保存路径」后生效。"));
            }
        } catch (cause) {
            const message = cleanError(cause);
            if (!isCancelled(message)) setError(message);
        } finally {
            setBusy(null);
        }
    };

    const save = async (raw: string) => {
        if (!bridged) return;
        setBusy(raw === '' ? 'reset' : 'save');
        setError('');
        setNotice('');
        try {
            const storage = await backend.setPS5BackupRoot(raw);
            setSettings(storage);
            setValue(storage.backupRoot);
            setNotice(raw === '' ? uiText("已恢复默认存档目录。") : uiText("存档目录已保存；之后的新下载会保存到这里。"));
            await refreshBackups();
        } catch (cause) {
            setError(cleanError(cause));
        } finally {
            setBusy(null);
        }
    };

    const currentRoot = value.trim() || settings?.backupRoot;
    return (
        <section className="studio-card settings-card settings-storage-card">
            <div className="studio-section-head">
                <h2>{uiText("存档与备份目录")}</h2>
                <span>{uiText("多平台存档目录")}</span>
            </div>
            <div className="settings-hint settings-storage-hint">
                <Icon name="info" size={14}/>
                <div>
                    <p>
                        {uiText("默认备份目录为")}{' '}<code>{settings?.defaultBackupRoot || '%USERPROFILE%\\Documents\\xcsave\\save'}</code>
                    </p>
                    <p>
                        {settings?.custom ? '新下载写入当前目录，存档库显示该目录中的备份。' : '新下载保存在 xcsave；存档库同时显示 fun.xcsave 和 com.xiaohaweb.save 下已有的旧备份。'}更改目录不会移动或删除原文件。</p>
                    {settings?.legacyBackupRoots?.map(root => <p key={root}>兼容旧存档：<code>{root}</code></p>)}
                </div>
            </div>
            {!bridged ? (
                <p className="settings-hint">
                    <Icon name="info" size={14}/>
                    {uiText("浏览器预览无法修改本地目录；请在桌面应用中操作。")}</p>
            ) : (
                <>
                    <div className="settings-path-field">
                        <label htmlFor="ps5-backup-root">{uiText("存档保存目录")}</label>
                        <div className="settings-path-row">
                            <input
                                id="ps5-backup-root"
                                type="text"
                                className="settings-path-input"
                                value={value}
                                spellCheck={false}
                                disabled={busy !== null}
                                placeholder={settings?.defaultBackupRoot || '%USERPROFILE%\\Documents\\xcsave\\save'}
                                onChange={(event) => {
                                    setValue(event.target.value);
                                    setNotice('');
                                }}
                                onKeyDown={(event) => {
                                    if (event.key === 'Enter' && value.trim() && busy === null) {
                                        void save(value);
                                    }
                                }}
                            />
                            <button
                                type="button"
                                className="btn soft sm"
                                disabled={busy !== null}
                                onClick={() => void choose()}
                            >
                                <Icon name="folder-open" size={14}/>
                                {busy === 'choose' ? uiText("选择中…") : uiText("选择目录")}
                            </button>
                        </div>
                    </div>
                    <div className="settings-path-actions">
                        <button
                            type="button"
                            className="btn primary sm"
                            disabled={busy !== null || !value.trim() || value.trim() === settings?.backupRoot}
                            onClick={() => void save(value)}
                        >
                            {busy === 'save' ? uiText("正在保存…") : uiText("保存路径")}
                        </button>
                        <button
                            type="button"
                            className="btn soft sm"
                            disabled={busy !== null || settings?.custom === false}
                            onClick={() => void save('')}
                        >
                            {busy === 'reset' ? uiText("正在恢复…") : uiText("恢复默认")}
                        </button>
                        {settings && (
                            <span className="settings-path-state">
                                {settings.custom ? uiText("当前：自定义目录") : uiText("当前：默认目录")}
                            </span>
                        )}
                        {busy === 'load' && <span className="settings-path-state">{uiText("正在读取…")}</span>}
                    </div>
                    <div className="settings-path-preview">
                        <Icon name="folder" size={14}/>
                        <span>
                            {uiText("实际结构（PS5 示例）：")}<code>{currentRoot || settings?.defaultBackupRoot || '…'}</code>
                            {' \\ ps5 \\ '}
                            <code>{uiText("<用户ID>")}</code>
                            {' \\ '}
                            <code>&lt;Title ID&gt;</code>
                            {' \\ '}
                            <code>{uiText("<下载时间戳>")}</code>
                        </span>
                    </div>
                    {error && (
                        <div className="login-error settings-account-error" role="alert">
                            <Icon name="alert" size={15}/>
                            <span>{error}</span>
                            <button type="button" className="btn ghost sm" onClick={() => void load()}>
                                {uiText("重试")}</button>
                        </div>
                    )}
                    {notice && (
                        <p className="settings-hint settings-path-notice">
                            <Icon name="info" size={14}/>
                            {notice}
                        </p>
                    )}
                </>
            )}
        </section>
    );
}

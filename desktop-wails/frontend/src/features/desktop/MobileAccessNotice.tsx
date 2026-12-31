import {useEffect, useState} from 'react';
import {Desktop} from '../../../bindings/xcsavebeta';
import {isMobile, platform} from '../../lib/platform';
import {language} from '../../i18n';
import {cleanError} from '../../lib/format';

export function MobileAccessNotice({bridged}: {bridged: boolean}) {
    const [root, setRoot] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    useEffect(() => {
        if (bridged && isMobile) void Desktop.MobileAccessStatus().then(s => setRoot(s.rootGranted)).catch(() => {});
    }, [bridged]);
    if (!isMobile) return null;
    const en = language === 'en';
    async function authorize() {
        setBusy(true); setError('');
        try { const s = await Desktop.RequestMobileRoot(); setRoot(s.rootGranted); }
        catch (e) { setRoot(false); setError(cleanError(e)); }
        finally { setBusy(false); }
    }
    return <section className="mobile-access-notice" aria-label={en ? 'Mobile save access' : '手机存档访问说明'}>
        <strong>{platform === 'android'
            ? en ? 'Android requires root for save access' : '安卓存档功能需要 Root'
            : en ? 'iOS uses system file permissions' : 'iOS 使用系统文件授权'}</strong>
        <p>{platform === 'android'
            ? en ? 'Use an already-rooted device and grant xcsave permission. Root authorization does not grant modules automatic access to private game folders. Back up saves and close the game before replacing files.'
                 : '请在已 Root 的设备上手动授权 xcsave。Root 授权不会自动开放所有游戏目录，私有存档仍需对应文件适配。替换前请备份存档并关闭游戏。'
            : en ? 'Import and export through the Files picker. xcsave can access its own files and files you authorize. Other apps’ private saves are unavailable.'
                 : '通过“文件”选择器导入与导出，仅访问本应用和你授权的文件，无法直接读取其他应用的私有存档。'}</p>
        {platform === 'android' && <button type="button" disabled={busy || !bridged} onClick={() => void authorize()}>
            {busy ? en ? 'Waiting for permission…' : '正在等待授权…' : root ? en ? 'Root confirmed · Check again' : '已确认 Root · 重新检查' : en ? 'Check and request root permission' : '检查并请求 Root 授权'}
        </button>}
        {error && <p role="alert">{error}</p>}
    </section>;
}

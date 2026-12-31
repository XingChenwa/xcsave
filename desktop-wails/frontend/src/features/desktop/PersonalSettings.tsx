import {language, uiText} from '../../i18n';
import {getThemes} from '../../theme/engine';
import {Select} from '../../components/Select';
import {useState, useEffect, useRef} from 'react';
import {Events} from '@wailsio/runtime';
import {backend} from '../../api';
import {allowModuleExit} from '../module-ui/sessionState';
import {cleanError} from '../../lib/format';
import {showNotice} from '../../lib/desktopDialogs';
import {hasActiveTasks} from './tasks';
import {isMac, shortcutChoices, shortcutKey} from '../../lib/platform';

const defaults = {
    accent: 'blue',
    motion: 'system',
    density: 'normal',
    remember: true,
    tray: false,
    notifications: false,
    search: 'k',
    tasks: 'j',
    modules: isMac ? 'l' : 'm',
};
type Options = typeof defaults;
const key = 'xcsave:appearance:v1';
export function preferences(): Options {
    try {
        const saved = {...defaults, ...JSON.parse(localStorage.getItem(key) || '{}')};
        // Reserve Command+M for native window minimisation, even if a
        // previous profile bound it to a desktop command.
        if (isMac) {
            const keys = ['search', 'tasks', 'modules'] as const;
            for (const field of keys) {
                if (saved[field] === 'm')
                    saved[field] = [...shortcutChoices].find(letter => !keys.some(k => saved[k] === letter));
            }
        }
        return saved;
    } catch {
        return defaults;
    }
}
export function notify(type: 'done' | 'error' | 'inbox') {
    if (preferences().notifications) void backend.notifyTask(type).catch(() => {});
}
export function useShell(enabled: boolean, pending = 0) {
    const pendingRef=useRef(pending); pendingRef.current=pending;
    useEffect(() => {
        const apply = () => {
            const prefs = preferences(),
                root = document.documentElement;
            root.dataset.motion = prefs.motion;
            root.dataset.accent = prefs.accent;
            root.dataset.density = prefs.density;
            if (enabled) void backend.configureShell(prefs.tray, prefs.remember).catch(() => {});
        };
        apply();
        const stop = enabled || isMac
            ? Events.On('shell:exit', () => {
                  void allowModuleExit().then(async allowed=>{if(allowed)await backend.exitShell();}).catch(()=>{});
              })
            : undefined;
        let installing=false;
        const stopInstall=enabled && !isMac ? Events.On('shell:install',()=>{
            if(installing)return;installing=true;
            void(async()=>{
                const reason=await backend.installExitBlocker();
                if(reason || hasActiveTasks() || pendingRef.current>0){
                    await showNotice({title:uiText("安装前请先完成当前操作"),message:reason || (pendingRef.current>0?uiText("当前编辑器还有未保存的修改。请保存后回到安装程序重试。"):uiText("后台任务仍在进行，请等待完成后重试安装。")),key:'install-busy'});return;
                }
                if(await allowModuleExit()) { if(!(await backend.installExitBlocker())) await backend.exitShell(); }
            })().catch(()=>{}).finally(()=>{installing=false;});
        }):undefined;
        window.addEventListener('xc:settings', apply);
        return () => {
            stop?.();
            stopInstall?.();
            window.removeEventListener('xc:settings', apply);
        };
    }, [enabled]);
}
export function PersonalSettings({bridged}: {bridged: boolean}) {
    const plugin = getThemes().active;
    const [prefs, setPrefs] = useState(preferences),
        [error, setError] = useState('');
    async function change(patch: Partial<Options>) {
        setError('');
        const next = {...prefs, ...patch};
        if (new Set([next.search, next.tasks, next.modules]).size !== 3) {
            setError(uiText("这个快捷键已分配，请选择其他按键"));
            return;
        }
        try {
            if (patch.notifications) await backend.notifyTask('test');
            localStorage.setItem(key, JSON.stringify(next));
            setPrefs(next);
            window.dispatchEvent(new Event('xc:settings'));
        } catch (e) {
            setError(cleanError(e));
        }
    }
    return (
        <section className="studio-card settings-card xc-personal">
            <h2>{uiText("个性化与桌面行为")}</h2>
            <div className="xc-options">
                <label>
                    {uiText("强调色")}{plugin ? (
                        <span>{language === 'en' ? 'Set by the active theme' : '由当前主题插件控制'}</span>
                    ) : <Select label={uiText("强调色")} value={prefs.accent} onChange={accent => void change({accent})}
                        options={Object.entries({blue: uiText("海蓝"), jade: uiText("青玉"), violet: uiText("紫罗兰"), amber: uiText("琥珀")})
                            .map(([value, label]) => ({value, label, tone: value}))}/>}
                </label>
                <label>
                    {uiText("动画效果")}<Select label={uiText("动画效果")} value={prefs.motion} onChange={motion => void change({motion})}
                        options={[
                            {value: 'system', label: uiText("跟随系统")},
                            {value: 'reduced', label: uiText("简化动效")},
                            {value: 'off', label: uiText("关闭动画")},
                        ]}/>
                </label>
                <label>
                    {uiText("界面密度")}<Select label={uiText("界面密度")} value={prefs.density} onChange={density => void change({density})}
                        options={[{value: 'normal', label: uiText("舒适")}, {value: 'compact', label: uiText("紧凑")}]}/>
                </label>
                {(
                    [
                        ['search', uiText("全局搜索")],
                        ['tasks', uiText("任务中心")],
                        ['modules', uiText("模块管理")],
                    ] as const
                ).map(([k, label]) => (
                    <label key={k}>
                        {label}
                        <Select label={label + uiText("快捷键")} value={prefs[k]} onChange={v => void change({[k]: v})}
                            options={[...shortcutChoices].map(c => ({value: c, label: shortcutKey + ' + ' + c.toUpperCase()}))}/>
                    </label>
                ))}
            </div>
            {(
                [
                    ['tray', isMac ? uiText('关闭窗口后保留在菜单栏') : uiText("关闭窗口时隐藏到系统托盘")],
                    ['remember', uiText("记住窗口位置和大小")],
                    ['notifications', uiText("任务完成、失败及新消息使用系统通知")],
                ] as const
            ).map(([k, label]) => (
                <label key={k}>
                    <input
                        type="checkbox"
                        disabled={!bridged}
                        checked={prefs[k]}
                        onChange={(e) => void change({[k]: e.target.checked})}
                    />{' '}
                    {label}
                </label>
            ))}
            {error && <p role="alert">{error}</p>}
            <button className="btn sm" onClick={() => void change(defaults)}>
                {uiText("恢复此区域默认设置")}</button>
        </section>
    );
}

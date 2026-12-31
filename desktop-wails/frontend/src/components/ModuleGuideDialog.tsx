import {uiText} from '../i18n';
import {useEffect, useLayoutEffect, useRef, useState} from 'react';
import {Browser} from '@wailsio/runtime';
import {marked} from 'marked';
import guideSource from '../../../../docs/game-modules/MODULE-INTEGRATION-GUIDE.zh-CN.md?raw';
import portableSource from '../../../../docs/game-modules/FOUR-PLATFORMS.zh-CN.md?raw';
import migrationSource from '../../../../docs/game-modules/AI-MIGRATION.zh-CN.md?raw';
import formSource from '../../../../docs/game-modules/NATIVE-FORM.zh-CN.md?raw';
import editorSource from '../../../../docs/game-modules/STANDARD-EDITOR.zh-CN.md?raw';
import editorV2Source from '../../../../docs/game-modules/STANDARD-EDITOR-V2.zh-CN.md?raw';
import webSource from '../../../../docs/game-modules/EMBEDDED-WEB.zh-CN.md?raw';
import bridgeSource from '../../../../docs/game-modules/HOST-BRIDGE.zh-CN.md?raw';
import schema from '../../../../docs/game-modules/module.schema.json?raw';
import {backend} from '../api';
import {cleanError} from '../lib/format';
import {website} from '../lib/links';
import {Icon} from './Icon';
import './module-guide.css';

// Only repository-owned documentation is rendered as Markdown. Example source
// is displayed as escaped text, never as HTML or an executable module.
const chapters = [
    ["接入与上架", 'developer-guide.md', guideSource, ''],
    ["用 AI 迁移", 'AI-MIGRATION.zh-CN.md', migrationSource, ''],
    ["标准编辑器", 'STANDARD-EDITOR.zh-CN.md', editorSource, 'standard-editor-demo'],
    ["分页与动作 v2", 'STANDARD-EDITOR-V2.zh-CN.md', editorV2Source, 'paged-editor-demo'],
    ["内置表单", 'NATIVE-FORM.zh-CN.md', formSource, 'native-form-demo'],
    ["内嵌网页", 'EMBEDDED-WEB.zh-CN.md', webSource, 'external-module-demo'],
    ['Host Bridge', 'HOST-BRIDGE.zh-CN.md', bridgeSource, ''],
    ['四端通用模块', 'FOUR-PLATFORMS.zh-CN.md', portableSource, ''],
    ["清单格式", 'module.schema.json', '', ''],
].map(([label, file, text, example]) => ({label, file, example, html: marked.parse(text, {async: false})}));
const sources = import.meta.glob<string>(
    '../../../../examples/{standard-editor-demo,paged-editor-demo,native-form-demo,external-module-demo}/{server.py,module.json,assets/*.svg}',
    {query: '?raw', import: 'default', eager: true},
);

/** Bundled with the app so the guide works in installed/offline builds. */
export function ModuleGuideDialog({
    open,
    bridged,
    onClose,
    onNotice,
}: {
    open: boolean;
    bridged: boolean;
    onClose: () => void;
    onNotice: (kind: 'ok' | 'error', message: string) => void;
}) {
    const dialog = useRef<HTMLDialogElement>(null);
    const [opening, setOpening] = useState(false);
    const [error, setError] = useState('');
    const [selection, setSelection] = useState({chapter: chapters[0], fragment: ''});
    const {chapter} = selection;
    const reader = useRef<HTMLDivElement>(null);
    const selectChapter = (next: typeof chapter, fragment = '') => {
        setSelection({chapter: next, fragment});
    };
    // The destination anchor exists only after React has replaced the chapter HTML.
    useLayoutEffect(() => {
        const container = reader.current;
        if (!container) return;
        const target = selection.fragment && container.querySelector('#' + CSS.escape(selection.fragment));
        if (target) target.scrollIntoView({block: 'start'});
        else container.scrollTop = 0;
    }, [selection]);
    useEffect(() => {
        const node = dialog.current;
        if (!node) return;
        if (open && !node.open) {
            setError('');
            node.showModal();
        } else if (!open && node.open) node.close();
    }, [open]);
    const openFolder = async () => {
        setOpening(true);
        setError('');
        try {
            await backend.openModulesFolder();
        } catch (cause) {
            const message = cleanError(cause);
            setError(message);
            onNotice('error', message);
        } finally {
            setOpening(false);
        }
    };
    const openSubmission = async () => {
        setOpening(true);
        setError('');
        try {
            await backend.openModuleSubmissionPage();
        } catch (cause) {
            const message = cleanError(cause);
            setError(message);
            onNotice('error', message);
        } finally {
            setOpening(false);
        }
    };
    return (
        <dialog
            ref={dialog}
            className="module-guide"
            aria-labelledby="module-guide-title"
            onCancel={onClose}
            onClick={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <header className="module-guide-head">
                <div>
                    <h2 id="module-guide-title">{uiText("模块与开发者接入")}</h2>
                </div>
                <button type="button" className="btn icon-only" aria-label={uiText("关闭指南")} onClick={onClose}>
                    <Icon name="x" size={18} />
                </button>
            </header>
            <nav aria-label={uiText("开发者文档章节")} className="guide-tabs">
                {chapters.map((item) => (
                    <button
                        key={item.file}
                        type="button"
                        aria-current={chapter === item ? 'page' : undefined}
                        onClick={() => selectChapter(item)}
                    >
                        {uiText(item.label)}
                    </button>
                ))}
            </nav>
            <div ref={reader} className="guide-reader">
                {chapter === chapters[0] && (
                    <details className="guide-usage">
                        <summary>{uiText("玩家指南 · 如何下载安装编辑器并传回 PS5")}</summary>
                        <ol className="module-guide-steps">
                            <li>
                                <strong>{uiText("先下载存档")}</strong>
                                <p>
                                    {uiText("在「设备」中连接\n                                    PS5、选择用户并下载存档。原始备份会保留，编辑发生在单独的工作区中。")}</p>
                            </li>
                            <li>
                                <strong>{uiText("下载安装编辑器")}</strong>
                                <p>
                                    {uiText("进入「游戏库 →\n                                    发现与下载」选择审核上架的模块。软件验证安装包后完成安装，并显示作者和版本。开发中的模块也可以放到模块目录后刷新。")}</p>
                            </li>
                            <li>
                                <strong>{uiText("选择存档并开始编辑")}</strong>
                                <p>
                                    {uiText("从「存档库」打开备份，在工作区点击「交给模块处理」。切换存档前，先在编辑器内保存并停止当前模块。")}</p>
                            </li>
                            <li>
                                <strong>{uiText("检查修改并传回")}</strong>
                                <p>
                                    {uiText("编辑完成后回到工作区，点击「传回\n                                    PS5」，检查控制台、用户及修改内容，再确认传回。")}</p>
                            </li>
                        </ol>
                    </details>
                )}
                {chapter.example && (
                    <details key={chapter.example} className="guide-usage">
                        <summary>{uiText("查看完整示例源码 · 离线可用")}</summary>
                        {Object.entries(sources)
                            .filter(([path]) => path.includes('/' + chapter.example + '/'))
                            .map(([path, text]) => (
                                <details key={path}>
                                    <summary>{path.split(chapter.example + '/').pop()}</summary>
                                    <pre>{text}</pre>
                                </details>
                            ))}
                    </details>
                )}
                {chapter.html ? (
                    <article
                        className="guide-article"
                        onClick={(event) => {
                            const link = (event.target as Element).closest('a');
                            if (!link) return;
                            event.preventDefault();
                            const href = link.getAttribute('href') || '';
                            const [file, fragment] = href.split('#', 2);
                            const local = chapters.find((item) => item.file === file);
                            if (local) return selectChapter(local, fragment);
                            if (href === website + '/submit' && bridged)
                                return void openSubmission();
                            if (!href.startsWith(website + '/docs/') && !/^https:\/\/(xcsave\.q2\.hk|docs\.github\.com)\//.test(href)) return;
                            if (!bridged) window.open(href, '_blank', 'noopener,noreferrer');
                            else void Browser.OpenURL(href).catch((cause) => setError(cleanError(cause)));
                        }}
                        dangerouslySetInnerHTML={{__html: chapter.html}}
                    />
                ) : (
                    <pre>{schema}</pre>
                )}
            </div>
            {error && (
                <p role="alert" className="module-guide-error">
                    {error}
                </p>
            )}
            <div className="module-guide-actions">
                <button
                    type="button"
                    className="btn primary"
                    disabled={!bridged || opening}
                    onClick={() => void openSubmission()}
                >
                    <Icon name="external" size={15} />
                    {uiText("提交模块审核")}</button>
                <button
                    type="button"
                    className="btn"
                    disabled={!bridged || opening}
                    onClick={() => void openFolder()}
                >
                    <Icon name="folder" size={15} />
                    {uiText("打开模块目录")}</button>
                {!bridged && <span>{uiText("打开目录需要在桌面端中操作。")}</span>}
            </div>
        </dialog>
    );
}

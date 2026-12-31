import {readFile, writeFile} from 'node:fs/promises';
import {join} from 'node:path';
import {marked} from 'marked';

// Renders the developer documentation site from the Markdown sources.
// The pages are served with a strict policy: styles are inline, and the only
// scripts are /assets/theme.js and the guide.js written next to the pages.
const output = process.argv[2];
const chapters = [
    {file: 'developer-guide.md', page: 'index.html', label: '接入与上架', group: '开始', summary: '从第一个示例到审核上架的完整流程。'},
    {file: 'AI-MIGRATION.zh-CN.md', page: 'ai.html', label: '用 AI 迁移编辑器', group: '开始', summary: '把已有的存档编辑器交给 AI 助手改造成模块，附可复制的提示词。'},
    {file: 'STANDARD-EDITOR.zh-CN.md', page: 'editor.html', label: '标准编辑器', group: '界面模式', summary: '只提供 JSON，分类、搜索和撤销重做由 xcsave 完成。'},
    {file: 'STANDARD-EDITOR-V2.zh-CN.md', page: 'editor-v2.html', label: '分页与动作 v2', group: '界面模式', summary: '大型数据的分页、动作按钮、参数和文件选择。'},
    {file: 'NATIVE-FORM.zh-CN.md', page: 'form.html', label: '内置表单', group: '界面模式', summary: '单页设置：返回字段和当前值，控件自动绘制。'},
    {file: 'EMBEDDED-WEB.zh-CN.md', page: 'web.html', label: '内嵌网页', group: '界面模式', summary: '自己的 HTML、CSS 和 JS，在内置浏览器里显示。'},
    {file: 'HOST-BRIDGE.zh-CN.md', page: 'bridge.html', label: 'Host Bridge', group: '参考', summary: '工作区目录、格式识别、写回和传回接口。'},
    {file: 'FOUR-PLATFORMS.zh-CN.md', page: 'four-platforms.html', label: '四端通用模块', group: '开始', summary: 'Windows、macOS、安卓与 iOS 共用一份 WASI 模块。'},
];
const examples = [
    ['four-platform-demo.zip', '四端 WASI 表单示例'],
    ['four-platform-source.zip', '四端示例源代码'],
    ['standard-editor-demo.zip', '标准编辑器示例'],
    ['paged-editor-demo.zip', '分页编辑器示例'],
    ['native-form-demo.zip', '内置表单示例'],
    ['external-module-demo.zip', '内嵌网页示例'],
];
const starters = [
    ['standard-editor-demo.zip', '下载示例', '只用 Python 标准库的可运行模块，解压即可启动。'],
    ['ai.html', '用 AI 迁移已有编辑器', '四步提示词，把现成的编辑器改造成模块。'],
    ['editor.html', '选择界面模式', '标准编辑器、内置表单或内嵌网页。'],
    ['/submit', '提交审核', '上传安装包，跟踪审核进度。'],
];
const escape = (text) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const plain = (html) => html.replace(/<[^>]+>/g, '').trim();

const style = `
:root{--bg:#f5f7fb;--paper:#fff;--soft:#f0f3f9;--ink:#18233b;--text:#34425c;--muted:#6b7890;--line:#e3e8f1;--blue:#3165ec;--wash:#ebf1ff;--code:#101a2e;--code-ink:#e6eefc;--on:#fff}
:root[data-theme=dark]{color-scheme:dark;--bg:#0d1320;--paper:#151d2c;--soft:#1c2638;--ink:#eaf0fa;--text:#c3cee0;--muted:#99a8c2;--line:#29354b;--blue:#78a4ff;--wash:#21365c;--code:#0a101b;--code-ink:#dbe6f8;--on:#0f1b31}
*{box-sizing:border-box}html{scroll-behavior:smooth;scroll-padding-top:84px}
body{margin:0;background:var(--bg);color:var(--text);font:15px/1.85 "Segoe UI Variable Text","Segoe UI","Microsoft YaHei UI","Microsoft YaHei","PingFang SC",system-ui,sans-serif;-webkit-font-smoothing:antialiased}
a{color:var(--blue);text-underline-offset:4px}img{display:block}
.top{position:sticky;top:0;z-index:10;background:color-mix(in srgb,var(--paper) 88%,transparent);backdrop-filter:blur(12px);border-bottom:1px solid var(--line)}
.top-inner{display:flex;align-items:center;gap:22px;width:min(1360px,calc(100% - 48px));height:64px;margin:auto}
.brand{display:flex;align-items:center;gap:10px;color:var(--ink);font-size:20px;font-weight:750;text-decoration:none;letter-spacing:-.2px}
.brand img{width:30px;height:30px;border-radius:8px}.brand small{padding:2px 8px;border-radius:999px;background:var(--wash);color:var(--blue);font-size:12px;font-weight:600;letter-spacing:0}
.site-links{display:flex;gap:4px;margin-left:8px}.site-links a{padding:6px 12px;border-radius:8px;color:var(--muted);font-size:14px;text-decoration:none}
.site-links a:hover{background:var(--soft);color:var(--ink)}.site-links a[aria-current]{color:var(--ink);font-weight:600}
.top select{margin-left:auto;padding:7px 10px;border:1px solid var(--line);border-radius:8px;background:var(--paper);color:var(--text);font:inherit;font-size:13px}
.cta{padding:8px 16px;border-radius:9px;background:var(--blue);color:var(--on);font-size:14px;font-weight:600;text-decoration:none;white-space:nowrap}
.cta:hover{filter:brightness(1.08)}
.layout{display:grid;grid-template-columns:232px minmax(0,1fr) 208px;gap:32px;width:min(1360px,calc(100% - 48px));margin:28px auto 96px;align-items:start}
.side,.toc{position:sticky;top:92px;max-height:calc(100vh - 116px);overflow:auto}
.side h2,.toc h2{margin:18px 0 6px;padding:0 12px;color:var(--muted);font-size:12px;font-weight:600;letter-spacing:.04em}
.side h2:first-child,.toc h2:first-child{margin-top:0}
.side a{display:block;padding:7px 12px;border-radius:8px;color:var(--text);font-size:14px;line-height:1.5;text-decoration:none}
.side a:hover{background:var(--soft);color:var(--ink)}.side a[aria-current]{background:var(--wash);color:var(--blue);font-weight:600}
.side a.minor{color:var(--muted);font-size:13px}
.toc a{display:block;padding:5px 12px;border-left:2px solid var(--line);color:var(--muted);font-size:13px;line-height:1.55;text-decoration:none}
.toc a:hover{color:var(--ink)}.toc a.is-active{border-left-color:var(--blue);color:var(--blue);font-weight:600}
.toc a.sub{padding-left:24px;font-size:12.5px}
main{min-width:0}
.starters{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin-bottom:18px}
.starters a{display:block;padding:16px 18px;border:1px solid var(--line);border-radius:14px;background:var(--paper);color:var(--text);text-decoration:none;transition:border-color .15s,transform .15s}
.starters a:hover{border-color:var(--blue);transform:translateY(-2px)}
.starters strong{display:block;color:var(--ink);font-size:15px;line-height:1.5}.starters span{display:block;margin-top:4px;color:var(--muted);font-size:13px;line-height:1.6}
.starters a:nth-child(2){background:linear-gradient(135deg,var(--wash),var(--paper));border-color:color-mix(in srgb,var(--blue) 35%,var(--line))}
article{min-width:0;overflow-wrap:break-word;padding:36px 44px 40px;border:1px solid var(--line);border-radius:18px;background:var(--paper)}
.eyebrow{margin:0 0 6px;color:var(--blue);font-size:13px;font-weight:600}
h1,h2,h3{color:var(--ink);line-height:1.4;letter-spacing:-.2px}
h1{margin:0 0 10px;font-size:30px}.lead{margin:0 0 26px;padding-bottom:24px;border-bottom:1px solid var(--line);color:var(--muted);font-size:15px}
h2{margin:40px 0 14px;padding-top:28px;border-top:1px solid var(--line);font-size:21px}h3{margin:28px 0 10px;font-size:17px}
h2 .anchor,h3 .anchor{margin-left:8px;color:var(--line);font-weight:400;text-decoration:none;opacity:0}h2:hover .anchor,h3:hover .anchor{opacity:1}.anchor:hover{color:var(--blue)}
p{margin:12px 0}strong{color:var(--ink)}li{margin:6px 0}ol,ul{padding-left:24px}
code{padding:2px 6px;border-radius:5px;background:var(--soft);color:var(--ink);font:13.5px/1.6 "Cascadia Code",Consolas,"Courier New",monospace}
.code{position:relative;margin:16px 0;border-radius:12px;background:var(--code);overflow:hidden}
.code-bar{display:flex;align-items:center;justify-content:space-between;min-height:36px;padding:0 8px 0 16px;border-bottom:1px solid #ffffff14;color:#8ea0bf;font:12px/1 "Cascadia Code",Consolas,monospace}
.code button{padding:5px 10px;border:1px solid #ffffff24;border-radius:7px;background:#ffffff0f;color:#d4def0;font:12px/1.4 "Segoe UI","Microsoft YaHei",sans-serif;cursor:pointer}
.code button:hover{background:#ffffff1f}.code button.is-done{border-color:#5ed0a366;color:#7dddb6}
pre{margin:0;padding:16px 18px;overflow:auto;max-height:560px;color:var(--code-ink);font:13.5px/1.75 "Cascadia Code",Consolas,"Courier New",monospace;white-space:pre-wrap;overflow-wrap:anywhere}
pre code{padding:0;background:none;color:inherit;font:inherit}
.table{margin:16px 0;overflow-x:auto;border:1px solid var(--line);border-radius:10px}
table{width:100%;min-width:520px;border-collapse:collapse;font-size:14px;line-height:1.7}
th,td{padding:10px 14px;text-align:left;vertical-align:top;border-bottom:1px solid var(--line)}th{background:var(--soft);color:var(--ink);font-weight:600;white-space:nowrap}tr:last-child td{border-bottom:0}
.pager{display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:18px}
.pager a{display:block;padding:14px 18px;border:1px solid var(--line);border-radius:14px;background:var(--paper);text-decoration:none}
.pager a:hover{border-color:var(--blue)}.pager small{display:block;color:var(--muted);font-size:12px}.pager strong{color:var(--ink);font-size:15px}.pager .next{grid-column:2;text-align:right}
@media(max-width:1180px){.layout{grid-template-columns:220px minmax(0,1fr)}.toc{display:none}.starters{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:820px){.top-inner,.layout{width:calc(100% - 28px)}.site-links{display:none}.layout{display:block;margin-top:14px}
.side{position:static;display:flex;gap:6px;max-height:none;margin-bottom:14px;padding-bottom:6px;overflow-x:auto}.side h2,.side a.minor{display:none}.side a{flex:none;border:1px solid var(--line);background:var(--paper);white-space:nowrap}
article{padding:22px 18px 26px;border-radius:14px}h1{font-size:25px}.brand small{display:none}}
@media(max-width:520px){.starters,.pager{grid-template-columns:1fr}.pager .next{grid-column:1;text-align:left}.cta{padding:7px 11px;font-size:13px}.top select{max-width:96px}}
@media(prefers-reduced-motion:reduce){html{scroll-behavior:auto}.starters a{transition:none}.starters a:hover{transform:none}}
`;

// Copy buttons and the highlighted entry of the page outline.
const script = `(() => {
    for (const block of document.querySelectorAll('.code')) {
        const button = block.querySelector('button');
        const source = block.querySelector('pre');
        if (!button || !source) continue;
        button.hidden = false;
        button.addEventListener('click', async () => {
            try {
                await navigator.clipboard.writeText(source.innerText);
                button.textContent = '已复制';
                button.classList.add('is-done');
            } catch {
                const range = document.createRange();
                range.selectNodeContents(source);
                const selection = getSelection();
                selection.removeAllRanges();
                selection.addRange(range);
                button.textContent = '已选中，请按 Ctrl+C';
            }
            setTimeout(() => {
                button.textContent = '复制';
                button.classList.remove('is-done');
            }, 1800);
        });
    }
    const links = [...document.querySelectorAll('.toc a')];
    const targets = links.map((link) => document.getElementById(link.hash.slice(1))).filter(Boolean);
    if (!targets.length || !('IntersectionObserver' in window)) return;
    const visible = new Set();
    const mark = () => {
        const current = targets.find((node) => visible.has(node)) || null;
        if (!current) return;
        for (const link of links) link.classList.toggle('is-active', link.hash === '#' + current.id);
    };
    const watcher = new IntersectionObserver((entries) => {
        for (const entry of entries) entry.isIntersecting ? visible.add(entry.target) : visible.delete(entry.target);
        mark();
    }, {rootMargin: '-84px 0px -60% 0px'});
    for (const node of targets) watcher.observe(node);
})();
`;

for (const [index, chapter] of chapters.entries()) {
    const {file, page, label, group, summary} = chapter;
    let content = marked.parse(await readFile(join(output, file), 'utf8'));
    for (const other of chapters) {
        content = content
            .replaceAll(`href="${other.file}"`, `href="${other.page}"`)
            .replaceAll(`href="${other.file}#`, `href="${other.page}#`);
    }
    // The first heading becomes the page title; the site supplies its own.
    let title = label;
    content = content.replace(/<h1>([\s\S]*?)<\/h1>\s*/, (_, text) => {
        title = plain(text);
        return '';
    });
    // Give every section a stable address and collect the page outline.
    const outline = [];
    content = content.replace(/<h([23])>([\s\S]*?)<\/h\1>/g, (_, depth, text) => {
        const id = 'section-' + (outline.length + 1);
        outline.push({id, depth, text: plain(text)});
        return `<h${depth} id="${id}">${text}<a class="anchor" href="#${id}" aria-label="本节链接">#</a></h${depth}>`;
    });
    content = content
        .replace(/<pre><code(?: class="language-([\w-]+)")?>/g, (_, language) =>
            `<div class="code"><div class="code-bar"><span>${language || 'text'}</span><button type="button" hidden>复制</button></div><pre><code>`)
        .replaceAll('</code></pre>', '</code></pre></div>')
        .replaceAll('<table>', '<div class="table"><table>')
        .replaceAll('</table>', '</table></div>');

    const groups = [...new Set(chapters.map((item) => item.group))];
    const side = groups
        .map((name) => `<h2>${name}</h2>` + chapters
            .filter((item) => item.group === name)
            .map((item) => `<a href="${item.page}"${item.page === page ? ' aria-current="page"' : ''}>${item.label}</a>`)
            .join(''))
        .join('')
        + `<a class="minor" href="module.schema.json">清单格式 module.schema.json</a><a class="minor" href="${file}">本页 Markdown</a>`
        + '<h2>示例下载</h2>' + examples.map(([zip, name]) => `<a class="minor" href="${zip}">${name}</a>`).join('');
    const toc = outline.length
        ? '<aside class="toc" aria-label="本页目录"><h2>本页目录</h2>'
            + outline.map((item) => `<a${item.depth === '3' ? ' class="sub"' : ''} href="#${item.id}">${escape(item.text)}</a>`).join('')
            + '</aside>'
        : '<aside class="toc"></aside>';
    const cards = page === 'index.html'
        ? '<nav class="starters" aria-label="从这里开始">'
            + starters.map(([href, name, detail]) => `<a href="${href}"><strong>${name}</strong><span>${detail}</span></a>`).join('')
            + '</nav>'
        : '';
    const previous = chapters[index - 1];
    const next = chapters[index + 1];
    const pager = '<nav class="pager" aria-label="上一篇与下一篇">'
        + (previous ? `<a href="${previous.page}"><small>上一篇</small><strong>${previous.label}</strong></a>` : '')
        + (next ? `<a class="next" href="${next.page}"><small>下一篇</small><strong>${next.label}</strong></a>` : '')
        + '</nav>';

    const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="description" content="${escape(summary)}">
<title>${escape(label)} · xcsave 开发者文档</title>
<link rel="icon" href="/assets/brand-icon.png">
<script src="/assets/theme.js?v=26"></script>
<script defer src="guide.js"></script>
<style>${style}</style></head>
<body><header class="top"><div class="top-inner">
<a class="brand" href="/"><img src="/assets/brand-icon.png" alt="">xcsave<small>开发者文档</small></a>
<nav class="site-links" aria-label="站点导航"><a href="/modules">模块目录</a><a href="/saves">存档分享</a><a href="index.html" aria-current="page">开发文档</a><a href="/submit">开发者中心</a></nav>
<select id="theme" aria-label="选择外观"><option value="system">跟随系统</option><option value="light">浅色</option><option value="dark">深色</option></select>
<a class="cta" href="/submit">提交模块审核</a></div></header>
<div class="layout">
<nav class="side" aria-label="文档章节">${side}</nav>
<main>${cards}<article><p class="eyebrow">${group}</p><h1>${escape(title)}</h1><p class="lead">${escape(summary)}</p>${content}</article>${pager}</main>
${toc}</div></body></html>`;
    await writeFile(join(output, page), html);
}
await writeFile(join(output, 'guide.js'), script);

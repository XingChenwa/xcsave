import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'vite';
import {createElement as h} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';

const official = (overrides = {}) => ({
    id: 'official', available: true, latencyMs: 42, endpoint: 'https://api.xcsave.fun/v2/healthz',
    ip: '203.0.113.10', ips: ['203.0.113.10'], ...overrides,
});
const edgeone = (overrides = {}) => ({
    id: 'edgeone', available: true, latencyMs: 18, endpoint: 'https://savecdn.uuze.cn/v3/healthz',
    ip: '203.0.113.20', ips: ['203.0.113.20', '203.0.113.21'], ...overrides,
});
const report = (nodes, overrides = {}) => ({
    nodes,
    selected: 'auto',
    fastest: nodes.filter((node) => node.available).sort((a, b) => a.latencyMs - b.latencyMs)[0]?.id || '',
    probedAt: 1,
    ...overrides,
});

test('node chooser shows both fixed nodes, measured latency, resolved IP and preselects the fastest', async () => {
    const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, optimizeDeps: {noDiscovery: true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    try {
        const {ServiceNodeDialog} = await server.ssrLoadModule('/src/components/ServiceNodeDialog.tsx');
        const {initialNodeChoice} = await server.ssrLoadModule('/src/lib/serviceNodes.ts');
        const data = report([official(), edgeone()]);
        assert.equal(initialNodeChoice(data), 'edgeone');
        const html = renderToStaticMarkup(h(ServiceNodeDialog, {
            report: data, loading: false, selecting: false, onChoose() {}, onSkip() {}, onRetry() {},
        }));
        for (const text of ['选择服务节点', '节点 1', '节点 2', '42 ms', '18 ms', '解析 IP 203.0.113.10', '解析 IP 203.0.113.20 +1', '测速最快', '使用此节点', '仅使用本地功能']) {
            assert.ok(html.includes(text), 'missing ' + text);
        }
        for (const removed of ['打开软件时先测试', 'api.xcsave.fun/v2', 'savecdn.uuze.cn/v3', '原官方入口', '仅用于 xcsave 接口']) {
            assert.ok(!html.includes(removed), 'unexpected text: ' + removed);
        }
        assert.match(html, /checked=""[^>]*value="edgeone"/);
        assert.match(html, /service-node-option selected/);
        assert.doesNotMatch(html, /当前都不可用/);
    } finally {
        await server.close();
    }
});

test('node chooser keeps the saved node when available and disables an unreachable node 2', async () => {
    const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, optimizeDeps: {noDiscovery: true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    try {
        const {ServiceNodeDialog} = await server.ssrLoadModule('/src/components/ServiceNodeDialog.tsx');
        const {initialNodeChoice, probeErrorLabel} = await server.ssrLoadModule('/src/lib/serviceNodes.ts');
        const data = report([
            official({viaFallback: true, latencyMs: 4100}),
            edgeone({available: false, latencyMs: 0, error: 'dns_failed', statusCode: 0, ip: '', ips: []}),
        ], {selected: 'official', fastest: 'official'});
        assert.equal(initialNodeChoice(data), 'official');
        assert.equal(probeErrorLabel(data.nodes[1]), 'DNS 解析失败');
        const html = renderToStaticMarkup(h(ServiceNodeDialog, {
            report: data, loading: false, selecting: false, onChoose() {}, onSkip() {}, onRetry() {},
        }));
        assert.match(html, /checked=""[^>]*value="official"/);
        assert.match(html, /disabled=""[^>]*value="edgeone"/);
        for (const text of ['官网备用', 'DNS 解析失败', '当前使用']) assert.ok(html.includes(text), 'missing ' + text);
    } finally {
        await server.close();
    }
});

test('node chooser blocks confirmation when both nodes are unavailable and still allows local use', async () => {
    const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, optimizeDeps: {noDiscovery: true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    try {
        const {ServiceNodeDialog} = await server.ssrLoadModule('/src/components/ServiceNodeDialog.tsx');
        const data = report([
            official({available: false, error: 'http_error', statusCode: 404, latencyMs: 0, ip: '', ips: []}),
            edgeone({available: false, error: 'invalid_response', statusCode: 200, latencyMs: 0, ip: '', ips: []}),
        ], {fastest: ''});
        const html = renderToStaticMarkup(h(ServiceNodeDialog, {
            report: data, loading: false, selecting: false, onChoose() {}, onSkip() {}, onRetry() {},
        }));
        assert.ok(html.includes('节点 1 和节点 2 当前都不可用'));
        assert.ok(html.includes('HTTP 404'));
        assert.ok(html.includes('节点响应异常'));
        assert.ok(html.includes('仅使用本地功能'));
        assert.match(html, /class="btn primary"[^>]*disabled=""/);
    } finally {
        await server.close();
    }
});

test('node chooser shows loading without inventing a result', async () => {
    const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, optimizeDeps: {noDiscovery: true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    try {
        const {ServiceNodeDialog} = await server.ssrLoadModule('/src/components/ServiceNodeDialog.tsx');
        const html = renderToStaticMarkup(h(ServiceNodeDialog, {
            report: null, loading: true, selecting: false, onChoose() {}, onSkip() {}, onRetry() {},
        }));
        assert.ok(html.includes('正在测速…'));
        assert.ok(html.includes('仅使用本地功能'));
        assert.match(html, /class="btn primary"[^>]*disabled=""/);
        assert.doesNotMatch(html, /测速最快|当前使用/);
    } finally {
        await server.close();
    }
});

test('artwork retries node 2 before the website and never rewrites credentials or downloads', async () => {
    const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, optimizeDeps: {noDiscovery: true}, appType: 'custom', esbuild: {jsx: 'automatic'}});
    try {
        const {officialArtworkFallbacks, officialArtworkFallback} = await server.ssrLoadModule('/src/components/ContentArtwork.tsx');
        for (const path of ['artwork/item/cover', 'game-icons/PPSA12345', 'avatars/user/hash', 'saves/' + 'a'.repeat(48) + '/preview']) {
            assert.deepEqual(officialArtworkFallbacks('https://api.xcsave.fun/v2/' + path), [
                'https://savecdn.uuze.cn/v3/' + path,
                'https://xcsave.fun/client-api/v2/' + path,
            ]);
        }
        for (const url of ['https://other.test/v2/artwork/item/cover', 'http://api.xcsave.fun/v2/artwork/item/cover', 'https://api.xcsave.fun:444/v2/artwork/item/cover', 'https://api.xcsave.fun/v2/auth/browser/ticket', 'https://api.xcsave.fun/v2/downloads/key', 'https://api.xcsave.fun/v2/artwork/item/cover?token=private', 'https://user:password@api.xcsave.fun/v2/artwork/item/cover', 'https://api.xcsave.fun/v2/saves/' + 'a'.repeat(47) + '/preview']) {
            assert.deepEqual(officialArtworkFallbacks(url), []);
            assert.equal(officialArtworkFallback(url), '');
        }
    } finally {
        await server.close();
    }
});

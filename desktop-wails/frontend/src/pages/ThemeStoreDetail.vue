<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef} from 'vue';
import {Check, CircleAlert, Download, LoaderCircle, Palette, RefreshCw, RotateCcw, X} from 'lucide-vue-next';
import {activateTheme, getThemes, installTheme, themeError, visualLabel, type VisualSlot} from '../theme/engine';
import {compareVersion, loadStoreTheme, type StoreItem, type StoreTheme} from '../theme/store';
import ThemeSamples from './ThemeSamples.vue';
import ThemeStoreCover from './ThemeStoreCover.vue';
import StoreDownloadRoute from '../components/StoreDownloadRoute.vue';

const props = defineProps<{
    item: StoreItem;
    language: string;
    plugins: ReturnType<typeof getThemes>;
    cover?: string;
}>();
const emit = defineEmits<{dismiss: []; customize:[loaded:StoreTheme]; manage:[]}>();
const tr = (zh:string, en:string) => props.language === 'en' ? en : zh;
const modal = useTemplateRef<HTMLDialogElement>('modal');
const preview = shallowRef<StoreTheme>();
const tab = ref<'preview' | 'cover'>('preview');
const area = ref<VisualSlot>('hero');
const failed = ref('');
const issue = ref('');
const notice = ref('');
const busy = ref(false);
const replacing = ref('');
const local = computed(() => props.plugins.installed.find(p => p.id === props.item.id));
const active = computed(() => props.plugins.active === props.item.id);
const delta = computed(() => local.value ? compareVersion(props.item.version, local.value.version) : 1);
const areas = computed(() => {
    const keys = Object.keys(preview.value?.theme.visuals ?? {}) as VisualSlot[];
    return ['hero', ...keys.filter(k => k.startsWith('nav.') || k.startsWith('workbench.') ||
        k === 'background' || k === 'button' || k === 'card')] as VisualSlot[];
});
const date = computed(() => {
    const time = Date.parse(props.item.updatedAt);
    return Number.isFinite(time) ? new Date(time).toLocaleDateString(props.language) : '';
});
let disposed = false;
let loadSequence=0;
async function load() {
    const sequence=++loadSequence;
    preview.value=undefined;
    failed.value = issue.value = '';
    try {
        const result = await loadStoreTheme(props.item);
        if (!disposed && sequence===loadSequence) preview.value = result;
    } catch (e) {
        if (!disposed && sequence===loadSequence) failed.value = themeError(e, props.language);
    }
}
onMounted(() => {
    modal.value?.showModal();
    void load();
});
onBeforeUnmount(() => { disposed = true; modal.value?.close(); });
function close() {
    if (!busy.value) modal.value?.close();
}
function customize() {
    if (busy.value || !preview.value) return;
    close();
    emit('customize',preview.value);
}
async function apply(action:'install'|'enable'|'default') {
    if (busy.value) return;
    issue.value = notice.value = '';
    busy.value = true;
    try {
        if (action === 'install') {
            const pkg = preview.value;
            if (!pkg) return;
            // Check again at the point of installation. An existing theme may
            // have been changed in another view while the preview was open.
            const current = getThemes().installed.find(p => p.id === props.item.id);
            if (current && compareVersion(current.version, pkg.theme.version) >= 0) return;
            if (current && replacing.value !== current.version) {
                replacing.value = current.version;
                return;
            }
            await installTheme(pkg.source, pkg.assets);
            notice.value = current ? tr('已更新并启用','Updated and applied') : tr('已安装并启用','Installed and applied');
        } else {
            await activateTheme(action === 'default' ? '' : props.item.id);
            notice.value = action === 'default' ? tr('已恢复默认主题','Default theme restored') : tr('已启用主题','Theme applied');
        }
        replacing.value = '';
    } catch (error) {
        issue.value = themeError(error, props.language);
    } finally {
        busy.value = false;
    }
}
</script>

<template>
    <dialog ref="modal" class="store-detail" role="dialog" aria-labelledby="theme-store-name"
        @close="emit('dismiss')" @cancel="busy && $event.preventDefault()" @click.self="close">
        <section class="detail-wrap">
            <header>
                <div>
                    <h2 id="theme-store-name">{{ item.name }}</h2>
                    <div class="meta">
                        <span>{{ item.author }}</span><span>v{{ item.version }}</span>
                        <span v-if="date">{{ date }}</span>
                        <span><Download :size="13"/>{{ item.downloads.toLocaleString(language) }}</span>
                    </div>
                </div>
                <button class="btn icon-only ghost store-close" :disabled="busy" :aria-label="tr('关闭','Close')" @click="close"><X :size="19"/></button>
            </header>
            <div class="detail-content">
                <p v-if="item.description" class="description">{{ item.description }}</p>
                <div v-if="item.tags.length" class="tags"><span v-for="tag in item.tags" :key="tag">{{ tag }}</span></div>
                <StoreDownloadRoute :model="{disabled:busy,githubAvailable:!!item.sourceUrl,onChange:load}"/>
                <div class="view-options">
                    <button :aria-pressed="tab==='preview'" @click="tab='preview'">{{ tr('外观预览','Appearance') }}</button>
                    <button v-if="cover" :aria-pressed="tab==='cover'" @click="tab='cover'">{{ tr('主题封面','Cover') }}</button>
                    <select v-if="tab==='preview' && areas.length>1" v-model="area" :aria-label="tr('预览区域','Preview area')">
                        <option v-for="slot in areas" :key="slot" :value="slot">{{ visualLabel(slot,language) }}</option>
                    </select>
                </div>
                <ThemeStoreCover v-if="tab==='cover' && cover" :src="cover" class="large-cover"/>
                <ThemeSamples v-else-if="preview" :theme="preview.theme" :assets="preview.assets" :language="language" :slot-name="area"/>
                <div v-else-if="failed" class="preview-loading" role="alert">
                    <CircleAlert :size="20"/>{{ failed }}
                    <button class="btn sm store-retry" @click="load"><RefreshCw :size="14"/>{{ tr('重试','Retry') }}</button>
                </div>
                <div v-else class="preview-loading" role="status">
                    <LoaderCircle class="store-spin" :size="21"/>
                    {{ tr('正在下载并校验主题包…','Downloading and verifying the theme…') }}
                </div>
                <details class="package">
                    <summary>{{ tr('主题包信息','Package info') }}
                        <template v-if="item.size"> · {{ item.format.toUpperCase() }} · {{ (item.size/1024).toLocaleString(language,{maximumFractionDigits:1}) }} KiB</template>
                    </summary>
                    <div>ID &nbsp; <code>{{ item.id }}</code></div>
                    <div v-if="item.sha256">SHA-256 &nbsp; <code>{{ item.sha256 }}</code></div>
                </details>
            </div>
            <footer>
                <p v-if="issue" role="alert">{{ issue }}</p>
                <p v-if="notice" role="status" class="store-success"><Check :size="15"/>{{ notice }}</p>
                <template v-if="replacing && delta>0 && local">
                    <p class="update-note">
                        {{ tr('更新将替换本机主题和个人修改。需要保留时，请先到「我的主题」导出 ZIP。','Updating replaces your local copy and edits. Export a ZIP in My themes first to keep a backup.') }}
                    </p>
                    <div class="actions">
                        <span>v{{ local.version }} → v{{ item.version }}</span>
                        <button class="btn" :disabled="busy" @click="replacing=''; issue=''">{{ tr('取消','Cancel') }}</button>
                        <button class="btn primary store-confirm" :disabled="busy" @click="apply('install')">
                            <LoaderCircle v-if="busy" class="store-spin" :size="15"/>{{ tr('确认更新并启用','Confirm update & apply') }}
                        </button>
                    </div>
                </template>
                <template v-else>
                <p v-if="preview" class="copy-hint">
                    {{ tr('从商店原版创建副本，可自由修改图片、配色和文字。','Make a separate copy of the store theme to edit images, colors and labels.') }}
                    <button v-if="local" :disabled="busy" class="manage" @click="close(); emit('manage')">{{ tr('编辑本机主题','Edit local themes') }}</button>
                </p>
                <div class="actions">
                    <span v-if="local">
                        {{ active ? tr('使用中','Active') : tr('已安装','Installed') }} · v{{ local.version }}
                        {{ delta<0 ? tr('（本机版本较新）','(Newer local version)') : '' }}
                    </span>
                    <button class="btn store-customize" :disabled="busy || !preview" @click="customize">
                        <Palette :size="15"/>{{ tr('自定义副本','Customize a copy') }}
                    </button>
                    <button v-if="active" class="btn store-default" :disabled="busy" @click="apply('default')">
                        <RotateCcw :size="14"/>{{ tr('恢复默认','Restore default') }}
                    </button>
                    <button v-else-if="local" class="btn store-enable" :class="{primary:delta<=0}" :disabled="busy" @click="apply('enable')">
                        {{ tr('启用本机版本','Use local version') }}
                    </button>
                    <button v-if="delta>0" class="btn primary store-install" :disabled="busy || !preview" @click="apply('install')">
                        <LoaderCircle v-if="busy" class="store-spin" :size="15"/><Download v-else :size="15"/>
                        {{ local ? tr('更新并启用','Update & apply') : tr('安装并启用','Install & apply') }}
                    </button>
                    <button v-else-if="active" class="btn primary" :disabled="busy" @click="close">{{ tr('完成','Done') }}</button>
                </div>
                </template>
            </footer>
        </section>
    </dialog>
</template>

<style scoped>
.store-detail {
    width:min(840px,calc(100vw - 42px)); max-height:calc(100vh - 48px); margin:auto; padding:0;
    color:var(--text); background:var(--panel); border:1px solid var(--border); border-radius:16px;
    box-shadow:var(--shadow-lg); overflow:hidden; font:14px/1.5 var(--font-sans);
}
.store-detail::backdrop { background:var(--overlay); backdrop-filter:blur(3px); }
.detail-wrap { display:flex; flex-direction:column; max-height:calc(100vh - 52px); overflow-wrap:anywhere; }
header,footer { flex:none; padding:18px 24px; }
header { display:flex; align-items:flex-start; gap:12px; border-bottom:1px solid var(--border); }
header>div { min-width:0; flex:1; }
.store-detail .store-close { flex:none; width:32px; height:32px; padding:0; }
h2,p { margin:0; }
h2 { font:700 21px/1.3 var(--font-display); }
.meta,.meta span,.tags,.actions,.store-success,.preview-loading,.view-options { display:flex; flex-wrap:wrap; align-items:center; gap:8px; }
.meta { margin-top:6px; font-size:12px; gap:4px 16px; color:var(--text-dim); }
.meta span { gap:4px; }
.detail-content { padding:18px 24px; min-height:0; overflow:auto; container-type:inline-size; }
.description { line-height:1.65; font-size:13px; white-space:pre-line; }
.tags { margin-top:10px; }
.tags span { color:var(--text-dim); padding:3px 8px; border-radius:6px; background:var(--panel-2); font-size:12px; }
.view-options { margin:18px 0 14px; gap:14px; }
.view-options:first-child { margin-top:0; }
.view-options button { padding:5px 0; color:var(--text-dim); background:none; border:0; border-bottom:2px solid transparent; font:600 13px var(--font-sans); }
.view-options button[aria-pressed="true"] { color:var(--accent-text); border-color:var(--accent); }
.view-options select { margin-left:auto; font-size:12px; color:var(--text); background:var(--panel); border:1px solid var(--border); padding:5px 10px; border-radius:6px; }
.detail-content :deep(.samples) { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:16px; }
.large-cover,.preview-loading { min-height:158px; background-color:var(--panel-2); border-radius:10px; }
.large-cover { height:min(32vh,300px); }
.large-cover :deep(img:not(.soft-focus)) { object-fit:contain; }
.preview-loading { justify-content:center; padding:18px; color:var(--text-dim); font-size:13px; }
.package { font-size:12px; color:var(--text-dim); margin-top:16px; }
.package div { margin-top:6px; user-select:text; }
.package summary,.view-options button,.view-options select { cursor:pointer; }
footer { border-top:1px solid var(--border); }
footer p { font-size:13px; margin-bottom:12px; }
.update-note { color:var(--warn-text); }
.copy-hint { font-size:12px; color:var(--text-dim); }
.manage { background:none; padding:0 0 0 4px; color:var(--accent-text); font:inherit; border:0; cursor:pointer; }
.manage:hover { text-decoration:underline; }
.actions .store-customize { color:var(--accent-text); background:var(--accent-soft); border-color:transparent; }
[role=alert] { color:var(--danger-text); }
.store-success { color:var(--ok-text); }
.actions { justify-content:flex-end; }
.actions>span { margin-right:auto; color:var(--text-dim); font-size:12px; }
@media (max-width:720px) {
    .detail-content :deep(.samples) { grid-template-columns:1fr; }
    header,footer,.detail-content { padding:14px 16px; }
}
@media (prefers-reduced-motion:no-preference) {
    .store-spin { animation:turn .9s linear infinite; }
    @keyframes turn { to { transform:rotate(1turn); } }
}
</style>

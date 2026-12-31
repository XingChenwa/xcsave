<script setup lang="ts">
import {computed, nextTick, onMounted, ref, shallowRef, useTemplateRef} from 'vue';
import {copyText} from '../lib/clipboard';
import {shortcutKey} from '../lib/platform';
import {Check, Copy, FileUp, Monitor, Sun, Moon, Trash2, X, Pencil, Plus, Download, Store} from 'lucide-vue-next';
import {readLanguageMode, saveLanguageMode, type LanguageMode, uiText as t} from '../i18n';
import type {useTheme} from '../hooks/useTheme';
import {
    activateTheme, exportThemeFile, getThemeAssets, getThemes, installTheme,
    previewTheme, readThemeFile, removeTheme, themeError, type Theme, type ThemeAssets,
    startThemeTrial, takeThemeDraft, copyDraft,
} from '../theme/engine';
import ThemeImages from './ThemeImages.vue';
import ThemeDesign from './ThemeDesign.vue';

const props = defineProps<{model: {language:string; theme:ReturnType<typeof useTheme>; plugins:ReturnType<typeof getThemes>; openThemeStore:()=>void; showThemeTrial:()=>void}}>();
const tr = (zh:string, en:string) => props.model.language === 'en' ? en : zh;
const languages = ['system','zh-CN','en'] as const;
const icons = {system:Monitor,light:Sun,dark:Moon};
const labels = computed(() => ({system: tr('跟随系统','System'), 'zh-CN':'简体中文', en:'English', light:tr('浅色','Light'), dark:tr('深色','Dark')}));
const languageMode = ref(readLanguageMode());
const failedLanguage = ref(false);
function changeLanguage(mode: LanguageMode) {
    try {
        saveLanguageMode(mode);
        languageMode.value = mode;
        failedLanguage.value = false;
    } catch { failedLanguage.value = true; }
}

const source = ref('');
const assets = shallowRef<ThemeAssets>({});
const editing = ref(false);
const panel = useTemplateRef<HTMLDivElement>('panel');
const library = useTemplateRef<HTMLFieldSetElement>('library');
const local = computed(() => props.model.plugins.installed);
const currentLocal = computed(() => local.value.find(p => p.id === props.model.plugins.active));
onMounted(async () => {
    // The host can mount, discard and remount the view in one turn. Only
    // consume the handoff once this editor actually belongs to the window.
    await nextTick();
    if (!library.value?.isConnected) return;
    const draft = takeThemeDraft();
    if (draft) {
        begin(draft.source,draft.assets);
        void nextTick(() => panel.value?.scrollIntoView({block:'start'}));
    }
});
function fork() {
    const next = copyDraft({source:source.value,assets:assets.value},props.model.language);
    begin(next.source,next.assets);
}
function trial() {
    try {
        startThemeTrial({source:source.value,assets:assets.value});
        props.model.showThemeTrial();
    } catch (error) { issue.value = error; }
}
const busy = ref(false);
const session = ref(0);
const picker = useTemplateRef<HTMLInputElement>('picker');
const editor = useTemplateRef<HTMLTextAreaElement>('editor');
const issue = ref<unknown>();
const notice = ref('');
const deleting = ref('');
let pending = 0;
const draft = computed(() => {
    if (!editing.value || !source.value.trim()) return {};
    try { return {theme:previewTheme(source.value, assets.value)}; }
    catch (error) { return {error}; }
});
const existing = computed(() => props.model.plugins.installed.find(p=>p.id === draft.value.theme?.id));
const error = computed(() => issue.value || draft.value.error || props.model.plugins.error);
function reset() {
    pending++;
    issue.value = notice.value = deleting.value = '';
}
function update(raw: string, images: ThemeAssets) {
    reset();
    source.value = raw;
    assets.value = images;
}
function begin(raw: string, images: ThemeAssets = {}) {
    update(raw, images);
    session.value++;
    editing.value = true;
}
function create() {
    begin(JSON.stringify({
        schema:1, id:'local.theme-' + Date.now().toString(36), name:tr('我的主题','My theme'),
        author:tr('本机用户','Local author'), version:'1.0.0',
        light:{accent:'#1769DC'}, dark:{accent:'#66AAFF'},
    },null,2));
}
function close() {
    if (busy.value) return;
    update('', {});
    editing.value = false;
}
async function perform(task:()=>Promise<void>) {
    if (busy.value) return;
    reset();
    busy.value = true;
    try { await task(); }
    catch (e) { issue.value = e; }
    finally { busy.value = false; }
}
function edit(plugin:Theme) {
    perform(async () => {
        const images = await getThemeAssets(plugin.id);
        begin(JSON.stringify(plugin,null,2), {...images});
    });
}
function loadFile(event:Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    perform(async () => {
        const fileData = await readThemeFile(file);
        begin(fileData.source, fileData.assets);
        if (!fileData.source.trim()) issue.value = 'format';
    });
}
function change(run:()=>void | Promise<void>, message:string) {
    perform(async () => {
        await run();
        editing.value = false;
        update('', {});
        notice.value = message;
    });
}
function activate(id:string) {
    change(() => activateTheme(id), id ? tr('已应用主题','Theme applied') : tr('已恢复默认外观','Default appearance restored'));
}
function install() {
    if (!draft.value.theme) return;
    change(() => installTheme(source.value,assets.value),tr('已保存并启用主题','Theme saved and applied'));
}
function savePackage() {
    if (!draft.value.theme) return;
    perform(async () => {
        if (await exportThemeFile(source.value, assets.value)) {
            notice.value = tr('已导出主题包','Theme package exported');
        }
    });
}
function remove(plugin:Theme) {
    if (deleting.value !== plugin.id) { reset(); deleting.value = plugin.id; return; }
    change(() => removeTheme(plugin.id),tr('已移除主题','Theme removed'));
}
async function copy() {
    const ticket = pending;
    try {
        await copyText(source.value);
        if (ticket===pending) notice.value=tr('已复制 JSON','JSON copied');
    } catch {
        if (ticket!==pending) return;
        editor.value?.select();
        notice.value=tr('已选中内容，请按 '+shortcutKey+'+C 复制','Press '+shortcutKey+'+C to copy the selection');
    }
}
</script>

<template>
    <section class="studio-card settings-card look">
        <div class="look-preferences">
            <div>
                <h2 id="language-heading">{{ tr('语言 / Language','Language / 语言') }}</h2>
                <div role="group" aria-labelledby="language-heading" class="look-options">
                    <button v-for="mode in languages" :key="mode" :aria-pressed="languageMode === mode"
                        @click="changeLanguage(mode)">{{ labels[mode] }}</button>
                </div>
                <p class="settings-hint" v-if="failedLanguage" role="alert">{{ t('无法保存语言设置，请重试。') }}</p>
            </div>
            <div>
                <h2 id="appearance-heading">{{ t('外观') }}</h2>
                <div role="group" aria-labelledby="appearance-heading" class="look-options">
                    <button v-for="(icon,mode) in icons" :key="mode" :aria-pressed="model.theme.mode===mode"
                        @click="model.theme.setMode(mode)"><component :is="icon" :size="16"/>{{ labels[mode] }}</button>
                </div>
            </div>
        </div>

        <fieldset ref="library" class="theme-library" :disabled="busy" :aria-busy="busy" :aria-label="t('主题插件')">
        <div class="look-heading theme-heading">
            <div>
                <h2>{{ t('主题') }}</h2>
                <p>{{ currentLocal?.name ?? tr('默认外观','Default appearance') }}</p>
            </div>
            <button v-if="currentLocal" class="btn sm restore" :disabled="editing" @click="activate('')">{{ tr('恢复默认外观','Restore default') }}</button>
            <button class="btn sm theme-create" :disabled="editing" @click="create"><Plus :size="16"/>{{ tr('新建主题','New theme') }}</button>
            <button class="btn sm theme-import" :disabled="editing" @click="picker?.click()"><FileUp :size="16"/>{{ tr('导入主题','Import theme') }}</button>
            <input class="theme-file" type="file" hidden accept=".json,.zip,application/json,application/zip" ref="picker" @change="loadFile">
            <button class="btn sm theme-store-open" :disabled="editing" @click="model.openThemeStore()">
                <Store :size="15"/>{{ t('主题商店') }}
            </button>
        </div>
        <div v-if="local.length" class="plugin-list">
            <div v-for="plugin in local" :key="plugin.id" :class="{selected:plugin.id===model.plugins.active}">
                <button class="plugin" :aria-pressed="model.plugins.active===plugin.id" @click="activate(plugin.id)">
                    <i class="swatch" :style="{'--day':plugin.light.accent,'--night':plugin.dark.accent}"/>
                    <span><strong>{{ plugin.name }}</strong><small>{{ plugin.author }} · {{ plugin.version }}</small></span>
                    <Check :size="17" v-if="model.plugins.active===plugin.id"/>
                </button>
                <button class="tool" :aria-label="tr('编辑','Edit')+' '+plugin.name" :title="tr('编辑','Edit')"
                    @click="edit(plugin)"><Pencil :size="15"/></button>
                <button class="tool" :aria-label="tr('移除','Remove')+' '+plugin.name" :title="tr('移除','Remove')"
                    v-if="deleting!==plugin.id" @click="remove(plugin)"><Trash2 :size="15"/></button>
                <template v-else>
                    <button class="btn sm danger" @click="remove(plugin)">{{ tr('确认移除','Remove now') }}</button>
                    <button class="tool" :aria-label="t('取消')" @click="reset"><X :size="15"/></button>
                </template>
            </div>
        </div>
        <div v-if="editing" ref="panel" class="theme-editor" @keydown.esc.stop="close">
            <div class="look-heading">
                <strong>{{ draft.theme?.name || tr('主题预览','Theme preview') }}</strong>
                <button class="btn sm theme-fork" :disabled="!draft.theme" @click="fork">
                    <Copy :size="14"/>{{ tr('创建副本','Make a copy') }}
                </button>
                <button class="btn sm theme-try" :disabled="!draft.theme" @click="trial">
                    <Monitor :size="14"/>{{ tr('在工作台试用','Try on dashboard') }}
                </button>
                <button class="btn sm theme-export" :disabled="!draft.theme" @click="savePackage">
                    <Download :size="14"/>{{ tr('导出 ZIP','Export ZIP') }}
                </button>
                <button class="tool" :aria-label="t('关闭')" @click="close"><X :size="17"/></button>
            </div>
            <ThemeDesign :key="'design'+session" :source="source" :language="model.language" :assets="assets"
                         @update="update" />
            <ThemeImages :key="session" :source="source" :assets="assets" :theme="draft.theme"
                :language="model.language" @update="update" @run="perform" />
            <div class="look-heading code-heading">
                <div>
                    <label for="theme-manifest">{{ tr('主题配置','Theme JSON') }}</label>
                    <p>{{ tr('JSON 仅记录图片路径。分享含图片的主题请导出 ZIP。','JSON includes image paths only. Export a ZIP to share the images.') }}</p>
                </div>
                <button class="btn sm" @click="copy"><Copy :size="14"/>{{ tr('复制 JSON','Copy JSON') }}</button>
            </div>
            <textarea id="theme-manifest" ref="editor" v-model="source" aria-label="Theme JSON"
                spellcheck="false" maxlength="65537" @input="reset"></textarea>
            <div v-if="draft.theme" class="look-heading apply">
                <div>
                    <strong>{{ draft.theme.author }} · {{ draft.theme.id }} · {{ draft.theme.version }}</strong>
                    <p v-if="existing">{{ tr('将替换同 ID 的已安装版本','Replaces the installed theme with this ID') }} {{ existing.version }}</p>
                </div>
                <button class="btn" @click="close">{{ t('取消') }}</button>
                <button class="btn primary" @click="install">{{ existing ? tr('更新并应用','Update & apply') : tr('安装并应用','Install & apply') }}</button>
            </div>
        </div>
        </fieldset>
        <p v-if="error" role="alert">{{ themeError(error,model.language) }}</p>
        <p v-else-if="notice" role="status">{{ notice }}</p>
    </section>
</template>
<style scoped src="./appearance.css"></style>

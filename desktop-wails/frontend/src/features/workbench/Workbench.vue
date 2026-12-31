<script setup lang="ts">
import {pcSavesEnabled} from '../../lib/platform';
import {computed, ref} from 'vue';
import {
    ArrowRight, Boxes, ChevronRight, CircleHelp, CloudDownload, CloudUpload,
    FolderOpen, Gamepad2, HardDrive, History, Inbox, LoaderCircle, MessageCircle,
    Monitor, Plus, RefreshCw, Settings2, TriangleAlert, Wifi,
} from 'lucide-vue-next';
import {uiText as t} from '../../i18n';
import {isPS5TransferActive} from '../../hooks/usePS5Transfer';
import {themeText} from '../../theme/engine';
import {definitionForInstalled, platformLabelForModule} from '../../game-modules';
import {needsBackupPicker} from '../../game-modules/workspaces';
import {supportsLocalEditor} from '../../game-modules/installed';
import {openLink, officialGroup} from '../../lib/links';
import {history, nextAction, storage, units, type Model} from './model';

const props = defineProps<{model: Model}>();
const m = computed(() => props.model);
const showRecent = ref(false);
const active = computed(() => isPS5TransferActive(m.value.status));
const known = computed(() => m.value.status?.hostId || m.value.status?.host);
const local = computed(() => supportsLocalEditor(m.value.catalog));
const hero = computed(() => nextAction(m.value));
const rows = computed(() => history(m.value, showRecent.value));
const total = computed(() => m.value.settings?.diskTotal || 0);
const used = computed(() => Math.min(total.value, Math.max(0, total.value - (m.value.settings?.diskFree ?? total.value))));
const size = computed(() => m.value.backups.reduce((sum,b) => sum + b.size, 0));
const cards = computed(() => m.value.catalog.filter(entry => entry.compatible).map(entry => ({
    entry, module: definitionForInstalled(entry),
    authors: entry.authors?.map(a => a.name).filter(Boolean).join('、'),
    external: entry.kind === 'external',
})));
const title = (key:string, fallback:string) => themeText('workbench.' + key, m.value.language, t(fallback));
const groupError = ref(false);
async function group() {
    groupError.value = false;
    try { await openLink(officialGroup, m.value.bridged); } catch { groupError.value = true; }
}
const actions = computed(() => [
    ...(pcSavesEnabled ? [{icon: Monitor, name: t('PC 存档'), detail:t('打开 PC 存档目录与模块'), run:m.value.onOpenPC}] : []),
    {icon: CloudUpload, name:t('传回 PS5'), detail:t('在存档库选择要传回的备份'), run:m.value.onOpenSaves},
    {icon: Boxes, name:t('浏览模块'), detail:t('为游戏安装存档编辑器'), run:m.value.onOpenStore},
    {icon: MessageCircle, name:t('官方 QQ 群'), detail:t('反馈问题，交流存档与模块'), run:group},
]);
</script>
<template>
    <main class="desk" :lang="m.language">
        <header class="desk-head">
            <h1>{{ title('title','存档工作台') }}</h1>
            <div>
                <button class="btn" :disabled="local && (!m.bridged || m.busyOpen)" @click="local ? m.onOpen() : m.onOpenSaves()">
                    <FolderOpen :size="17"/>{{ local ? t('打开本地存档') : t('打开存档库') }}
                </button>
                <button class="btn primary" @click="m.onOpenDevices()"><CloudDownload :size="18"/>{{ t('从 PS5 下载') }}</button>
            </div>
        </header>
        <div class="desk-grid">
            <section class="landscape" :aria-label="hero.label">
                <span><History :size="16"/>{{ hero.label }}</span>
                <h2 :title="hero.title">{{ hero.title }}</h2>
                <p :title="hero.detail">{{ hero.detail }}</p>
                <div>
                    <button :disabled="hero.disabled" @click="hero.run()">{{ hero.primary }}<ArrowRight :size="16"/></button>
                    <button @click="hero.more()">{{ hero.secondary }}</button>
                </div>
            </section>
            <section class="desk-card device">
                <div class="desk-title">
                    <h2>{{ title('devices','主机与存储') }}</h2>
                    <button class="link" :title="t('存储设置')" :aria-label="t('存储设置')" @click="m.onOpenSettings()"><Settings2 :size="17"/></button>
                </div>
                <button class="device-action" @click="m.onOpenDevices()" :title="m.status?.message || t('管理设备')">
                    <i><Gamepad2 :size="25"/></i>
                    <span>
                        <strong>{{ known ? m.status?.name || t('PS5 主机') : 'PlayStation 5' }}</strong>
                        <small :class="{live: active}"><Wifi :size="13" v-if="active"/>
                            {{ active ? m.status?.message || t('传输中') : known ? t('最近会话') : m.bridged ? t('待配对') : t('未连接引擎') }}
                        </small>
                    </span>
                    <ChevronRight :size="16"/>
                </button>
                <div class="disk" :title="m.settings?.backupRoot">
                    <strong><HardDrive :size="16"/>{{ title('storage','本地存储') }}</strong>
                    <small v-if="total">{{ storage(used) }} / {{ storage(total) }}</small>
                    <progress v-if="total" :value="used" :max="total" :aria-label="t('备份所在磁盘已用空间')"/>
                    <small>{{ t('存档备份占用') }} {{ storage(size) }} · {{ units(m.backups.length,'个本机备份','local backup') }}</small>
                </div>
            </section>
            <section class="desk-card history">
                <div class="desk-title history-head">
                    <button :aria-pressed="!showRecent" @click="showRecent=false">{{ title('backups','最近存档') }}</button>
                    <button :aria-pressed="showRecent" @click="showRecent=true">{{ title('recent','最近打开') }}</button>
                    <button class="link" @click="m.onOpenSaves()">{{ t('查看全部') }}<ArrowRight :size="15"/></button>
                </div>
                <div v-if="!showRecent && m.error" role="alert" class="desk-empty">
                    <TriangleAlert/><strong>{{ t('读取备份失败') }}</strong>
                    <small>{{ m.error }}</small>
                    <button class="link" :disabled="m.loading" @click="m.refresh()"><RefreshCw :size="15"/>{{ t('重试') }}</button>
                </div>
                <div v-else-if="!showRecent && m.loading && !rows.length" role="status" class="desk-empty">
                    <LoaderCircle/>{{ t('正在读取备份') }}
                </div>
                <div v-else-if="!rows.length" class="desk-empty">
                    <i><Inbox :size="25"/></i>
                    <strong>{{ showRecent ? t('还没有打开记录') : t('还没有下载的存档备份') }}</strong>
                    <small>{{ showRecent ? t('打开存档后，最近文件会出现在这里。') : t('在设备页配对 PS5 并下载后，最近备份会出现在这里。') }}</small>
                    <button v-if="showRecent" :disabled="local && (!m.bridged || m.busyOpen)" class="link"
                        @click="local ? m.onOpen() : m.onOpenSaves()">{{ local ? t('打开存档') : t('打开存档库') }}<ArrowRight :size="15"/></button>
                    <button v-else class="link" @click="m.onOpenDevices()">{{ t('管理主机') }}<ArrowRight :size="15"/></button>
                </div>
                <div v-else class="desk-rows" :aria-busy="m.busyOpen">
                    <button v-for="(row, idx) in rows" :key="row.key" class="save-row" :disabled="row.disabled" :title="row.path" @click="row.run()">
                        <i :data-tone="idx">
                            <Gamepad2 :size="22"/>
                            <img v-if="row.image" :src="row.image" :key="row.image" alt="" referrerpolicy="no-referrer" @error="($event.target as HTMLImageElement).hidden=true">
                        </i>
                        <span><strong>{{ row.title }}</strong><small>{{ row.detail }}</small></span>
                        <small>{{ row.info }}</small><small>{{ row.date }}</small><ChevronRight :size="16"/>
                    </button>
                </div>
                <small role="status" v-if="m.busyOpen">{{ t('正在读取存档…') }}</small>
            </section>
            <section class="desk-card quick">
                <div class="desk-title"><h2>{{ title('quick','快捷操作') }}</h2></div>
                <button v-for="(item,idx) in actions" :key="idx" @click="item.run()">
                    <i :data-tone="idx"><component :is="item.icon" :size="19"/></i>
                    <span><strong>{{ item.name }}</strong><small>{{ item.detail }}</small></span>
                    <ChevronRight :size="16"/>
                </button>
                <small v-if="groupError" role="alert">{{ t('无法打开链接') }}</small>
            </section>
        </div>
        <section class="desk-card editors">
            <div class="desk-title">
                <h2>{{ title('games','我的编辑器') }}</h2>
                <button class="link" @click="m.onOpenDocs()"><CircleHelp :size="15"/>{{ t('查看安装与使用指南') }}</button>
                <button class="link" @click="m.onOpenLibrary()">{{ t('游戏库') }}<ArrowRight :size="15"/></button>
            </div>
            <div class="editor-list">
                <article v-for="{entry,module,external,authors} in cards" :key="module.id">
                    <i><Gamepad2/><img v-if="entry.coverDataUrl || entry.iconDataUrl || module.cover" alt=""
                        :src="entry.coverDataUrl || entry.iconDataUrl || module.cover" referrerpolicy="no-referrer"
                        @error="($event.target as HTMLImageElement).hidden=true"/></i>
                    <span :title="module.subtitle">
                        <strong>{{ module.name }}</strong>
                        <small>{{ [platformLabelForModule(module),authors,entry.language].filter(Boolean).join(' · ') }}</small>
                    </span>
                    <button class="btn sm" :disabled="external && (!m.bridged || entry.status==='starting' || (entry.status==='error' && entry.running))"
                        @click="external ? m.onLaunchModule(module.id) : m.onOpenWorkspace(module.id)">
                        {{ !external ? t('打开工作区') : entry.running ? t('打开编辑器') : needsBackupPicker(entry) ? t('选择存档') : t('启动编辑器') }}
                    </button>
                    <button v-if="!external" class="btn sm" :disabled="!m.bridged || m.busyOpen"
                        @click="m.opened && m.activeGameId===module.id ? m.onContinue() : m.onOpenGame(module.id)">
                        {{ m.opened && m.activeGameId===module.id ? t('继续编辑') : t('打开存档') }}
                    </button>
                </article>
                <button class="add-editor" @click="m.onOpenStore()"><Plus :size="18"/>{{ t('安装编辑器') }}</button>
            </div>
        </section>
    </main>
</template>
<style scoped src="./desk.css"></style>

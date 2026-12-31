<script setup lang="ts">
import {computed, onBeforeUnmount, ref, shallowRef, watch} from 'vue';
import {
    Check, ChevronLeft, ChevronRight, CloudOff, Download, FolderHeart, LoaderCircle,
    Palette, RefreshCw, RotateCcw, Search, SearchX, Upload, X,
} from 'lucide-vue-next';
import {activateTheme, getThemes, themeError} from '../theme/engine';
import {compareVersion, getStoreCover, listStoreThemes, type StoreItem, type StoreTheme} from '../theme/store';
import ThemeStoreCover from './ThemeStoreCover.vue';
import ThemeStoreDetail from './ThemeStoreDetail.vue';

const props = defineProps<{model:{
    language: string;
    plugins: ReturnType<typeof getThemes>;
    onManage: () => void;
    onSubmit: () => void;
    onCustomize: (loaded: StoreTheme) => void;
}}>();
const tr = (zh:string, en:string) => props.model.language === 'en' ? en : zh;
const catalog = shallowRef<StoreItem[]>([]);
const spotlight = computed(() => catalog.value.length === 1);
const selected = shallowRef<StoreItem>();
const covers = ref<Record<string,string>>({});
const online = ref(false);
const loading = ref(true);
const error = ref('');
const query = ref('');
const filter = ref<'all' | 'installed' | 'updates'>('all');
const sort = ref<'latest' | 'downloads' | 'name'>('latest');
const tag = ref('');
const page = ref(1);
const pageSize = 12;
const local = computed(() => new Map(props.model.plugins.installed.map(t => [t.id,t])));
function installed(item: StoreItem) {
    return local.value.has(item.id);
}
function update(item: StoreItem) {
    const current = local.value.get(item.id);
    return !!current && compareVersion(item.version,current.version)>0;
}
const filters = computed(() => [
    {id:'all', name:tr('全部主题','All themes'), count:catalog.value.length},
    {id:'installed', name:tr('已安装','Installed'), count:catalog.value.filter(installed).length},
    {id:'updates', name:tr('可更新','Updates'), count:catalog.value.filter(update).length},
] as const);
const tags = computed(() => [...new Set(catalog.value.flatMap(t => t.tags))]);
const active = computed(() => local.value.get(props.model.plugins.active));
// Match title punctuation and full-width characters without per-theme aliases.
const searchable = (value:string) => value.normalize('NFKC').toLowerCase().replace(/[\p{P}\p{S}]/gu,'');
const searchText = computed(() => new Map(catalog.value.map(item => [
    item.key, searchable([item.name,item.author,item.description,item.id,...item.tags].join(' ')),
])));
const results = computed(() => {
    const parts = searchable(query.value).trim().split(/\s+/);
    return catalog.value.filter(item => {
        if (filter.value==='updates' && !update(item)) return false;
        if (filter.value==='installed' && !installed(item)) return false;
        if (tag.value && !item.tags.includes(tag.value)) return false;
        return parts.every(part => searchText.value.get(item.key)?.includes(part));
    }).sort((a,b) => {
        if (sort.value==='name') return a.name.localeCompare(b.name,props.model.language);
        if (sort.value==='downloads' && a.downloads!==b.downloads) return b.downloads-a.downloads;
        return (Date.parse(b.updatedAt)||0)-(Date.parse(a.updatedAt)||0);
    });
});
const pages = computed(() => Math.ceil(results.value.length/pageSize));
const visible = computed(() => results.value.slice((page.value-1)*pageSize, page.value*pageSize));
watch([query,filter,sort,tag], () => { page.value = 1; });
watch(pages, count => { page.value = Math.min(page.value,Math.max(1,count)); });
function clear() {
    query.value = tag.value = '';
    filter.value = 'all';
}

// Don't keep high-resolution artwork for the entire catalog. Keep only the
// current page and limit concurrent local bridge calls to three.
let request = 0;
let artRequest = 0;
const coverKey = (item: StoreItem) => item.key + ':' + item.sha256;
watch(visible, items => {
    const ticket = ++artRequest;
    const loaded: Record<string,string> = {};
    const queue: StoreItem[] = [];
    for (const item of items) {
        const key = coverKey(item);
        if (covers.value[key]) loaded[key] = covers.value[key];
        else if (item.hasCover) queue.push(item);
    }
    covers.value = loaded;
    async function readCovers() {
        while (queue.length && ticket===artRequest) {
            const item = queue.shift()!;
            try {
                const src = await getStoreCover(item);
                if (ticket===artRequest && src) covers.value[coverKey(item)] = src;
            } catch { /* Keep the palette preview if this cover is unavailable. */ }
        }
    }
    for (let i=0; i<3; i++) void readCovers();
});
async function refresh() {
    const ticket = ++request;
    loading.value = true;
    error.value = '';
    try {
        const result = await listStoreThemes(props.model.language);
        if (ticket!==request) return;
        catalog.value = result.items;
        online.value = result.online;
        if (!tags.value.includes(tag.value)) tag.value = '';
    } catch (e) {
        if (ticket!==request) return;
        online.value = false;
        error.value = themeError(e,props.model.language);
    } finally {
        if (ticket===request) loading.value = false;
    }
}
watch(() => props.model.language,refresh,{immediate:true});
onBeforeUnmount(() => { request++; artRequest++; });
async function resetDefault() {
    try { await activateTheme(''); }
    catch (e) { error.value = themeError(e,props.model.language); }
}
</script>

<template>
    <main class="studio-page theme-store">
        <header class="gallery-heading">
            <div>
                <h1 class="studio-page-title">{{ tr('主题商店','Theme store') }}</h1>
                <p class="connection" role="status">
                    <LoaderCircle v-if="loading" :size="14" class="store-spin"/>
                    <span v-else-if="online" class="live-dot"/>
                    <CloudOff v-else :size="14"/>
                    {{ loading ? tr('正在获取主题…','Loading themes…') :
                        online ? tr('商店在线','Store online') : tr('商店暂时离线','Store offline') }}
                </p>
            </div>
            <div class="tools">
                <button class="btn icon-only store-refresh" :title="tr('刷新商店','Refresh store')"
                    :aria-label="tr('刷新商店','Refresh store')" :disabled="loading" @click="refresh">
                    <RefreshCw :size="15" :class="{'store-spin':loading}"/>
                </button>
                <button class="btn store-manage" @click="model.onManage()"><FolderHeart :size="16"/>{{ tr('我的主题','My themes') }}</button>
                <button class="btn primary store-submit" @click="model.onSubmit()"><Upload :size="16"/>{{ tr('投稿主题','Submit theme') }}</button>
            </div>
        </header>
        <div v-if="error" class="gallery-error" role="alert">
            {{ error }}
            <button class="btn sm store-retry" :disabled="loading" @click="refresh">{{ tr('重试','Retry') }}</button>
        </div>
        <div v-if="catalog.length" class="toolbar">
            <div class="filters" role="group" :aria-label="tr('安装状态','Installation status')">
                <button v-for="tab in filters" :key="tab.id" class="store-filter" :data-filter="tab.id"
                    :aria-pressed="filter===tab.id" @click="filter=tab.id">
                    {{ tab.name }} <span>{{ tab.count }}</span>
                </button>
            </div>
            <div class="tools search-tools">
                <div class="store-search">
                    <Search :size="15"/>
                    <input v-model="query" maxlength="120" :placeholder="tr('搜索主题、作者或标签','Search themes, authors or tags')"
                        :aria-label="tr('搜索主题、作者或标签','Search themes, authors or tags')" @keydown.esc.stop="query=''"/>
                    <button v-if="query" :aria-label="tr('清空搜索','Clear search')" @click="query=''"><X :size="14"/></button>
                </div>
                <select v-model="sort" class="store-sort" :aria-label="tr('排序','Sort themes')">
                    <option value="latest">{{ tr('最新发布','Latest') }}</option>
                    <option value="downloads">{{ tr('下载最多','Most downloaded') }}</option>
                    <option value="name">{{ tr('按名称','Name') }}</option>
                </select>
            </div>
        </div>
        <div v-if="tags.length || active" class="tag-line">
            <div v-if="tags.length" class="tags" role="group" :aria-label="tr('按标签筛选','Filter by tag')">
                <button class="store-tag" data-tag="" :aria-pressed="!tag" @click="tag=''">{{ tr('全部标签','All tags') }}</button>
                <button v-for="name in tags" :key="name" class="store-tag" :title="name" :data-tag="name"
                    :aria-pressed="tag===name" @click="tag=tag===name?'':name">{{ name }}</button>
            </div>
            <div v-if="active" class="currently">
                <span :title="active.name"><Check :size="13"/>{{ active.name }}</span>
                <button class="store-default" @click="resetDefault"><RotateCcw :size="13"/>{{ tr('恢复默认','Restore default') }}</button>
            </div>
        </div>
        <section v-if="visible.length" class="gallery" :class="{quartet:visible.length===4,spotlight}"
            :aria-label="tr('主题列表','Theme gallery')" :aria-busy="loading">
            <article v-for="item in visible" :key="item.key" class="store-card" :data-theme-id="item.id">
                <div class="artwork">
                    <ThemeStoreCover :src="covers[coverKey(item)]"/>
                </div>
                <div class="info">
                    <div class="name-line">
                        <h2><button class="store-open" :title="item.name" aria-haspopup="dialog"
                            @click="selected=item">{{ item.name }}</button></h2>
                        <span v-if="update(item)" class="state">{{ tr('可更新','Update') }}</span>
                        <span v-else-if="model.plugins.active===item.id" class="state applied"><Check :size="12"/>{{ tr('使用中','Active') }}</span>
                        <span v-else-if="installed(item)" class="state saved">{{ tr('已安装','Installed') }}</span>
                        <ChevronRight v-else-if="!spotlight" :size="17"/>
                    </div>
                    <div class="byline">
                        <span :title="item.author">{{ item.author }}</span><span>v{{ item.version }}</span>
                        <small :aria-label="tr('下载量','Downloads')"><Download :size="13"/>{{ item.downloads.toLocaleString(model.language) }}</small>
                    </div>
                    <p v-if="item.description">{{ item.description }}</p>
                    <div v-if="item.tags.length" class="card-tags">
                        <span v-for="label in item.tags.slice(0,3)" :key="label">{{ label }}</span>
                    </div>
                    <span v-if="spotlight" class="spotlight-open" aria-hidden="true">
                        {{ tr('查看主题','View theme') }}<ChevronRight :size="16"/>
                    </span>
                </div>
            </article>
        </section>
        <div v-else-if="loading" class="empty"><LoaderCircle :size="26" class="store-spin"/></div>
        <div v-else-if="!online" class="empty store-offline" role="status">
            <CloudOff :size="32"/>
            <strong>{{ tr('暂时无法连接主题商店','Cannot reach the theme store') }}</strong>
            <p>{{ tr('请检查网络后重试。离线时仍可在「我的主题」中使用或导入本地主题。','Check your connection and try again. You can still use or import local themes in My themes.') }}</p>
            <button class="btn store-retry" @click="refresh"><RefreshCw :size="15"/>{{ tr('重新连接','Reconnect') }}</button>
        </div>
        <div v-else-if="!catalog.length" class="empty store-empty" role="status">
            <Palette :size="32"/>
            <strong>{{ tr('暂无上架主题','No themes published yet') }}</strong>
            <p>{{ tr('投稿通过审核后会在这里展示。你也可以在「我的主题」中导入本地主题包。','Approved submissions will appear here. You can also import a local package in My themes.') }}</p>
            <button class="btn store-retry" @click="refresh"><RefreshCw :size="15"/>{{ tr('刷新列表','Refresh list') }}</button>
        </div>
        <div v-else-if="!error" class="empty">
            <SearchX :size="32"/>
            <strong>{{ !query && !tag && filter==='updates' ? tr('暂无可用更新','No updates available') :
                !query && !tag && filter==='installed' ? tr('还没有安装商店主题','No store themes installed') :
                tr('没有匹配的主题','No matching themes') }}</strong>
            <button class="btn" @click="clear">{{ tr('查看全部主题','View all themes') }}</button>
        </div>
        <nav v-if="pages>1" class="paging" :aria-label="tr('主题分页','Theme pages')">
            <button class="btn icon-only" :disabled="page===1" :aria-label="tr('上一页','Previous page')" @click="page--"><ChevronLeft :size="16"/></button>
            {{ page }} / {{ pages }}
            <button class="btn icon-only" :disabled="page===pages" :aria-label="tr('下一页','Next page')" @click="page++"><ChevronRight :size="16"/></button>
        </nav>
        <ThemeStoreDetail v-if="selected" :item="selected" :language="model.language" :plugins="model.plugins"
            :cover="covers[coverKey(selected)]" @dismiss="selected=undefined" @customize="model.onCustomize" @manage="model.onManage"/>
    </main>
</template>

<style scoped src="./ThemeStore.css"></style>

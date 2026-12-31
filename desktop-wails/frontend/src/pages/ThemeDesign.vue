<script setup lang="ts">
import {computed, ref} from 'vue';
import {LayoutPanelTop, Palette, Type} from 'lucide-vue-next';
import type {Theme, ThemeAssets} from '../theme/engine';
import {visualLabel, visualSlots} from '../theme/visuals';

const props=defineProps<{source:string; language:string; assets:ThemeAssets}>();
const emit=defineEmits<{update:[source:string, assets:ThemeAssets]}>();
const tr=(zh:string,en:string)=>props.language==='en'?en:zh;
const tab=ref<'home'|'palette'|'text'>('home');
const writing=ref(props.language);
const label=ref('workbench.title');
const config=computed<Theme|undefined>(()=>{
    try {
        const raw=JSON.parse(props.source);
        if (!raw || !['light','dark'].every(k=>raw[k] && typeof raw[k]==='object' && !Array.isArray(raw[k]))) return;
        return raw;
    } catch { return; }
});
const titles=computed<Record<string,string>>(()=>({
    'workbench.title':tr('工作台标题','Dashboard title'),
    'nav.brand':tr('品牌名称','Brand name'),
    'nav.search':tr('搜索框','Search'),
    'nav.workspace':tr('工作区分组','Workspace heading'),
    'nav.resources':tr('资源分组','Resources heading'),
    'nav.support':tr('导航 · 支持这个项目','Navigation · Support this project'),
    'workbench.devices':tr('主机与存储','Console and storage'),
    'workbench.storage':tr('本地存储','Local storage'),
    'workbench.backups':tr('最近存档','Recent saves'),
    'workbench.recent':tr('最近打开','Recently opened'),
    'workbench.quick':tr('快捷操作','Shortcuts'),
    'workbench.games':tr('我的编辑器','My editors'),
    'workbench.emptyTitle':tr('空状态标题','Empty state heading'),
    'workbench.emptyHint':tr('空状态说明','Empty state message'),
    ...Object.fromEntries(visualSlots.filter(s=>s.startsWith('nav.')).map(s=>[s,
        tr('导航 · ','Navigation · ')+visualLabel(s,props.language).replace(/图标$| icon$/,'')])),
}));
const modes=['light','dark'] as const;
const colors=computed(()=>[
    ['accent',tr('强调色','Accent')],['bg',tr('背景','Background')],
    ['panel',tr('卡片','Surface')],['text',tr('文字','Text')],
] as const);
const value=(e:Event)=>(e.target as HTMLInputElement).value;
function edit(keys:string[], val:string|number) {
    const next=JSON.parse(props.source);
    let parent=next;
    for (const k of keys.slice(0,-1)) {
        if (!parent[k] || typeof parent[k]!=='object' || Array.isArray(parent[k])) parent[k]={};
        parent=parent[k];
    }
    const key=keys[keys.length-1];
    if (val==='') delete parent[key]; else parent[key]=val;
    emit('update',JSON.stringify(next,null,2),props.assets);
}
const max=computed(()=>label.value==='workbench.emptyHint'?120:
    ['nav.brand','nav.search'].includes(label.value)?16:label.value.startsWith('nav.')?24:48);
const defaultPalette={light:{bg:'#f1f5fb',panel:'#ffffff',text:'#142034',accent:'#1769dc'},
    dark:{bg:'#0c1018',panel:'#151b27',text:'#f4f7fd',accent:'#66aaff'}};
</script>

<template>
    <section v-if="config" class="design">
        <div class="design-tabs">
            <button class="design-home" :aria-pressed="tab==='home'" @click="tab='home'"><LayoutPanelTop :size="15"/>{{ tr('工作台','Dashboard') }}</button>
            <button class="design-palette" :aria-pressed="tab==='palette'" @click="tab='palette'"><Palette :size="15"/>{{ tr('配色和字体','Colors & fonts') }}</button>
            <button class="design-text" :aria-pressed="tab==='text'" @click="tab='text'"><Type :size="15"/>{{ tr('文字和作者','Labels & author') }}</button>
        </div>
        <div v-if="tab==='home'" class="design-row">
            <label>{{ tr('主题名称','Theme name') }}
                <input class="design-name" :value="config.name" maxlength="48" @input="edit(['name'],value($event))"/>
            </label>
            <label>{{ tr('工作台标题','Dashboard title') }}
                <input class="design-title" maxlength="48" :placeholder="tr('存档工作台','Dashboard')"
                    :value="config.text?.[language]?.['workbench.title'] ?? ''" @input="edit(['text',language,'workbench.title'],value($event))"/>
            </label>
            <label>{{ tr('横幅布局','Banner layout') }}
                <select class="design-layout" :value="config.visuals?.hero?.layout ?? 'classic'" @change="edit(['visuals','hero','layout'],value($event))">
                    <option value="classic">{{ tr('经典分栏','Classic') }}</option><option value="wide">{{ tr('全宽横幅','Full width') }}</option>
                </select>
            </label>
            <label>{{ tr('横幅文字位置','Banner text') }}
                <select class="design-align" :value="config.visuals?.hero?.align ?? 'left'" @change="edit(['visuals','hero','align'],value($event))">
                    <option value="left">{{ tr('靠左','Left') }}</option><option value="right">{{ tr('靠右','Right') }}</option>
                </select>
            </label>
        </div>
        <template v-else-if="tab==='palette'">
            <div class="palettes">
                <div v-for="mode in modes" :key="mode" class="swatches">
                    <b>{{ mode==='dark'?tr('深色','Dark'):tr('浅色','Light') }}</b>
                    <label v-for="[key,caption] in colors" :key="key">
                        <input type="color" :value="config[mode][key] ?? defaultPalette[mode][key]" @input="edit([mode,key],value($event))"/>
                        {{ caption }}
                    </label>
                </div>
            </div>
            <div class="design-row">
                <label>{{ tr('字体','Font') }}
                    <select :value="config.font || 'system'" @change="edit(['font'],value($event))">
                        <option value="system">{{ tr('系统','System') }}</option><option value="serif">{{ tr('衬线','Serif') }}</option><option value="mono">{{ tr('等宽','Monospace') }}</option>
                    </select>
                </label>
                <label>{{ tr('字号','Font size') }} · {{ config.fontSize ?? 14 }} px
                    <input type="range" min="12" max="16" :value="config.fontSize ?? 14" @input="edit(['fontSize'],+value($event))"/>
                </label>
                <label>{{ tr('圆角','Radius') }} · {{ config.radius ?? 10 }} px
                    <input type="range" min="0" max="20" :value="config.radius ?? 10" @input="edit(['radius'],+value($event))"/>
                </label>
            </div>
        </template>
        <template v-else>
            <div class="design-row">
                <label>{{ tr('作者','Author') }}<input :value="config.author" maxlength="48" @input="edit(['author'],value($event))"/></label>
                <label>{{ tr('主题 ID','Theme ID') }}<input :value="config.id" maxlength="64" @input="edit(['id'],value($event))"/></label>
                <label>{{ tr('版本','Version') }}<input :value="config.version" @input="edit(['version'],value($event))"/></label>
            </div>
            <div class="design-row">
                <label>{{ tr('文案语言','Language') }}<select v-model="writing"><option value="zh-CN">简体中文</option><option value="en">English</option></select></label>
                <label>{{ tr('文字位置','Label') }}<select v-model="label"><option v-for="(v,k) in titles" :key="k" :value="k">{{ v }}</option></select></label>
                <label>{{ tr('自定义文字','Custom label') }}<input :maxlength="max" :value="config.text?.[writing]?.[label] ?? ''"
                    :placeholder="tr('留空使用默认文字','Empty uses the default')" @input="edit(['text',writing,label],value($event))"/></label>
            </div>
        </template>
    </section>
</template>

<style scoped>
.design { display:grid; gap:12px; padding-bottom:16px; margin-bottom:16px; border-bottom:1px solid var(--border); }
.design-tabs,.swatches,.swatches label { display:flex; align-items:center; gap:6px; flex-wrap:wrap; }
.design-tabs button { display:flex; align-items:center; gap:6px; font:600 13px/1.4 var(--font-sans); border-radius:8px;
    background:transparent; color:var(--text-dim); border:none; padding:7px 11px; cursor:pointer; }
.design-tabs button:hover { background:var(--panel-2); }
.design-tabs button[aria-pressed=true] { background:var(--accent-soft); color:var(--accent-text); }
.design-row,.palettes { display:grid; gap:12px; grid-template-columns:repeat(auto-fit,minmax(min(165px,100%),1fr)); }
.design-row label { display:grid; gap:5px; min-width:0; font-size:12px; color:var(--text-dim); }
.design-row :is(select,input) { box-sizing:border-box; min-width:0; width:100%; font:inherit; color:var(--text); height:34px;
    accent-color:var(--accent); border:1px solid var(--border-strong); background:var(--panel); padding:4px 8px; border-radius:7px; }
.palettes { grid-template-columns:repeat(auto-fit,minmax(min(350px,100%),1fr)); }
.swatches { gap:8px 14px; font-size:12px; }
.swatches input { width:26px; height:26px; padding:1px; background:var(--panel); border:1px solid var(--border); border-radius:6px; cursor:pointer; }
</style>

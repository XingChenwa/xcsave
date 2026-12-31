<script setup lang="ts">
import {computed, h, type FunctionalComponent} from 'vue';
import {LayoutGrid, Search, Sun, Moon, ArrowRight} from 'lucide-vue-next';
import {baseFill, imageEffects, visualLayers, visualSurfaceStyle, visualLabel, type VisualSlot} from '../theme/visuals';
import type {Theme, ThemeAssets} from '../theme/engine';

const props = defineProps<{theme:Theme; assets:ThemeAssets; language:string; slotName:VisualSlot}>();
const tr = (zh:string,en:string) => props.language === 'en' ? en : zh;
const modes = ['light','dark'] as const;
const main = computed<VisualSlot>(() => props.slotName.startsWith('workbench.') || props.slotName === 'card' ? props.slotName : 'hero');
const icon = computed<VisualSlot>(() => props.slotName.startsWith('nav.') ? props.slotName : 'nav.workbench');
const fontFamily = computed(() => ({serif:'serif',mono:'monospace',system:'system-ui'})[props.theme.font]);
const Surface:FunctionalComponent<{area:VisualSlot; dark:boolean}> = ({area, dark}, {slots}) => {
    const style = props.theme.visuals?.[area];
    const layers = visualLayers(style, props.assets, dark);
    const hideDefault = layers.length && (area === 'logo' || area.startsWith('nav.'));
    return h('div', {
        class:'sample-layer',
        style:{...visualSurfaceStyle(style, dark, baseFill(area, props.theme[dark?'dark':'light'])),
            ...(style?.layout==='wide'?{flexBasis:'100%'}:{}),
            ...(style?.align==='right'?{justifyItems:'end',textAlign:'right','--scrim-angle':'270deg'}:{})},
        'data-area':area,
    }, [
        ...layers.map(layer => h('i',{style:{...layer,...imageEffects(style)}})),
        hideDefault ? null : slots.default?.(),
    ]);
};
Surface.props = ['area','dark'];
</script>

<template>
    <div class="samples">
        <div v-for="mode in modes" :key="mode" class="mode-sample"
             :style="{'--paper':theme[mode].bg,'--surface':theme[mode].panel,'--ink':theme[mode].text,
                '--highlight':theme[mode].accent,'--round':theme.radius+'px',fontFamily,fontSize:theme.fontSize+'px'}">
            <div class="caption"><component :is="mode==='dark'?Moon:Sun" :size="13"/>
                {{ mode==='dark'?tr('深色','Dark'):tr('浅色','Light') }}
                <span>{{ visualLabel(slotName,language) }}</span>
            </div>
            <div class="mini-window" :class="{'show-background':slotName==='background'}">
                <Surface area="sidebar" :dark="mode==='dark'" class="mini-side">
                    <Surface area="logo" :dark="mode==='dark'" class="mini-logo">
                        <img src="/brand-icon.png" alt=""/>
                    </Surface>
                    <Surface area="active" :dark="mode==='dark'" class="mini-active">
                        <Surface :area="icon" :dark="mode==='dark'" class="mini-icon"><LayoutGrid :size="16"/></Surface>
                    </Surface>
                    <span></span><span></span>
                </Surface>
                <Surface area="topbar" :dark="mode==='dark'" class="mini-top">
                    <strong>{{ theme.text[language]?.['workbench.title'] || tr('存档工作台','Dashboard') }}</strong>
                    <Surface area="search" :dark="mode==='dark'" class="mini-search"><Search :size="12"/></Surface>
                </Surface>
                <Surface area="background" :dark="mode==='dark'" class="mini-body">
                    <Surface v-if="slotName!=='background'" :area="main" :dark="mode==='dark'" class="mini-card">
                        <strong>{{ main==='hero' ? theme.text[language]?.['workbench.quick'] || tr('快捷操作','Quick actions') :
                            visualLabel(main,language) }}</strong>
                        <Surface :area="slotName==='button'?'button':'primary'" :dark="mode==='dark'" class="mini-button">
                            <ArrowRight :size="15"/>
                        </Surface>
                    </Surface>
                </Surface>
            </div>
        </div>
    </div>
</template>

<style scoped>
.samples { min-width:0; display:grid; align-content:start; gap:12px; }
.mode-sample { min-width:0; }
.caption { display:flex; align-items:center; gap:5px; font:600 12px/18px var(--font-sans); margin-bottom:6px; }
.caption span { margin-left:auto; font-weight:400; color:var(--text-dim); }
.mini-window { display:grid; grid-template-columns:52px minmax(0,1fr); grid-template-rows:32px 102px; background:var(--paper); color:var(--ink); border:1px solid var(--border); border-radius:var(--radius-md); overflow:hidden; }
.mini-window :deep(.sample-layer) { position:relative; isolation:isolate; min-width:0; }
.mini-window.show-background { grid-template-rows:32px clamp(134px,21cqw,235px); }
.mini-window.show-background .mini-body { overflow:hidden; }
.mini-window :deep(.sample-layer>i) { position:absolute; inset:0; z-index:-1; pointer-events:none; border-radius:inherit; }
.mini-side { grid-row:1/-1; display:flex; flex-direction:column; align-items:center; gap:8px; padding:7px; background:var(--surface); }
.mini-logo,.mini-logo img { width:26px; height:26px; border-radius:6px; }
.mini-active { display:grid; place-items:center; height:30px; width:100%; border-radius:6px; color:var(--highlight); background:color-mix(in srgb,var(--highlight) 12%,transparent); }
.mini-icon { width:16px; height:16px; }
.mini-side span { width:17px; height:4px; border-radius:3px; background:currentColor; opacity:.2; margin:4px; }
.mini-top { display:flex; align-items:center; justify-content:space-between; padding:0 10px; gap:8px; background:var(--surface); font-size:.77em; }
.mini-window strong { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
.mini-search { display:flex; align-items:center; flex:none; width:32%; height:18px; border-radius:5px; background:var(--paper); padding:0 5px; }
.mini-body { display:flex; align-items:center; padding:12px; background:var(--paper); }
.mini-card { flex:0 1 72%; display:grid; gap:6px; padding:10px; font-size:.86em; background:var(--surface); border-radius:var(--round); }
.mini-card[data-area=hero] { background:#143462; color:white; }
.mini-card[data-area=hero]::after { content:''; position:absolute; inset:0; z-index:-1; border-radius:inherit; background:linear-gradient(var(--scrim-angle,90deg),#06142fdb,#06142fb3 37%,#06142f44 80%,#06142f14); }
.mini-button { display:grid; place-items:center; background:var(--highlight); color:var(--surface); width:46px; height:21px; border-radius:5px; }
.mini-button[data-area=button] { color:var(--ink); background:var(--surface); }
@container (min-width:550px) and (max-width:750px) { .samples { grid-template-columns:repeat(2,minmax(0,1fr)); } }
</style>

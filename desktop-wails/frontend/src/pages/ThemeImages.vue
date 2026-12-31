<script setup lang="ts">
import {computed, ref, useTemplateRef, watch} from 'vue';
import {ImagePlus, Moon, Sun, Trash2, RotateCcw} from 'lucide-vue-next';
import {
    addThemeImage, visualLabel, visualSlots, type Theme, type ThemeAssets, type VisualSlot, type VisualStyle,
} from '../theme/engine';
import ThemeSamples from './ThemeSamples.vue';

const props = defineProps<{source:string; theme?:Theme; assets:ThemeAssets; language:string}>();
const emit = defineEmits<{
    update:[source:string, assets:ThemeAssets];
    run:[task:()=>Promise<void>];
}>();
const tr = (zh:string,en:string) => props.language === 'en' ? en : zh;
const slot = ref<VisualSlot>(props.theme?.visuals?.hero ? 'hero' : 'background');
const layer = ref(0);
const dark = ref(false);
const filters = [
    {key:'blur',zh:'模糊',en:'Blur',min:0,max:24,initial:0},
    {key:'brightness',zh:'亮度',en:'Brightness',min:20,max:200,initial:100},
    {key:'contrast',zh:'对比度',en:'Contrast',min:20,max:200,initial:100},
    {key:'saturation',zh:'饱和度',en:'Saturation',min:0,max:200,initial:100},
] as const;
const picker = useTemplateRef<HTMLInputElement>('imagePicker');
const paths = computed(() => Object.keys(props.assets));
const surface = computed<VisualStyle>(() => props.theme?.visuals?.[slot.value] ?? {});
const layers = computed(() => surface.value.layers ?? []);
const active = computed(() => layer.value ? layers.value[layer.value - 1] : surface.value);
const field = computed(() => dark.value ? 'darkImage' : 'image');
const path = computed(() => active.value?.[field.value]);
const fallback = computed(() => path.value || active.value?.image);
const ranges = [
    {key:'opacity', zh:'不透明度', en:'Opacity', initial:100},
    {key:'x', zh:'水平位置', en:'Horizontal', initial:50},
    {key:'y', zh:'垂直位置', en:'Vertical', initial:50},
] as const;
const fits = computed(() => ({
    cover:tr('填满裁切','Cover'), contain:tr('完整显示','Contain'), stretch:tr('拉伸','Stretch'),
    tile:tr('平铺','Tile'), original:tr('原始大小','Original size'), scale:tr('自定宽度','Custom width'),
}));

watch(slot, () => { layer.value = 0; });
watch(layers, value => { if (layer.value > value.length) layer.value = value.length; });

function references(theme:Theme) {
    const paths = new Map<string,number>();
    for (const region of Object.values(theme.visuals ?? {})) {
        if (!region) continue;
        for (const image of [region, ...(region.layers ?? [])]) {
            for (const p of [image.image, image.darkImage]) {
                if (p) paths.set(p, (paths.get(p) ?? 0) + 1);
            }
        }
    }
    return paths;
}
const usage = computed(() => props.theme ? references(props.theme) : new Map<string,number>());
const unused = computed(() => paths.value.filter(p => !usage.value.has(p)));
function without(paths:string[]) {
    const copy = {...props.assets};
    for (const path of paths) delete copy[path];
    return copy;
}

// Keep the author's manifest (including omitted defaults), not the normalized
// preview. A replacement affects only the selected area, mode and layer.
function patch(fields:VisualStyle, images=props.assets, base=false) {
    if (!props.theme) return;
    const raw:Theme = JSON.parse(props.source);
    const visuals = raw.visuals ??= {};
    const style = visuals[slot.value] ??= {};
    if (layer.value && !base) {
        const extra = style.layers ??= [];
        const i = layer.value - 1;
        const updated = {...extra[i], ...fields};
        if (updated.image || updated.darkImage) extra[i] = updated;
        else extra.splice(i, 1);
        if (!extra.length) delete style.layers;
    } else Object.assign(style, fields);
    if (Object.values(style).every(v => v === undefined)) delete visuals[slot.value];
    if (!Object.keys(visuals).length) delete raw.visuals;
    emit('update', JSON.stringify(raw, null, 2), images);
}
function keepOtherImages() {
    const old = path.value;
    return old && usage.value.get(old) === 1 ? without([old]) : props.assets;
}
function assign(name?:string) {
    if (path.value !== name) patch({[field.value]:name}, keepOtherImages());
}
function load(event:Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    emit('run', async () => {
        const result = await addThemeImage(file, keepOtherImages());
        if (props.theme) patch({[field.value]:result.path}, result.assets);
        else emit('update', props.source, result.assets);
    });
}
function fit(event:Event) {
    const value = (event.target as HTMLSelectElement).value;
    patch(value === 'scale' ? {scale:100} : {fit:value as VisualStyle['fit'], scale:undefined});
}
const valueOf = (event:Event) => (event.target as HTMLInputElement).value;
const colorKey = computed(() => dark.value ? 'darkColor' : 'color');
const textKey = computed(() => dark.value ? 'darkText' : 'text');
const borderKey = computed(() => dark.value ? 'darkBorder' : 'border');
</script>

<template>
    <div class="image-workspace">
        <div class="image-tools">
            <div class="image-row">
                <label class="field">
                    {{ tr('界面区域','Interface area') }}
                    <select v-model="slot" class="theme-slot">
                        <option v-for="key in visualSlots" :key="key" :value="key">
                            {{ visualLabel(key,language) }}{{ theme?.visuals?.[key] ? ' ·' : '' }}
                        </option>
                    </select>
                </label>
                <label class="field">
                    {{ tr('图层','Layer') }}
                    <select v-model="layer" class="theme-layer">
                        <option :value="0">{{ tr('主图','Base image') }}</option>
                        <option v-for="i in layers.length" :key="i" :value="i">{{ tr('叠图','Overlay') }} {{ i }}</option>
                        <option v-if="layers.length<3" :value="layers.length+1">＋ {{ tr('新增叠图','Add overlay') }}</option>
                    </select>
                </label>
            </div>
            <div class="image-mode" role="group" :aria-label="tr('图片模式','Image mode')">
                <button :aria-pressed="!dark" @click="dark=false"><Sun :size="14"/>{{ tr('通用图片','Default image') }}</button>
                <button :aria-pressed="dark" @click="dark=true"><Moon :size="14"/>{{ tr('深色专用','Dark override') }}</button>
            </div>
            <div class="file-row">
                <img v-if="fallback && assets[fallback]" :src="assets[fallback]" alt=""/>
                <div class="image-name">
                    <strong :title="fallback">{{ path?.slice(7) || (dark && fallback ? tr('沿用通用图片','Uses default image') :
                        tr('添加本地图片','Add a local image')) }}</strong>
                    <small>PNG · JPG · WebP &nbsp; ≤ 4 MiB</small>
                </div>
                <input class="theme-image-file" ref="imagePicker" type="file" hidden
                    accept=".png,.jpeg,.jpg,.webp,image/png,image/jpeg,image/webp" @change="load">
                <button class="btn sm image-pick" @click="picker?.click()"><ImagePlus :size="14"/>{{
                    path ? tr('替换图片','Replace') : tr('选择图片','Choose image') }}</button>
                <button v-if="path" class="icon-button image-clear" :aria-label="tr('移除图片','Remove image')"
                    :title="tr('移除图片','Remove image')" @click="assign()"><Trash2 :size="15"/></button>
            </div>
            <div v-if="paths.length" class="gallery" role="group" :aria-label="tr('复用图片','Reuse an image')">
                <button v-for="name in paths" :key="name" :title="name" :aria-label="name"
                    :disabled="!theme" :aria-pressed="name===path" @click="assign(name)">
                    <img :src="assets[name]" alt="" />
                </button>
                <button v-if="theme && unused.length" class="btn sm"
                    @click="emit('update',source,without(unused))">{{ tr('清理未使用图片','Clear unused') }} ({{ unused.length }})</button>
            </div>
            <p v-if="theme && unused.length" class="unused-note">
                {{ tr('未使用的图片也会保存到 ZIP。导出前可先清理。','Unused images will also be included in the ZIP. Clear them before export if needed.') }}
            </p>
            <template v-if="theme && (active?.image || active?.darkImage)">
                <label class="control">
                    {{ tr('适应方式','Sizing') }}
                    <select class="theme-fit" :value="active.scale ? 'scale' : (active.fit ?? 'cover')" @change="fit">
                        <option v-for="(label,key) in fits" :key="key" :value="key">{{ label }}</option>
                    </select>
                </label>
                <label v-if="active.scale" class="control">
                    {{ tr('图片宽度','Width') }}
                    <input type="range" min="10" max="300" :value="active.scale" @input="patch({scale:+valueOf($event)})">
                    <span>{{ active.scale }}%</span>
                </label>
                <label v-for="r in ranges" :key="r.key" class="control">
                    {{ tr(r.zh,r.en) }}
                    <input type="range" min="0" max="100" :class="'theme-'+r.key" :value="active[r.key] ?? r.initial"
                        @input="patch({[r.key]:+valueOf($event)})">
                    <span>{{ active[r.key] ?? r.initial }}%</span>
                </label>
            </template>
            <p v-else-if="!theme">{{ tr('请检查下方 JSON，或添加配置中缺少的图片。','Check the JSON below or add any missing images.') }}</p>
            <p v-else>{{ tr('选择图片即可预览。通用图片同时用于浅色和深色，可单独指定深色图片。','Choose an image to preview both modes. A dark override replaces it in dark mode only.') }}</p>
            <details v-if="theme && (surface.image || surface.darkImage || layers.length)" class="area-tools theme-effects">
                <summary>{{ tr('图片效果','Image effects') }}</summary>
                <label v-for="f in filters" :key="f.key" class="control">
                    {{ tr(f.zh,f.en) }}
                    <input type="range" :class="'theme-'+f.key" :min="f.min" :max="f.max" :value="surface[f.key] ?? f.initial"
                        @input="patch({[f.key]:+valueOf($event)},assets,true)">
                    <span>{{ surface[f.key] ?? f.initial }}{{ f.key==='blur'?'px':'%' }}</span>
                </label>
                <button class="btn sm" @click="patch({blur:undefined,brightness:undefined,contrast:undefined,saturation:undefined},assets,true)">
                    <RotateCcw :size="14"/>{{ tr('重置效果','Reset effects') }}
                </button>
            </details>
            <details v-if="theme" class="area-tools">
                <summary>{{ tr('区域配色、圆角与阴影','Area colors, corners and shadow') }}</summary>
                <div class="color-row">
                    <div v-for="key in [colorKey,textKey,borderKey]" :key="key" class="color-tool">
                        <label>
                            <input type="color" :value="surface[key] ?? theme[dark?'dark':'light'][key===textKey?'text':'panel']"
                                @input="patch({[key]:valueOf($event)},assets,true)"/>
                            {{ key===colorKey ? tr('背景色','Fill') : key===textKey ? tr('文字色','Text') : tr('边框','Border') }}
                        </label>
                        <button class="icon-button" :disabled="!surface[key]" :aria-label="tr('还原','Reset ') + key"
                            @click="patch({[key]:undefined},assets,true)"><RotateCcw :size="13"/></button>
                    </div>
                </div>
                <label class="control">
                    {{ tr('底色不透明度','Fill opacity') }}
                    <input type="range" min="0" max="100" :value="surface.fillOpacity ?? 100"
                        @input="patch({fillOpacity:+valueOf($event)},assets,true)">
                    <span>{{ surface.fillOpacity ?? 100 }}%</span>
                </label>
                <label class="control">
                    {{ tr('圆角','Radius') }}
                    <input type="range" min="0" max="48" :value="surface.radius ?? theme.radius"
                        @input="patch({radius:+valueOf($event)},assets,true)">
                    <span>{{ surface.radius ?? theme.radius }}px</span>
                </label>
                <label class="control">
                    {{ tr('阴影','Shadow') }}
                    <select :value="surface.shadow || ''" @change="patch({shadow:(valueOf($event)||undefined) as VisualStyle['shadow']},assets,true)">
                        <option value="">{{ tr('默认','Default') }}</option>
                        <option value="none">{{ tr('无','None') }}</option>
                        <option value="soft">{{ tr('柔和','Soft') }}</option>
                        <option value="raised">{{ tr('浮起','Raised') }}</option>
                    </select>
                </label>
            </details>
        </div>
        <ThemeSamples v-if="theme" :theme="theme" :assets="assets" :slot-name="slot" :language="language"/>
    </div>
</template>

<style scoped>
.image-workspace { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1fr); gap:20px; }
.image-tools { display:grid; align-content:start; gap:10px; min-width:0; font-size:12px; }
.image-tools p { color:var(--text-dim); margin:0; }
.image-row { display:grid; grid-template-columns:minmax(0,1.25fr) minmax(0,1fr); gap:10px; }
.field { display:grid; gap:4px; color:var(--text-dim); min-width:0; }
.image-tools select { min-width:0; width:100%; background:var(--panel); color:var(--text); border-radius:var(--radius-sm); padding:5px 6px; height:32px; border:1px solid var(--border-strong); }
.image-mode { display:flex; border-radius:var(--radius-sm); padding:3px; background:var(--panel-2); }
.image-mode button,.icon-button { display:flex; justify-content:center; align-items:center; gap:5px; background:none; border:none; color:var(--text-dim); padding:6px; border-radius:var(--radius-sm); }
.image-mode button { flex:1; }
.image-mode [aria-pressed=true] { background:var(--panel); color:var(--accent-text); font-weight:600; box-shadow:0 1px 4px #213c6024; }
.icon-button:disabled { opacity:.4; }
.icon-button:not(:disabled):hover { background:var(--accent-soft); color:var(--accent-text); }
.file-row,.gallery { display:flex; gap:8px; align-items:center; min-width:0; }
.file-row { border:1px dashed var(--border-strong); padding:10px; border-radius:var(--radius-md); }
.file-row img,.gallery img { object-fit:contain; width:36px; height:36px; border-radius:4px; }
.image-name { flex:1; min-width:0; }
.image-name strong { display:block; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
.image-name small { display:block; color:var(--text-dim); font-size:11px; }
.gallery { flex-wrap:wrap; max-height:100px; overflow:auto; padding:3px; }
.gallery button:not(.btn) { padding:2px; border:1px solid var(--border); border-radius:6px; background:var(--panel-2); }
.gallery button:is(:hover,[aria-pressed=true]) { border-color:var(--accent); box-shadow:0 0 0 1px var(--accent); }
.control { display:grid; grid-template-columns:7em minmax(0,1fr) 3.5em; align-items:center; min-height:24px; }
.control span { text-align:right; font-variant-numeric:tabular-nums; color:var(--text-dim); }
.control select { grid-column:2/-1; }
.control input { width:100%; min-width:0; margin:0; accent-color:var(--accent); }
.area-tools { border-top:1px solid var(--border); padding-top:9px; }
.area-tools summary { color:var(--accent-text); cursor:pointer; }
.area-tools[open]>*+* { margin-top:9px; }
.color-tool,.color-tool label { display:flex; gap:5px; align-items:center; }
.color-row { display:flex; gap:10px 24px; flex-wrap:wrap; }
.color-tool input { padding:1px; width:26px; height:26px; border-radius:5px; border:1px solid var(--border-strong); background:var(--panel); cursor:pointer; }
@container (max-width:750px) { .image-workspace { grid-template-columns:minmax(0,1fr); } }
@container (max-width:390px) { .file-row { flex-wrap:wrap; } .file-row img { display:none; } }
</style>

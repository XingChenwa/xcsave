<script setup lang="ts">
import {computed, ref, watch} from 'vue';
import {LayoutGrid, Moon, Sun} from 'lucide-vue-next';

const props = defineProps<{src?:string}>();
const failed = ref(false);
const portrait = ref(false);
watch(() => props.src, () => { failed.value = portrait.value = false; });
const image = computed(() => {
    const src = props.src;
    if (!src || failed.value) return '';
    // Catalog data must never make the browser contact an arbitrary host.
    return /^data:image\/(?:png|jpeg|webp);base64,/.test(src) ? src : '';
});
function measured(event: Event) {
    const img = event.target as HTMLImageElement;
    portrait.value = img.naturalHeight >= img.naturalWidth;
}
</script>

<template>
    <div aria-hidden="true" class="theme-cover">
        <template v-if="image">
            <img v-if="portrait" class="soft-focus" :src="image" alt=""/>
            <img :src="image" :class="{portrait}" alt="" draggable="false" decoding="async"
                @load="measured" @error="failed=true"/>
        </template>
        <div v-else class="preview-pair">
            <div v-for="mode in ['light','dark']" :key="mode" class="window" :class="mode">
                <div class="bar"><i/><i/><i/><component :is="mode==='light'?Sun:Moon" :size="13"/></div>
                <div class="sample-body">
                    <div class="sample-rail"><LayoutGrid :size="14"/><i/><i/></div>
                    <div class="sample-page"><b/><span/><span/><i/></div>
                </div>
            </div>
        </div>
    </div>
</template>

<style scoped>
.theme-cover {
    --day:#396ec5; --night:#7fb9fc;
    position:relative; isolation:isolate; overflow:hidden; background:var(--panel-2);
    background:linear-gradient(119deg,color-mix(in srgb,var(--day) 20%,white),color-mix(in srgb,var(--night) 75%,white));
}
.theme-cover img { position:absolute; inset:0; height:100%; width:100%; object-fit:cover; }
.theme-cover .portrait { object-fit:contain; }
.theme-cover .soft-focus { filter:blur(24px); transform:scale(1.25); }
.preview-pair { position:relative; height:100%; max-width:410px; margin:auto; }
.window {
    position:absolute; width:51%; height:70%; border-radius:9px; overflow:hidden;
    box-shadow:0 9px 30px #1024482b,0 2px 6px #1024480f;
    display:grid; grid-template-rows:22% 1fr; color:var(--ink); background:var(--paper);
    border:1px solid #ffffff3b;
}
.light { --paper:#fff; --ink:var(--day); --tint:#f3f6fa; top:11%; left:8%; }
.dark { --paper:#192237; --ink:var(--night); --tint:#111a2b; bottom:10%; right:8%; }
.bar { display:flex; align-items:center; gap:4px; padding:0 7%; }
.bar i { height:5px; width:5px; background:currentColor; border-radius:50%; opacity:.45; }
.bar svg { margin-left:auto; }
.sample-body { display:grid; grid-template-columns:21% 1fr; min-height:0; }
.sample-rail { display:flex; align-items:center; flex-direction:column; gap:14%; padding-top:19%; }
.sample-rail i { width:37%; height:4px; border-radius:3px; background:currentColor; opacity:.3; }
.sample-page { display:grid; align-content:center; justify-items:start; gap:10%; padding:0 10%; background:var(--tint); }
.sample-page b,.sample-page span,.sample-page i { display:block; border-radius:4px; background:currentColor; }
.sample-page b { width:60%; height:6px; }
.sample-page span { width:96%; height:4px; opacity:.23; }
.sample-page span+span { width:75%; }
.sample-page i { width:40%; height:15px; }
</style>

<script setup lang="ts">
import {
    Route, Box, CodeXml, Download, Folder, Gamepad2, HardDrive, LayoutGrid,
    Monitor, Palette, Settings, Share2, SlidersHorizontal, type LucideIcon,
} from 'lucide-vue-next';
import {navLabel, type NavKey, type RailModel} from './navigation';

defineProps<{model: RailModel; items: NavKey[]}>();

const icons: Record<NavKey, LucideIcon> = {
    workbench: LayoutGrid,
    library: Gamepad2,
    saves: Folder,
    pc: Monitor,
    community: Share2,
    devices: HardDrive,
    'guided-save': Route,
    store: Box,
    themes: Palette,
    modules: SlidersHorizontal,
    developer: CodeXml,
    updates: Download,
    settings: Settings,
};

function description(key: NavKey, model: RailModel) {
    return [navLabel(key), model.badges[key], model.status[key]].filter(Boolean).join(' · ');
}
</script>

<template>
    <nav class="side-nav">
        <slot />
        <button
            v-for="key in items" :key="key" type="button"
            class="side-item" :class="{'is-active': model.active === key}"
            :aria-current="model.active === key ? 'page' : undefined"
            :aria-label="description(key, model)" :title="description(key, model)"
            @click="model.select(key)"
        >
            <span class="side-item-icon" :data-theme-icon="key" aria-hidden="true">
                <component :is="icons[key]" :size="18" :stroke-width="model.active === key ? 2.15 : 1.8" />
            </span>
            <span class="side-item-label">{{ navLabel(key) }}</span>
            <span v-if="model.badges[key]" class="side-badge">{{ model.badges[key] }}</span>
            <span v-if="model.status[key]" class="side-dot" :title="model.status[key]" />
        </button>
    </nav>
</template>

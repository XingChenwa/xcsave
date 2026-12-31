<script setup lang="ts">
import {onMounted, useTemplateRef} from 'vue';
import {ChevronRight, Monitor, Moon, PanelLeftClose, PanelLeftOpen, Search, Sun} from 'lucide-vue-next';
import {language, uiText} from '../../i18n';
import {themeText} from '../../theme/engine';
import {isMac, shortcutKey} from '../../lib/platform';
import {collapsed, firstCrumbLabel, toggleRail, type TitlebarModel} from './navigation';

const props = defineProps<{model: TitlebarModel}>();
const tasks = useTemplateRef<HTMLElement>('tasks');
const controls = useTemplateRef<HTMLElement>('controls');
onMounted(() => props.model.mount({tasks: tasks.value!, controls: controls.value!}));

function toggleLabel() {
    return language === 'en'
        ? (collapsed.value ? 'Expand sidebar' : 'Collapse sidebar')
        : (collapsed.value ? '展开侧栏' : '收起侧栏');
}
</script>

<template>
    <header class="studio-topbar nav-titlebar" data-window-drag>
        <button type="button" class="studio-icon-btn nav-toggle"
                aria-controls="xc-sidebar" :aria-expanded="!collapsed"
                :title="toggleLabel()" :aria-label="toggleLabel()" @click="toggleRail">
            <component :is="collapsed ? PanelLeftOpen : PanelLeftClose" :size="18" aria-hidden="true"/>
        </button>
        <nav class="studio-crumbs" :aria-label="uiText('当前位置')">
            <span v-for="(crumb, index) in model.crumbs" :key="index" class="studio-crumb">
                <ChevronRight v-if="index" :size="14" class="studio-crumb-sep" aria-hidden="true"/>
                <button v-if="crumb.onClick" type="button" :title="index ? crumb.label : firstCrumbLabel(crumb.label)"
                        @click="crumb.onClick()">
                    {{ index ? crumb.label : firstCrumbLabel(crumb.label) }}
                </button>
                <span v-else class="is-current" aria-current="page"
                      :title="index ? crumb.label : firstCrumbLabel(crumb.label)">
                    {{ index ? crumb.label : firstCrumbLabel(crumb.label) }}
                </span>
            </span>
        </nav>
        <div class="studio-top-actions">
            <button type="button" class="studio-search" aria-haspopup="dialog"
                    :title="uiText('搜索游戏、存档或命令')" :aria-label="uiText('搜索游戏、存档或命令')"
                    :aria-keyshortcuts="(isMac ? 'Meta+' : 'Control+') + model.searchKey"
                    @click="model.search?.()">
                <Search :size="16" class="icon" aria-hidden="true"/>
                <span>{{ themeText('nav.search', language, uiText('搜索')) }}</span>
                <kbd>{{ shortcutKey }} {{ model.searchKey }}</kbd>
            </button>
            <div ref="tasks" class="nav-host" />
            <button type="button" class="studio-icon-btn"
                    :title="model.themeTitle" :aria-label="model.themeTitle" @click="model.cycle()">
                <component :is="model.mode === 'system' ? Monitor : model.mode === 'dark' ? Moon : Sun"
                           :size="18" aria-hidden="true" />
            </button>
        </div>
        <div ref="controls" class="nav-host" :class="{'mac-window-slot': isMac}" />
    </header>
</template>

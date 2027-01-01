<script setup lang="ts">
import {pcSavesEnabled} from '../../lib/platform';
import {onMounted, useTemplateRef} from 'vue';
import {ChevronRight} from 'lucide-vue-next';
import {language, uiText} from '../../i18n';
import {themeText} from '../../theme/engine';
import {collapsed, navLabel, type RailModel} from './navigation';
import RailGroup from './RailGroup.vue';

const props = defineProps<{model: RailModel}>();

// Keep these targets mounted when the user switches pages or changes languages.
const support = useTemplateRef<HTMLElement>('support');
const avatar = useTemplateRef<HTMLElement>('avatar');
onMounted(() => props.model.mount({support: support.value!, avatar: avatar.value!}));
</script>

<template>
    <aside id="xc-sidebar" class="app-sidebar nav-rail" :class="{'is-collapsed': collapsed}"
           :aria-label="language === 'en' ? 'Main navigation' : uiText('应用导航')">
        <button type="button" class="side-brand"
                :title="'xcsave · ' + navLabel('workbench')" :aria-label="'xcsave · ' + navLabel('workbench')"
                @click="model.select('workbench')">
            <span class="brand-visual"><img class="xc-mark" src="/brand-icon.png" alt="" /></span>
            <span class="side-wordmark">{{ themeText('nav.brand', language, 'xcsave') }}</span>
        </button>
        <div class="side-main">
            <div class="side-section-label">{{ themeText('nav.workspace', language, uiText('工作区')) }}</div>
            <RailGroup :model="model" :items="pcSavesEnabled ? ['workbench','library','saves','pc','community','guided-save','devices'] : ['workbench','library','saves','community','guided-save','devices']"
                       :aria-label="themeText('nav.workspace', language, uiText('工作区'))" />
            <div class="side-divider" aria-hidden="true" />
            <div class="side-section-label">{{ themeText('nav.resources', language, uiText('资源')) }}</div>
            <RailGroup :model="model" :items="['store','themes','modules','developer']" :aria-label="themeText('nav.resources', language, uiText('资源'))" />
        </div>
        <div class="side-bottom">
            <RailGroup :model="model" :items="['updates','settings']" aria-label="xcsave">
                <div ref="support" class="nav-host" />
            </RailGroup>
            <div class="side-divider" aria-hidden="true" />
            <button type="button" class="xc-person" :class="{'is-active': model.active === 'account'}"
                    :aria-current="model.active === 'account' ? 'page' : undefined"
                    :title="model.signedIn ? uiText('用户中心') : uiText('登录 xcsave')"
                    :aria-label="model.signedIn ? uiText('用户中心') : uiText('登录 xcsave')"
                    @click="model.account()">
                <span ref="avatar" class="nav-host" />
                <span class="side-profile">
                    <strong>{{ model.name || uiText('登录 xcsave') }}</strong>
                    <small>{{ model.signedIn ? uiText('用户中心') : uiText('未登录') }}</small>
                </span>
                <ChevronRight :size="16" aria-hidden="true" />
            </button>
        </div>
    </aside>
</template>

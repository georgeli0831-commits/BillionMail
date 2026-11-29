<template>
	<div class="p-24px">
		<div class="bt-title mb-8px!">{{ t('aiCenter.title') }}</div>
		<n-tabs :value="String(route.name)" type="line" class="route-tabs" @update:value="openTab">
			<n-tab-pane
				v-for="tab in tabs"
				:key="String(tab.name)"
				:name="String(tab.name)"
				:tab="t(String(tab.meta?.titleKey))" />
		</n-tabs>
		<router-view v-slot="{ Component, route: childRoute }">
			<n-alert v-if="!available(childRoute.meta)" type="info" class="mt-16px">
				{{
					capability.state === 'loading'
						? '正在检查搜客与研判功能状态…'
						: '此功能尚未启用或暂时不可用，请联系管理员。'
				}}
			</n-alert>
			<component :is="Component" v-else :key="String(childRoute.name)" />
		</router-view>
	</div>
</template>
<script setup lang="ts">
import type { RouteMeta } from 'vue-router'
import useAICenterStore from '@/store/modules/ai-center'
const { t } = useI18n()
const route = useRoute(),
	router = useRouter(),
	capability = useAICenterStore()
function available(meta: RouteMeta) {
	return (
		capability.enabled &&
		(!meta.requiresSearch || capability.searchEnabled) &&
		(!meta.requiresAI || capability.aiEnabled)
	)
}
const tabs = computed(() =>
	(route.matched[1]?.children || []).filter(tab => !tab.meta?.hidden && available(tab.meta || {}))
)
const openTab = (name: string) => router.push({ name })
watch(
	() => [capability.state, capability.searchEnabled, capability.aiEnabled, route.name],
	() => {
		if (
			capability.state === 'ready' &&
			!capability.searchEnabled &&
			capability.aiEnabled &&
			route.name === 'SourcingResearch'
		)
			router.replace({ name: 'SourcingAssessment' })
	},
	{ immediate: true }
)
</script>
<style scoped>
.route-tabs {
	--n-tab-gap: 32px;
	--n-tab-padding: 12px 4px;
	--n-pane-padding-top: 16px;
	--n-tab-border-color: var(--color-border-1);
}
</style>

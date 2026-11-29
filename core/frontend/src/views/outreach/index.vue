<template>
	<div class="p-24px">
		<div class="bt-title mb-8px!">{{ t('outreach.title') }}</div>
		<n-tabs :value="String(route.name)" type="line" class="route-tabs" @update:value="openTab">
			<n-tab-pane
				v-for="tab in tabs"
				:key="String(tab.name)"
				:name="String(tab.name)"
				:tab="t(String(tab.meta?.titleKey))" />
		</n-tabs>
		<router-view v-slot="{ Component, route: childRoute }">
			<n-alert
				v-if="childRoute.meta.requiresSourcing && !sourcing.enabled"
				type="info"
				class="mt-16px">
				{{
					sourcing.state === 'loading'
						? '正在检查客户开发功能状态…'
						: '客户开发功能尚未启用或暂时不可用，请联系管理员。'
				}}
			</n-alert>
			<component :is="Component" v-else :key="String(childRoute.name)" />
		</router-view>
	</div>
</template>

<script lang="ts" setup>
import useSuppressionStore from '@/store/modules/suppression'
import useMcpStore from '@/store/modules/mcp'
import useSourcingStore from '@/store/modules/sourcing'
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const suppression = useSuppressionStore()
const mcp = useMcpStore()
const sourcing = useSourcingStore()
const tabs = computed(() =>
	(route.matched[1]?.children || []).filter(
		tab =>
			!tab.meta?.hidden &&
			suppression.enabled &&
			(!tab.meta?.requiresMCP || mcp.enabled) &&
			(!tab.meta?.requiresSourcing || sourcing.enabled)
	)
)
const openTab = (name: string) => router.push({ name })
</script>

<style scoped>
.route-tabs {
	--n-tab-gap: 32px;
	--n-tab-padding: 12px 4px;
	--n-pane-padding-top: 16px;
	--n-tab-border-color: var(--color-border-1);
}
</style>

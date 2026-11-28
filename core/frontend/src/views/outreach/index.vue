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
		<router-view />
	</div>
</template>

<script lang="ts" setup>
import useSuppressionStore from '@/store/modules/suppression'
import useMcpStore from '@/store/modules/mcp'
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const suppression = useSuppressionStore()
const mcp = useMcpStore()
const tabs = computed(() =>
	(route.matched[1]?.children || []).filter(
		tab => !tab.meta?.hidden && suppression.enabled && (!tab.meta?.requiresMCP || mcp.enabled)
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

<template>
	<div class="market-workspace">
		<task-edit v-if="$route.name === 'Market'" />
		<div v-else class="p-24px">
			<h1 class="bt-title mb-16px">
				{{ $route.name === 'MarketTask' ? '发送记录' : $t('layout.menu.template') }}
			</h1>
			<router-view />
		</div>
	</div>
</template>

<script setup lang="ts">
import { defineAsyncComponent, onMounted, onUnmounted } from 'vue'
import { useGlobalStore } from '@/store'

const TaskEdit = defineAsyncComponent(() => import('./task/edit.vue'))
const layout = useGlobalStore()
const compact = window.matchMedia('(max-width: 800px)')
let autoCollapsed = false
function fitNavigation() {
	if (compact.matches && !layout.isCollapse) {
		layout.setCollapse()
		autoCollapsed = true
	} else if (!compact.matches) restoreNavigation()
}
function restoreNavigation() {
	if (autoCollapsed && layout.isCollapse) layout.setCollapse()
	autoCollapsed = false
}
onMounted(() => {
	fitNavigation()
	compact.addEventListener('change', fitNavigation)
})
onUnmounted(() => {
	compact.removeEventListener('change', fitNavigation)
	restoreNavigation()
})
</script>

<style scoped>
/* Only the marketing workspace opts out of the desktop console's 1100px minimum. */
:global(body:has(.market-workspace)) {
	min-width: 0;
}
.market-workspace {
	height: 100%;
	min-width: 0;
	overflow-wrap: anywhere;
}
@media (max-width: 900px) {
	.market-workspace :deep(.single-compose-grid) {
		grid-template-columns: minmax(0, 1fr) !important;
	}
	.market-workspace :deep(.single-compose-grid > *),
	.market-workspace :deep(.n-form-item-blank > .flex),
	.market-workspace :deep(.n-select) {
		min-width: 0;
	}
	.market-workspace :deep(.n-radio-group) {
		display: flex;
		flex-wrap: wrap;
		row-gap: 8px;
	}
}
@media (max-width: 640px) {
	.market-workspace :deep(.p-24px) {
		padding: 10px;
	}
	.market-workspace :deep(.n-card > .n-card-header),
	.market-workspace :deep(.n-card > .n-card__content) {
		padding-inline: 12px;
	}
	.market-workspace :deep(.n-tabs-tab) {
		padding-inline: 4px;
	}
	:global(body:has(.market-workspace) .n-layout-header) {
		padding-inline: 6px;
	}
	:global(body:has(.market-workspace) .header-left > :not(:first-child)) {
		display: none;
	}
	:global(body:has(.market-workspace) .header-right) {
		gap: 2px;
	}
	:global(body:has(.market-workspace) .n-layout-header .icon-btn) {
		width: 32px;
	}
}
</style>

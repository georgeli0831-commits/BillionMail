<template>
	<span class="template-layout" hidden></span>
</template>

<script setup lang="ts">
import { useGlobalStore } from '@/store'

const layout = useGlobalStore()
const compact = window.matchMedia('(max-width: 800px)')
let automatic = false
function restore() {
	if (automatic && layout.isCollapse) layout.setCollapse()
	automatic = false
}
function fit() {
	if (compact.matches && !layout.isCollapse) {
		layout.setCollapse()
		automatic = true
	} else if (!compact.matches) restore()
}
onMounted(() => {
	fit()
	compact.addEventListener('change', fit)
})
onBeforeUnmount(() => {
	compact.removeEventListener('change', fit)
	restore()
})
</script>

<style scoped>
:global(body:has(.template-layout)) {
	min-width: 0;
}
@media (max-width: 640px) {
	:global(body:has(.template-layout) .n-layout-header) {
		padding-inline: 6px;
	}
	:global(body:has(.template-layout) .header-left > :not(:first-child)) {
		display: none;
	}
	:global(body:has(.template-layout) .header-right) {
		gap: 2px;
	}
	:global(body:has(.template-layout) .n-layout-header .icon-btn) {
		width: 32px;
	}
}
</style>

<template>
	<n-space vertical>
		<strategy-select v-model="current" label="选择开发策略" :disabled="disabled || loading" />
		<n-flex v-if="current" align="center">
			<n-input-number
				v-model:value="version"
				:min="1"
				:max="current.version"
				:precision="0"
				:disabled="disabled || loading"
				aria-label="读取策略版本"
				style="width: 150px" />
			<n-button :disabled="disabled || !version" :loading="loading" @click="readVersion"
				>读取版本</n-button
			>
			<n-tag v-if="selected">本次使用 v{{ selected.version }}</n-tag>
		</n-flex>
		<n-alert v-if="failed" type="error">该版本读取失败，请重新选择策略或版本。</n-alert>
	</n-space>
</template>
<script setup lang="ts">
import type { Strategy } from '@/types/sourcing'
import { getStrategy } from '@/api/modules/sourcing'
import StrategySelect from '@/views/outreach/sourcing/StrategySelect.vue'
defineProps<{ disabled: boolean }>()
const selected = defineModel<Strategy | null>({ required: true })
const current = ref<Strategy | null>(null),
	version = ref<number | null>(1),
	loading = ref(false),
	failed = ref(false)
let generation = 0
watch(selected, value => {
	if (value && (!current.value || current.value.id !== value.id)) current.value = value
})
watch(current, value => {
	generation++
	loading.value = false
	failed.value = false
	selected.value = value
	version.value = value?.version || 1
})
async function readVersion() {
	if (!current.value || !version.value || loading.value) return
	const ticket = ++generation
	loading.value = true
	failed.value = false
	try {
		const value = await getStrategy(current.value.id, version.value)
		if (ticket === generation) selected.value = value
	} catch {
		if (ticket === generation) {
			selected.value = null
			failed.value = true
		}
	} finally {
		if (ticket === generation) loading.value = false
	}
}
onUnmounted(() => {
	generation++
})
</script>

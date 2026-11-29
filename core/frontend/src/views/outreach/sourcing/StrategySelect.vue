<template>
	<n-space vertical :size="6" style="width: 100%">
		<n-select
			:value="selected?.id || (allowAll ? 0 : null)"
			:options="options"
			:loading="loading || selecting"
			:disabled="disabled || selecting"
			:aria-label="label"
			:placeholder="label"
			@update:value="choose" />
		<n-flex align="center" :size="8">
			<n-button
				size="tiny"
				:disabled="loading || disabled || page <= 1"
				@click="changePage(page - 1)"
				>上一页</n-button
			>
			<span class="text-secondary"
				>第 {{ page }} / {{ Math.max(1, Math.ceil(total / STRATEGY_PAGE_SIZE)) }} 页</span
			>
			<n-button
				size="tiny"
				:disabled="loading || disabled || page * STRATEGY_PAGE_SIZE >= total || page >= 20001"
				@click="changePage(page + 1)"
				>下一页</n-button
			>
			<n-button size="tiny" :loading="loading" :disabled="disabled" @click="load">刷新</n-button>
		</n-flex>
		<small v-if="!loading && !failed && !pageRows.length" class="text-secondary">{{
			activeOnly ? '本页无启用策略，可翻页查找' : '本页无策略，可翻页查找'
		}}</small>
		<small v-if="failed" class="text-red-600" role="alert"
			>策略读取失败或已归档，请刷新或重新选择。</small
		>
	</n-space>
</template>
<script setup lang="ts">
import type { Strategy } from '@/types/sourcing'
import { listStrategies, getStrategy } from '@/api/modules/sourcing'
import { STRATEGY_PAGE_SIZE, strategyOffset, strategyPageOptions } from './strategy-page'
const props = withDefaults(
	defineProps<{ label: string; activeOnly?: boolean; allowAll?: boolean; disabled?: boolean }>(),
	{ activeOnly: true, allowAll: false, disabled: false }
)
const selected = defineModel<Strategy | null>({ required: true })
const page = ref(1),
	total = ref(0),
	rows = ref<Strategy[]>([]),
	loading = ref(false),
	selecting = ref(false),
	failed = ref(false)
let pageSequence = 0,
	selectionSequence = 0
const pageRows = computed(() =>
	rows.value.filter(item => !props.activeOnly || item.status === 'active')
)
const options = computed(() => [
	...(props.allowAll ? [{ label: '全部策略', value: 0 }] : []),
	...strategyPageOptions(rows.value, selected.value, props.activeOnly).map(item => ({
		label: `${item.name} · v${item.version}${item.status === 'archived' ? '（已归档）' : ''}`,
		value: item.id,
	})),
])
async function load() {
	const current = ++pageSequence
	loading.value = true
	failed.value = false
	try {
		const data = await listStrategies(STRATEGY_PAGE_SIZE, strategyOffset(page.value))
		if (current === pageSequence) {
			rows.value = data.list
			total.value = data.total
		}
	} catch {
		if (current === pageSequence) {
			rows.value = []
			failed.value = true
		}
	} finally {
		if (current === pageSequence) loading.value = false
	}
}
function changePage(value: number) {
	page.value = value
	load()
}
async function choose(id: number | null) {
	const current = ++selectionSequence
	if (!id) {
		selected.value = null
		return
	}
	selecting.value = true
	failed.value = false
	try {
		const strategy = await getStrategy(id)
		if (current !== selectionSequence) return
		if (props.activeOnly && strategy.status !== 'active') throw new Error()
		selected.value = strategy
	} catch {
		if (current === selectionSequence) {
			selected.value = null
			failed.value = true
		}
	} finally {
		if (current === selectionSequence) selecting.value = false
	}
}
onMounted(load)
onUnmounted(() => {
	pageSequence++
	selectionSequence++
})
</script>

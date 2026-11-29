<template>
	<n-space vertical :size="8">
		<n-flex :wrap="false">
			<n-input
				v-model:value="query"
				:disabled="disabled || loading"
				:maxlength="200"
				placeholder="查找公司名或域名"
				aria-label="WhatsApp 关联公司搜索"
				@keyup.enter="search" />
			<n-button :disabled="disabled" :loading="loading" @click="search">查找</n-button>
		</n-flex>
		<n-select
			:value="selected?.id || null"
			:options="options"
			:loading="loading || selecting"
			:disabled="disabled || selecting"
			placeholder="选择实际候选公司"
			aria-label="WhatsApp 关联公司"
			@update:value="choose" />
		<n-alert v-if="failed" type="error" role="alert">公司读取失败，请刷新或重新选择。</n-alert>
		<n-flex align="center">
			<n-button size="small" :disabled="disabled || loading || page === 1" @click="move(-1)"
				>上一页</n-button
			>
			<span>第 {{ page }} / {{ Math.max(1, Math.ceil(total / PAGE_SIZE)) }} 页</span>
			<n-button
				size="small"
				:disabled="disabled || loading || page * PAGE_SIZE >= total"
				@click="move(1)"
				>下一页</n-button
			>
		</n-flex>
	</n-space>
</template>
<script setup lang="ts">
import type { Company } from '@/types/sourcing'
import type { SelectedCompany } from '@/types/whatsapp'
import { getCompany, listCompanies } from '@/api/modules/sourcing'
import { PAGE_SIZE, pageOffset } from './state'
withDefaults(defineProps<{ disabled?: boolean }>(), { disabled: false })
const selected = defineModel<SelectedCompany | null>({ required: true })
const query = ref(''),
	page = ref(1),
	total = ref(0),
	rows = ref<Company[]>([])
const loading = ref(false),
	selecting = ref(false),
	failed = ref(false)
let listing = 0,
	selection = 0
const options = computed(() => {
	const available: SelectedCompany[] = [...rows.value]
	if (selected.value && !available.some(item => item.id === selected.value?.id))
		available.unshift(selected.value)
	return available.map(item => ({
		value: item.id,
		label: `${item.name} · ${item.domain || '无官网'}`,
	}))
})
async function load(requestedPage = 1) {
	const ticket = ++listing
	loading.value = true
	failed.value = false
	try {
		const result = await listCompanies({
			strategy_id: 0,
			status: '',
			query: query.value.trim(),
			limit: PAGE_SIZE,
			offset: pageOffset(requestedPage),
		})
		if (ticket === listing) {
			rows.value = result.list
			total.value = result.total
			page.value = requestedPage
		}
	} catch {
		if (ticket === listing) failed.value = true
	} finally {
		if (ticket === listing) loading.value = false
	}
}
function search() {
	void load()
}
function move(delta: number) {
	void load(page.value + delta)
}
async function choose(id: number | null) {
	const ticket = ++selection
	if (!id) {
		selected.value = null
		return
	}
	selecting.value = true
	failed.value = false
	try {
		const detail = await getCompany(id)
		if (ticket === selection) selected.value = detail.company
	} catch {
		if (ticket === selection) {
			selected.value = null
			failed.value = true
		}
	} finally {
		if (ticket === selection) selecting.value = false
	}
}
onMounted(() => load())
onUnmounted(() => {
	listing++
	selection++
})
</script>

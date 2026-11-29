<template>
	<n-space vertical>
		<n-flex align="center">
			<n-input
				v-model:value="query"
				:maxlength="100"
				:disabled="disabled || loading"
				placeholder="按公司名或域名查找"
				aria-label="查找本策略候选公司"
				style="max-width: 360px"
				@keyup.enter="search" />
			<n-button :disabled="disabled" :loading="loading" @click="search">查找 / 刷新</n-button>
			<n-button :disabled="disabled || !selected.length" @click="selected = []">清空选择</n-button>
		</n-flex>
		<n-alert v-if="failed" type="error" role="alert"
			>候选公司读取失败，请刷新。已选项保持不变。</n-alert
		>
		<n-spin :show="loading">
			<n-empty
				v-if="!rows.length && !failed"
				description="本页没有候选公司，可换关键词或导入公司数据" />
			<n-checkbox-group v-else :value="selected.map(item => item.id)" @update:value="choose">
				<n-space vertical>
					<n-checkbox
						v-for="item in rows"
						:key="item.id"
						:value="item.id"
						:disabled="disabled || (!chosen(item.id) && selected.length >= cap)">
						{{ item.name }} · {{ item.domain || '无官网' }} · 录入策略 v{{ item.strategy_version }}
						<n-tag
							size="small"
							:type="item.status === 'excluded' || item.domain_suppressed ? 'error' : 'default'">
							{{ item.domain_suppressed ? '域名禁止联系' : statusLabel[item.status] }}</n-tag
						>
					</n-checkbox>
				</n-space>
			</n-checkbox-group>
		</n-spin>
		<n-flex align="center">
			<n-button size="small" :disabled="disabled || loading || page === 1" @click="move(-1)"
				>上一页</n-button
			>
			<span
				>第 {{ page }} / {{ Math.max(1, Math.ceil(total / COMPANY_PAGE_SIZE)) }} 页 · 共
				{{ total }} 家</span
			>
			<n-button
				size="small"
				:disabled="disabled || loading || page * COMPANY_PAGE_SIZE >= total"
				@click="move(1)"
				>下一页</n-button
			>
		</n-flex>
		<p>
			已选 {{ selected.length }} /
			{{ cap }} 家；翻页保留选择。排除及禁联公司会由服务端先行排除，不会开展买家研究。
		</p>
		<n-space v-if="selected.length">
			<n-tag
				v-for="item in selected"
				:key="item.id"
				:closable="!disabled"
				@close="remove(item.id)"
				>{{ item.name }}</n-tag
			>
		</n-space>
	</n-space>
</template>
<script setup lang="ts">
import type { Company } from '@/types/sourcing'
import { listCompanies } from '@/api/modules/sourcing'
import { statusLabel } from '@/views/outreach/sourcing/state'
import { COMPANY_PAGE_SIZE, MAX_COMPANIES } from './state'
const props = defineProps<{ strategyId: number; max: number; disabled: boolean }>()
const selected = defineModel<Company[]>({ required: true })
const rows = ref<Company[]>([]),
	total = ref(0),
	page = ref(1),
	query = ref(''),
	loading = ref(false),
	failed = ref(false)
const cap = computed(() => Math.min(MAX_COMPANIES, props.max))
let generation = 0
const chosen = (id: number) => selected.value.some(item => item.id === id)
const remove = (id: number) => {
	selected.value = selected.value.filter(item => item.id !== id)
}
function choose(values: (string | number)[]) {
	if (props.disabled) return
	const ids = new Set(values.map(Number)),
		pageIDs = new Set(rows.value.map(row => row.id))
	selected.value = [
		...selected.value.filter(row => !pageIDs.has(row.id)),
		...rows.value.filter(row => ids.has(row.id)),
	].slice(0, cap.value)
}
async function load() {
	if (!props.strategyId) return
	const ticket = ++generation
	loading.value = true
	failed.value = false
	try {
		const data = await listCompanies({
			strategy_id: props.strategyId,
			status: '',
			query: query.value.trim(),
			limit: COMPANY_PAGE_SIZE,
			offset: (page.value - 1) * COMPANY_PAGE_SIZE,
		})
		if (ticket === generation) {
			rows.value = data.list
			total.value = data.total
		}
	} catch {
		if (ticket === generation) {
			rows.value = []
			failed.value = true
		}
	} finally {
		if (ticket === generation) loading.value = false
	}
}
function search() {
	page.value = 1
	void load()
}
function move(delta: number) {
	page.value += delta
	void load()
}
watch(
	() => props.strategyId,
	() => {
		selected.value = []
		rows.value = []
		total.value = 0
		page.value = 1
		query.value = ''
		void load()
	},
	{ immediate: true }
)
onUnmounted(() => {
	generation++
})
</script>

<template>
	<n-alert type="info" class="mb-16px"
		>先保存目标客户、来源、筛选条件和限额，再导入候选公司。海关收货方可能是货代或报关行，身份需要单独核实。所有入库与发送仍由业主确认。</n-alert
	>
	<n-alert v-if="failed" type="error" class="mb-16px" role="alert"
		>策略读取失败，或客户开发尚未启用。请刷新重试。</n-alert
	>
	<bt-table-layout>
		<template #toolsLeft
			><n-button type="primary" @click="open(null)">新建策略</n-button
			><n-button :loading="loading" @click="load">刷新</n-button></template
		>
		<template #table
			><n-data-table
				:columns="columns"
				:data="items"
				:loading="loading"
				:row-key="row => row.id"
				:scroll-x="800"
				remote
				><template #empty>暂无开发策略。新建策略后可开始数据导入。</template></n-data-table
			></template
		>
		<template #pageRight
			><n-pagination
				v-model:page="page"
				:page-size="50"
				:item-count="total"
				simple
				:disabled="loading"
				@update:page="load"
		/></template>
	</bt-table-layout>
	<strategy-editor v-model:show="editing" :initial="selected" :copy="copying" @saved="load" />
</template>
<script setup lang="tsx">
import { NButton, NFlex, NTag, type DataTableColumns } from 'naive-ui'
import { listStrategies } from '@/api/modules/sourcing'
import type { Strategy } from '@/types/sourcing'
import { statusLabel, timeText } from './state'
import StrategyEditor from './StrategyEditor.vue'
const items = ref<Strategy[]>([]),
	total = ref(0),
	page = ref(1),
	loading = ref(false),
	failed = ref(false)
const editing = ref(false),
	copying = ref(false),
	selected = ref<Strategy | null>(null)
let sequence = 0
const columns: DataTableColumns<Strategy> = [
	{ key: 'name', title: '开发策略', minWidth: 200 },
	{ key: 'version', title: '版本', width: 80, render: row => `v${row.version}` },
	{
		key: 'status',
		title: '状态',
		width: 100,
		render: row => <NTag size="small">{statusLabel[row.status]}</NTag>,
	},
	{ key: 'group', title: '目标联系人分组', width: 150, render: row => `#${row.config.group_id}` },
	{ key: 'updated_at', title: '更新时间', width: 190, render: row => timeText(row.updated_at) },
	{
		key: 'actions',
		title: '操作',
		width: 160,
		fixed: 'right',
		render: row => (
			<NFlex>
				<NButton text type="primary" onClick={() => open(row)}>
					编辑
				</NButton>
				<NButton text onClick={() => open(row, true)}>
					复制为新策略
				</NButton>
			</NFlex>
		),
	},
]
function open(strategy: Strategy | null, copy = false) {
	selected.value = strategy
	copying.value = copy
	editing.value = true
}
async function load() {
	const current = ++sequence
	loading.value = true
	failed.value = false
	try {
		const data = await listStrategies(50, (page.value - 1) * 50)
		if (current === sequence) {
			items.value = data.list
			total.value = data.total
		}
	} catch {
		if (current === sequence) {
			failed.value = true
			items.value = []
			total.value = 0
		}
	} finally {
		if (current === sequence) loading.value = false
	}
}
onMounted(load)
</script>

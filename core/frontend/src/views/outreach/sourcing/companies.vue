<template>
	<n-alert type="info" class="mb-16px"
		>候选公司与联系人分开管理。无邮箱、身份不明、邮箱未验证及禁止联系的记录不能确认入库；货代和报关行不会作为采购企业。导入与入库均不会发送邮件。</n-alert
	>
	<n-alert v-if="failed" type="error" class="mb-16px"
		>读取失败，或客户开发尚未启用，请刷新重试。</n-alert
	>
	<bt-table-layout>
		<template #toolsLeft
			><n-button type="primary" @click="creating = true">新增候选公司</n-button
			><n-button :loading="loading" @click="load">刷新</n-button></template
		>
		<template #toolsRight>
			<strategy-select
				v-model="selectedStrategy"
				label="按策略筛选"
				:active-only="false"
				allow-all
				style="width: 260px"
				@update:model-value="search" />
			<n-select
				v-model:value="status"
				:options="statuses"
				style="width: 120px"
				aria-label="按状态筛选"
				@update:value="search" />
			<n-input
				v-model:value="query"
				:maxlength="200"
				placeholder="公司名称或域名"
				aria-label="搜索候选公司"
				style="width: 200px"
				@keyup.enter="search" />
			<n-button @click="search">搜索</n-button>
		</template>
		<template #table
			><n-data-table
				:columns="columns"
				:data="items"
				:loading="loading"
				:row-key="row => row.id"
				:scroll-x="1000"
				remote
				><template #empty
					>暂无符合条件的公司。可导入合法取得的数据文件，或手工新增。</template
				></n-data-table
			></template
		>
		<template #pageRight
			><n-pagination
				v-model:page="page"
				:item-count="total"
				:page-size="50"
				simple
				:disabled="loading"
				@update:page="load"
		/></template>
	</bt-table-layout>
	<company-editor v-model:show="creating" :initial="null" :strategies="strategies" @saved="load" />
	<company-detail
		:id="selectedID"
		v-model:show="detailOpen"
		:strategies="strategies"
		@changed="load" />
</template>
<script setup lang="tsx">
import { NButton, NTag, type DataTableColumns } from 'naive-ui'
import { listCompanies, getStrategy } from '@/api/modules/sourcing'
import type { Company, Strategy } from '@/types/sourcing'
import { statusLabel, roleOptions, companyTypeOptions } from './state'
import CompanyEditor from './CompanyEditor.vue'
import CompanyDetail from './CompanyDetail.vue'
import StrategySelect from './StrategySelect.vue'
const props = withDefaults(defineProps<{ defaultStatus?: string }>(), { defaultStatus: '' })
const strategies = ref<Strategy[]>([]),
	selectedStrategy = ref<Strategy | null>(null),
	status = ref(props.defaultStatus),
	query = ref(''),
	page = ref(1),
	total = ref(0),
	items = ref<Company[]>([])
const loading = ref(false),
	failed = ref(false),
	creating = ref(false),
	detailOpen = ref(false),
	selectedID = ref(0)
let sequence = 0
const statuses = [
	{ label: '全部状态', value: '' },
	...['candidate', 'review', 'approved', 'excluded'].map(value => ({
		label: statusLabel[value],
		value,
	})),
]
const columns: DataTableColumns<Company> = [
	{
		key: 'name',
		title: '公司名称',
		minWidth: 220,
		render: row => (
			<NButton
				text
				type="primary"
				onClick={() => {
					selectedID.value = row.id
					detailOpen.value = true
				}}>
				{row.name}
			</NButton>
		),
	},
	{ key: 'domain', title: '域名', minWidth: 180, ellipsis: { tooltip: true } },
	{ key: 'country', title: '国家 / 地区', width: 110, render: row => row.country || '未知' },
	{
		key: 'entity_role',
		title: '身份',
		width: 140,
		render: row => roleOptions.find(item => item.value === row.entity_role)?.label || '待核实',
	},
	{
		key: 'company_type',
		title: '客户类型',
		width: 130,
		render: row =>
			companyTypeOptions.find(item => item.value === row.company_type)?.label || '待核实',
	},
	{
		key: 'status',
		title: '状态',
		width: 100,
		render: row => (
			<NTag
				size="small"
				type={
					row.status === 'approved' ? 'success' : row.status === 'excluded' ? 'error' : 'default'
				}>
				{statusLabel[row.status]}
			</NTag>
		),
	},
	{ key: 'version', title: '版本', width: 80, render: row => `v${row.version}` },
]
function search() {
	page.value = 1
	load()
}
async function load() {
	const current = ++sequence
	loading.value = true
	failed.value = false
	try {
		const data = await listCompanies({
			strategy_id: selectedStrategy.value?.id || 0,
			status: status.value,
			query: query.value.trim(),
			limit: 50,
			offset: (page.value - 1) * 50,
		})
		if (current === sequence) {
			items.value = data.list
			total.value = data.total
		}
	} catch {
		if (current === sequence) {
			items.value = []
			total.value = 0
			failed.value = true
		}
	} finally {
		if (current === sequence) loading.value = false
	}
}
const route = useRoute()
onMounted(async () => {
	const id = typeof route.query.strategy_id === 'string' ? Number(route.query.strategy_id) : 0
	if (Number.isSafeInteger(id) && id > 0) {
		try {
			selectedStrategy.value = await getStrategy(id)
		} catch {
			failed.value = true
			return
		}
	}
	await load()
})
</script>

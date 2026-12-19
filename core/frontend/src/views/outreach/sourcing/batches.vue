<template>
	<n-alert type="info" class="mb-16px"
		>按新加坡日期统一编号，原采集时间和来源仍保留。临时搜索仅保存我方任务信息，结果未保存。</n-alert
	>
	<n-alert v-if="error" type="error" class="mb-16px" role="alert">{{ error }}</n-alert>
	<n-alert v-if="handoffError" type="error" class="mb-16px" role="alert">{{
		handoffError
	}}</n-alert>
	<n-card>
		<n-flex class="mb-16px" align="center">
			<n-input
				v-model:value="date"
				placeholder="日期 YYYY-MM-DD"
				aria-label="批次日期"
				clearable
				style="width: 180px" />
			<n-select
				v-model:value="family"
				:options="families"
				aria-label="来源分类"
				style="width: 160px" />
			<n-input
				v-model:value="provider"
				placeholder="供应商 / 引擎"
				aria-label="供应商或引擎筛选"
				clearable
				style="width: 180px" />
			<n-select
				v-model:value="status"
				:options="statuses"
				aria-label="批次状态"
				style="width: 150px" />
			<n-button :loading="busy" @click="search">筛选 / 刷新</n-button>
			<n-button @click="router.push({ name: 'OutreachImports', query: { from: 'batches' } })">
				导入客户表格
			</n-button>
		</n-flex>
		<n-data-table
			:columns="columns"
			:data="items"
			:loading="busy"
			:row-key="row => row.id"
			:scroll-x="1450" />
		<n-flex justify="end" class="mt-16px"
			><n-pagination
				v-model:page="page"
				:item-count="total"
				:page-size="50"
				:disabled="busy"
				@update:page="load"
		/></n-flex>
	</n-card>
	<n-modal
		v-model:show="membersOpen"
		preset="card"
		:title="activeBatch?.name || '批次关联客户'"
		style="width: min(900px, 94vw)">
		<n-alert v-if="memberError" type="error" role="alert">{{ memberError }}</n-alert>
		<n-data-table
			:columns="memberColumns"
			:data="members"
			:loading="membersBusy"
			:row-key="row => row.id"
			:checked-row-keys="selectedCompanyIDs"
			:scroll-x="600"
			@update:checked-row-keys="updateSelectedCompanies" />
		<n-pagination
			v-model:page="memberPage"
			:item-count="memberTotal"
			:page-size="50"
			:disabled="membersBusy || previewBusy"
			@update:page="loadMembers" />
		<bulk-mail-preview
			v-if="membersOpen && activeBatch"
			:key="activeBatch.id"
			:batch-id="activeBatch.id"
			:company-ids="selectedCompanyIDs"
			:companies="members"
			:disabled="membersBusy"
			@busy="previewBusy = $event" />
	</n-modal>
	<company-detail :id="companyID" v-model:show="companyOpen" :strategies="[]" />
</template>
<script setup lang="tsx">
import { NButton, type DataTableColumns } from 'naive-ui'
import type { CustomerBatch, BatchCompany } from '@/types/customer-batches'
import { MAX_MAIL_PREVIEW_COMPANIES } from '@/api/modules/bulk-mail-preview'
import { listCustomerBatches, listBatchCompanies } from '@/api/modules/customer-batches'
import { statusLabel } from './state'
import BulkMailPreview from './BulkMailPreview.vue'
import CompanyDetail from './CompanyDetail.vue'
const router = useRouter()
const route = useRoute()
const date = ref(''),
	family = ref(''),
	provider = ref(''),
	status = ref(''),
	busy = ref(false),
	error = ref(''),
	handoffError = ref('')
const items = ref<CustomerBatch[]>([]),
	page = ref(1),
	total = ref(0)
const activeBatch = ref<CustomerBatch | null>(null),
	membersOpen = ref(false),
	membersBusy = ref(false),
	memberError = ref('')
const members = ref<BatchCompany[]>([]),
	memberPage = ref(1),
	memberTotal = ref(0),
	selectedCompanyIDs = ref<number[]>([]),
	previewBusy = ref(false),
	companyID = ref(0),
	companyOpen = ref(false)
const familyNames: Record<string, string> = {
	ai: 'AI',
	search_engine: '搜索引擎',
	customs: '海关',
	other_import: '其他导入',
	manual: '手动录入',
}
const families = [
	{ label: '全部来源', value: '' },
	...Object.entries(familyNames).map(([value, label]) => ({ value, label })),
]
const stateNames: Record<string, string> = {
	queued: '排队中',
	running: '处理中',
	completed: '已完成',
	success: '成功',
	partial: '部分完成',
	failed: '失败',
	interrupted: '已中断',
	cancelled: '已取消',
	cancelling: '取消中',
	refused: '未执行',
}
const statuses = [
	{ label: '全部状态', value: '' },
	...Object.entries(stateNames).map(([value, label]) => ({ value, label })),
]
let sequence = 0,
	memberSequence = 0,
	handoffSequence = 0
const columns: DataTableColumns<CustomerBatch> = [
	{
		key: 'action',
		title: '操作',
		width: 200,
		fixed: 'left',
		render: row =>
			row.storage_mode === 'ephemeral' ? (
				'临时结果未保存'
			) : (
				<>
					<NButton size="small" onClick={() => openMembers(row)}>
						选择客户
					</NButton>
					{['ai', 'local_filter', 'discovery'].includes(row.origin_kind) ? (
						<NButton size="small" class="ml-8px" onClick={() => openTask(row)}>
							查看任务
						</NButton>
					) : null}
				</>
			),
	},
	{ key: 'name', title: '日期批次', width: 280 },
	{
		key: 'family',
		title: '来源',
		width: 110,
		render: row =>
			row.operation === 'local_filter' ? '候选池筛选' : familyNames[row.family] || row.family,
	},
	{
		key: 'provider',
		title: '供应商 / 模型 / 来源说明',
		width: 240,
		render: row =>
			[row.provider, row.model, row.source_name].filter(Boolean).join(' · ') ||
			(row.operation === 'screen' ? '本地规则筛查' : row.family === 'manual' ? '手动' : '未指定'),
	},
	{ key: 'status', title: '状态', width: 100, render: row => stateNames[row.status] || row.status },
	{
		key: 'counts',
		title: '新增 / 复用 / 待审 / 冲突 / 失败',
		width: 250,
		render: row =>
			row.counts_known
				? `${row.new_count} / ${row.reused_count} / ${row.review_count} / ${row.conflict_count} / ${row.failed_count}`
				: '历史统计未知',
	},
	{
		key: 'remaining',
		title: '未处理 / 已取消 / 未核实结果',
		width: 220,
		render: row =>
			row.counts_known
				? `${row.unprocessed_count} / ${row.cancelled_count} / ${row.unknown_count}`
				: '统计未知',
	},
	{
		key: 'result_count',
		title: '处理结果数',
		width: 100,
		render: row => (row.counts_known ? row.result_count : '未核实'),
	},
]
const memberColumns: DataTableColumns<BatchCompany> = [
	{ type: 'selection', disabled: () => membersBusy.value || previewBusy.value },
	{ key: 'name', title: '公司', minWidth: 200 },
	{ key: 'domain', title: '域名', minWidth: 180 },
	{
		key: 'status',
		title: '状态',
		width: 100,
		render: row => statusLabel[row.status] || row.status,
	},
	{
		key: 'action',
		title: '资料',
		width: 110,
		render: row => (
			<NButton
				size="small"
				onClick={() => {
					companyID.value = row.id
					companyOpen.value = true
				}}>
				查看公司
			</NButton>
		),
	},
]
async function load() {
	const ticket = ++sequence
	busy.value = true
	error.value = ''
	try {
		const data = await listCustomerBatches({
			date: date.value.trim(),
			family: family.value,
			provider: provider.value.trim(),
			status: status.value,
			limit: 50,
			offset: (page.value - 1) * 50,
		})
		if (ticket === sequence) {
			items.value = data.list
			total.value = data.total
		}
	} catch {
		if (ticket === sequence) error.value = '批次读取失败，请核对日期格式和权限后重试。'
	} finally {
		if (ticket === sequence) busy.value = false
	}
}
function search() {
	page.value = 1
	load()
}
function openTask(row: CustomerBatch) {
	if (row.origin_kind === 'ai')
		router.push({ name: 'SourcingAssessment', query: { run_id: row.origin_id } })
	else
		router.push({
			name: 'SourcingResearch',
			query: { [row.origin_kind === 'discovery' ? 'discovery_id' : 'run_id']: row.origin_id },
		})
}
function openMembers(row: CustomerBatch) {
	handoffSequence++
	activeBatch.value = row
	memberPage.value = 1
	memberTotal.value = 0
	previewBusy.value = false
	membersOpen.value = true
	loadMembers()
}
async function openSourceBatch(originKind: unknown, originID: unknown) {
	const ticket = ++handoffSequence
	handoffError.value = ''
	if (
		(originKind !== 'import' && originKind !== 'ai') ||
		typeof originID !== 'string' ||
		!originID ||
		originID.length > 128
	)
		return
	try {
		const data = await listCustomerBatches({
			date: '',
			family: '',
			provider: '',
			status: '',
			origin_kind: originKind,
			origin_id: originID,
			limit: 1,
			offset: 0,
		})
		if (ticket !== handoffSequence) return
		const batch = data.list.find(
			row =>
				row.origin_kind === originKind &&
				row.origin_id === originID &&
				row.storage_mode !== 'ephemeral'
		)
		if (!batch) throw new Error('Source batch unavailable')
		openMembers(batch)
	} catch {
		if (ticket === handoffSequence)
			handoffError.value = '无法打开指定的客户批次，可在来源批次列表中按日期查找。'
	}
}
function updateSelectedCompanies(keys: (string | number)[]) {
	if (membersBusy.value || previewBusy.value) return
	const visible = new Set(members.value.map(company => company.id))
	selectedCompanyIDs.value = keys
		.filter((id): id is number => typeof id === 'number' && visible.has(id))
		.slice(0, MAX_MAIL_PREVIEW_COMPANIES)
}
async function loadMembers() {
	if (!activeBatch.value) return
	const ticket = ++memberSequence
	membersBusy.value = true
	memberError.value = ''
	selectedCompanyIDs.value = []
	members.value = []
	try {
		const data = await listBatchCompanies(activeBatch.value.id, (memberPage.value - 1) * 50)
		if (ticket === memberSequence) {
			members.value = data.list
			memberTotal.value = data.total
		}
	} catch {
		if (ticket === memberSequence)
			memberError.value = '关联客户读取失败，请重试；未改变任何客户资料。'
	} finally {
		if (ticket === memberSequence) membersBusy.value = false
	}
}
watch(
	membersOpen,
	open => {
		if (open) return
		memberSequence++
		membersBusy.value = false
		previewBusy.value = false
		selectedCompanyIDs.value = []
		members.value = []
	},
	{ flush: 'sync' }
)
onMounted(load)
watch(
	[() => route.query.origin_kind, () => route.query.origin_id],
	([kind, id]) => void openSourceBatch(kind, id),
	{ immediate: true }
)
onUnmounted(() => {
	sequence++
	memberSequence++
	handoffSequence++
})
</script>

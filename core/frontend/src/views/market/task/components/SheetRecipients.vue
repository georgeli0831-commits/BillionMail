<template>
	<section
		class="sheet-picker"
		:class="{ 'manual-picker': !!manualMode }"
		:aria-label="manualMode ? '手动添加收件人' : '从表格选择收件人'"
		:aria-busy="loading">
		<ManualEntry
			v-if="manualMode"
			ref="manual"
			:key="session"
			:mode="manualMode"
			:disabled="locked"
			:rows="sheet?.rows ?? []"
			@append="appendManual"
			@clear="setManual([])" />
		<template v-else>
			<n-flex align="center">
				<input
					ref="input"
					type="file"
					accept=".csv,.xls,.xlsx"
					hidden
					aria-label="选择收件人表格"
					:disabled="locked"
					@change="chooseFile" />
				<n-button :disabled="locked" :loading="loading" @click="input?.click()">
					{{ file ? '更换表格' : '选择表格' }}
				</n-button>
				<n-button
					class="download-template"
					type="primary"
					secondary
					:disabled="locked"
					:loading="downloading"
					@click="template"
					>下载模板</n-button
				>
				<span v-if="file" class="sheet-file">{{ file.name }}</span>
				<n-button v-if="file" text :disabled="locked" @click="removeFile">移除表格</n-button>
				<span v-else class="text-secondary">CSV、XLS、XLSX · 5 MiB 以内 · 最多 1000 行数据</span>
			</n-flex>
			<p v-if="downloadError" role="alert">模板下载失败，请重试。</p>
			<p v-if="amanda" class="text-secondary">
				<template v-if="!file"
					>每行填一个邮箱。填上联系人和公司，写邮件时就能自动替换称呼和标题。</template
				>
				表格留在本机，保存名单只提交勾选的邮箱。写进邮件的内容会随草稿保存。
			</p>
			<p v-else class="text-secondary">
				每行填一个邮箱。表格留在本机，点击「群发预检」只提交勾选的邮箱，不会发信。
			</p>
			<div v-if="names.length" class="sheet-fields">
				<div v-if="names.length > 1">
					<div>工作表</div>
					<n-select
						aria-label="工作表"
						placeholder="选择工作表"
						:value="sheetIndex"
						:options="names.map((label, value) => ({ label, value }))"
						:disabled="locked"
						@update:value="chooseSheet" />
				</div>
				<template v-if="sheet">
					<div>
						<div>邮箱列</div>
						<n-select
							aria-label="邮箱列"
							placeholder="选择邮箱列"
							:value="columns.email"
							:options="columnOptions"
							:disabled="locked"
							@update:value="chooseEmail" />
					</div>
					<div v-if="amanda" class="contact-column">
						<div>联系人列（选填）</div>
						<n-select
							aria-label="联系人列"
							placeholder="不使用联系人"
							clearable
							:value="columns.contact ?? null"
							:options="nameOptions"
							:disabled="locked"
							@update:value="chooseContact" />
					</div>
					<div>
						<div>公司列（选填）</div>
						<n-select
							aria-label="公司列"
							placeholder="不使用公司"
							clearable
							:value="columns.company"
							:options="companyOptions"
							:disabled="locked"
							@update:value="chooseCompany" />
					</div>
					<n-checkbox :checked="columns.header" :disabled="locked" @update:checked="chooseHeader">
						首行是表头
					</n-checkbox>
				</template>
			</div>
			<small v-if="sheet && amanda && selected.size" class="text-secondary">
				修改表头或列后需重新勾选，避免用错称呼。
			</small>
			<p v-if="loading" role="status">正在本地读取表格…</p>
			<n-alert v-if="error" type="error" role="alert">{{ error }}</n-alert>
		</template>
		<n-alert v-if="report?.message" type="info">{{ report.message }}</n-alert>
		<template v-if="report?.rows.length">
			<n-flex align="center" aria-live="polite">
				<strong
					>格式有效
					{{ report.counts.available + report.counts.reviewed + report.counts.processed }}</strong
				>
				<span>重复 {{ report.counts.duplicate }}</span>
				<span>无效 {{ report.counts.invalid }}</span>
				<span>空行 {{ report.counts.empty }}</span>
				<n-tag v-if="report.counts.reviewed" size="small"
					>已提交审核 {{ report.counts.reviewed }}</n-tag
				>
				<n-tag v-if="report.counts.processed" size="small"
					>本次已排队 {{ report.counts.processed }}</n-tag
				>
			</n-flex>
			<div v-if="amanda && !manualMode && allValid.length" class="personal-fields">
				<span
					>有联系人 {{ allValid.length - missingContact }} 人 · 有公司名
					{{ allValid.length - missingCompany }} 人</span
				>
				<n-button
					v-if="missingContact"
					text
					type="primary"
					:disabled="locked"
					@click="showOnly('missing-contact')"
					>缺联系人 {{ missingContact }} 人</n-button
				>
				<n-button
					v-if="missingCompany"
					text
					type="primary"
					:disabled="locked"
					@click="showOnly('missing-company')"
					>缺公司 {{ missingCompany }} 人</n-button
				>
				<small v-if="missingContact || missingCompany" class="text-secondary">
					点缺项查看名单。可以改选上方的列，或稍后逐封修改。
				</small>
			</div>
			<div v-if="amanda && allValid.length" class="history-check" role="status">
				<strong>发送记录核对</strong>
				<template v-if="historyState === 'ready'">
					<span>已发过 {{ sentCount }}</span>
					<span>结果待核实 {{ pendingCount }}</span>
					<span>未查到 {{ unmatched.length }}</span>
				</template>
				<span v-else-if="historyState === 'checking'">正在核对…</span>
				<span v-else-if="historyState === 'error'">核对失败，不能判断是否发过。</span>

				<n-button
					size="small"
					:disabled="locked || historyState === 'checking'"
					@click="checkHistory"
					>重新核对</n-button
				>
				<small>按后台回执匹配，已发过指邮件服务已受理。未查到不代表从未联系。</small>
			</div>
			<div class="sheet-filters">
				<n-select
					aria-label="筛选收件人"
					:options="filters"
					:value="filter"
					:disabled="locked"
					@update:value="filter = $event" />
				<n-input
					v-model:value="search"
					aria-label="搜索邮箱、联系人或公司"
					placeholder="搜索邮箱、联系人或公司"
					clearable
					:disabled="locked"
					:maxlength="320"
					autocomplete="off" />
			</div>
			<div v-if="amanda && filtering" class="selection-scope">
				<n-flex align="center">
					<strong>{{ filtered.length }} 条结果</strong>
					<n-button text type="primary" :disabled="locked" @click="showOnly('available')"
						>清除筛选</n-button
					>
				</n-flex>
				<n-flex v-if="first.length" align="center">
					<n-button
						v-if="selectedHere < first.length"
						:disabled="locked"
						@click="pickFiltered(true)">
						全选当前结果（{{ first.length }}）
					</n-button>
					<n-button v-if="selectedHere" :disabled="locked" @click="pickFiltered(false)">
						取消当前勾选（{{ selectedHere }}）
					</n-button>
				</n-flex>
				<small class="text-secondary">下方整份名单的选择按钮会忽略筛选，替换当前勾选。</small>
			</div>
			<n-flex v-if="allValid.length" align="center">
				<strong aria-live="polite"
					>已选 {{ selected.size }} /
					{{ amanda && !manualMode ? allValid.length : selectionLimit }} 人</strong
				>
				<template v-if="amanda">
					<n-button :disabled="locked" @click="update(processedKeys(allValid))"
						>{{ manualMode ? '全选手动名单' : '全选本次导入' }}（{{ allValid.length }}）</n-button
					>
					<n-button
						v-if="historyState === 'ready'"
						type="primary"
						secondary
						:disabled="locked || !unmatched.length"
						@click="update(processedKeys(unmatched))"
						>只选未查到记录（{{ unmatched.length }}）</n-button
					>
					<template v-if="!selected.size && first.length">
						<n-input
							v-model:value="pickCount"
							placeholder="输入数量"
							:input-props="{ inputmode: 'numeric', 'aria-label': '按顺序选择的邮箱数量' }"
							:maxlength="4"
							style="width: 110px"
							:disabled="locked" />
						<n-button :disabled="locked || !validCount" @click="selectCount"> 按数量选择 </n-button>
					</template>
				</template>
				<n-button
					v-else
					:disabled="locked || !!selected.size || !first.length"
					@click="selectFirst">
					选择前 50 个
				</n-button>
				<n-button v-if="selected.size" :disabled="locked" @click="clearSelection"
					>清空选择</n-button
				>
			</n-flex>
			<n-alert v-if="amanda && filtering && hiddenCount" type="warning" role="status">
				已选 {{ selected.size }} 人，其中 {{ hiddenCount }} 人不在当前筛选结果中。
			</n-alert>
			<CompanyHistory
				v-if="amanda && selected.size && historyState === 'ready'"
				:selected="selected"
				:companies="companies"
				:groups="historyGroups" />
			<p v-if="amanda" class="text-secondary">
				<template v-if="!allValid.length">没有可选邮箱。请检查邮箱列和表格中的地址。</template>
				<template v-else-if="first.length && !selected.size && pickCount && !validCount"
					>请输入 1 至 {{ first.length }} 的整数。</template
				>
				<template v-else>可逐个勾选或取消，翻页保留勾选。</template>
			</p>
			<p v-else class="text-secondary">
				当前结果 {{ filtered.length }} 行。“选择前 50 个”按筛选结果从第一行选起，翻页保留勾选。
			</p>
			<div
				v-if="pageRows.length"
				:key="page"
				class="sheet-list"
				role="list"
				aria-label="本地收件人列表">
				<div v-for="row in pageRows" :key="row.line" role="listitem" class="sheet-row">
					<n-checkbox
						:checked="canSelect(row) && selected.has(row.key)"
						:disabled="
							locked ||
							!canSelect(row) ||
							(!selected.has(row.key) && selected.size >= selectionLimit)
						"
						@update:checked="toggle(row, $event)">
						<span class="sheet-address" dir="auto">{{ row.address || '—' }}</span>
						<span
							v-if="row.contact || (amanda && canSelect(row) && !manualMode)"
							class="sheet-company">
							{{ row.contact || '未填联系人' }}
						</span>
						<span
							v-if="row.company || (amanda && canSelect(row) && !manualMode)"
							class="sheet-company text-secondary"
							dir="auto"
							>{{ row.company || '未填公司' }}</span
						>
					</n-checkbox>
					<span class="text-secondary sheet-status">
						<strong
							v-if="amanda && canSelect(row)"
							class="row-history"
							:class="{ prior: matches.has(row.key) }"
							>{{ historyLabel(row.key) }}</strong
						>
						<n-button
							v-if="manualMode"
							text
							:disabled="locked"
							:aria-label="'移除 ' + row.address"
							@click="removeManual(row)"
							>移除</n-button
						>
						<template v-else>第 {{ row.line }} 行</template
						><template v-if="row.status !== 'available'">
							· {{ row.reason || ROW_LABELS[row.status] }}</template
						>
					</span>
				</div>
			</div>
			<n-empty v-else description="没有符合当前筛选条件的记录" />
			<n-pagination
				v-if="filtered.length > PAGE_SIZE"
				:page="page"
				:page-size="PAGE_SIZE"
				:item-count="filtered.length"
				:disabled="locked"
				:page-slot="5"
				@update:page="page = $event" />
			<p v-if="amanda && selected.size" class="next-step" role="status">
				已选 {{ selected.size }} 人。下一步点「核对并保存所选名单」后写邮件，不会发信。
			</p>
		</template>
	</section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import ManualEntry from './ManualEntry.vue'
import CompanyHistory from './CompanyHistory.vue'
import type { GroupInfo } from '@/views/mail-groups/groups'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { matchHistory, type HistoryEntry, type CompanyHistoryEntry } from '../send-history'
import { parseLocalFile } from '@/views/outreach/sourcing/parser-client'
import type { ParsedSheet } from '@/views/outreach/sourcing/parser-core'
import { parseBatchCount } from '../amanda'
import {
	AMANDA_SHEET_LIMIT,
	PAGE_SIZE,
	RECIPIENT_LIMIT,
	ROW_LABELS,
	canSelect,
	defaultFilter,
	filterRecipients,
	inspectRecipients,
	processedKeys,
	selectedAddresses,
	suggestColumns,
	type ColumnChoice,
	type RecipientFilter,
	type SheetRecipient,
} from '../sheet-recipients'

const props = defineProps<{
	disabled: boolean
	processed?: string[]
	reviewed?: string[]
	amanda?: boolean
	manualMode?: 'single' | 'batch'
	historyGroups?: GroupInfo[]
	historyRevision?: number
}>()
const emit = defineEmits<{ change: [addresses: string]; busy: [value: boolean] }>()
const session = ref(0)
const manual = ref<InstanceType<typeof ManualEntry>>()
const input = ref<HTMLInputElement>()
const file = shallowRef<File>()
const loading = ref(false)
const locked = computed(() => props.disabled || loading.value)
const error = ref('')
const names = ref<string[]>([])
const sheetIndex = ref<number | null>(null)
const sheet = shallowRef<ParsedSheet>()
const columns = ref<ColumnChoice>({ header: true, email: null, company: null })
const search = ref('')
const filter = ref<RecipientFilter | 'sent' | 'unknown' | 'unmatched'>('available')
const page = ref(1)
const selected = shallowRef(new Set<string>())
const processed = computed(() => processedKeys(props.processed))
const reviewed = computed(() => processedKeys(props.reviewed))
const report = computed(
	() =>
		sheet.value && inspectRecipients(sheet.value, columns.value, processed.value, reviewed.value)
)
// These fields are local-only hints for rendering drafts. Never include them in review requests.
const contacts = computed(() => {
	const hints: Record<string, { contact: string; company: string }> = {}
	if (props.amanda) {
		for (const row of report.value?.rows ?? []) {
			if (selected.value.has(row.key) && canSelect(row)) {
				hints[row.key] = { contact: row.contact ?? '', company: row.company }
			}
		}
	}
	return hints
})
function setManual(rows: string[][], selectedKeys = new Set<string>()) {
	if (locked.value || !props.amanda || !props.manualMode) return
	columns.value = { email: 0, contact: 1, company: 2, header: true }
	sheet.value = rows.length
		? { sheet: '手动输入', columns: ['邮箱', '联系人', '公司'], rows }
		: undefined
	search.value = ''
	filter.value = 'available'
	page.value = 1
	pickCount.value = ''
	update(selectedKeys)
}
function appendManual(rows: string[][]) {
	const keys = new Set(selected.value)
	for (const [address] of rows) keys.add(address.toLowerCase())
	setManual([...(sheet.value?.rows ?? []), ...rows], keys)
}
function removeManual(row: SheetRecipient) {
	setManual(
		(sheet.value?.rows ?? []).filter(([email]) => email.toLowerCase() !== row.key),
		selected.value
	)
}
const columnOptions = computed(
	() =>
		sheet.value?.columns.map((name, value) => ({
			value,
			label: columns.value.header
				? `第 ${value + 1} 列 · ${name.trim().slice(0, 64)}`
				: `第 ${value + 1} 列`,
		})) ?? []
)
const nameOptions = computed(() =>
	columnOptions.value.filter(
		option => option.value !== columns.value.email && option.value !== columns.value.company
	)
)
const companyOptions = computed(() =>
	columnOptions.value.filter(
		option =>
			option.value !== columns.value.email &&
			(!props.amanda || option.value !== columns.value.contact)
	)
)
const filtering = computed(() => !!search.value.trim() || filter.value !== 'available')
const missingContact = computed(
	() => report.value?.rows.filter(row => canSelect(row) && !row.contact).length ?? 0
)
const missingCompany = computed(
	() => report.value?.rows.filter(row => canSelect(row) && !row.company).length ?? 0
)
const filters = computed(() => [
	...(props.amanda && historyState.value === 'ready'
		? [
				{ label: '已发过', value: 'sent' },
				{ label: '结果待核实', value: 'unknown' },
				{ label: '未查到发送记录', value: 'unmatched' },
			]
		: []),
	...(props.amanda && !props.manualMode
		? [
				{ label: '缺联系人', value: 'missing-contact' },
				{ label: '缺公司', value: 'missing-company' },
			]
		: []),
	{ label: '未提交审核', value: 'unreviewed' },
	{ label: '全部记录', value: 'all' },
	{ label: '已选择', value: 'selected' },
	...Object.entries(ROW_LABELS).map(([value, label]) => ({ value, label })),
])
const filtered = computed(() => {
	const kind = filter.value
	const rows = report.value?.rows ?? []
	if (kind !== 'sent' && kind !== 'unknown' && kind !== 'unmatched')
		return filterRecipients(rows, kind, search.value, selected.value)
	if (historyState.value !== 'ready') return []
	return filterRecipients(rows, 'available', search.value, selected.value).filter(row => {
		const item = matches.value.get(row.key)
		return kind === 'sent' ? !!item?.sent_at : kind === 'unknown' ? !!item && !item.sent_at : !item
	})
})
const selectedHere = computed(
	() => filtered.value.filter(row => canSelect(row) && selected.value.has(row.key)).length
)
const hiddenCount = computed(() => selected.value.size - selectedHere.value)
const selectionLimit = computed(() => (props.amanda ? AMANDA_SHEET_LIMIT : RECIPIENT_LIMIT))
const first = computed(() => selectedAddresses(filtered.value, undefined, selectionLimit.value))
const pickCount = ref('')
const validCount = computed(() => parseBatchCount(pickCount.value, first.value.length))
const pageRows = computed(() =>
	filtered.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE)
)
let version = 0
const user = useUserStore()
const downloading = ref(false)
const downloadError = ref(false)
async function template() {
	if (downloading.value || locked.value) return
	downloading.value = true
	downloadError.value = false
	try {
		const { default: XLSX } = await import('xlsx/dist/xlsx.full.min.js')
		const wb = XLSX.utils.book_new()
		const ws = XLSX.utils.aoa_to_sheet([['邮箱', '联系人', '公司', '来源', '备注']])
		ws['!cols'] = [{ wch: 38 }, { wch: 22 }, { wch: 32 }, { wch: 20 }, { wch: 40 }]
		ws['!autofilter'] = { ref: 'A1:E1' }
		XLSX.utils.book_append_sheet(wb, ws, '收件人')
		const file = new Blob([XLSX.write(wb, { type: 'array', bookType: 'xlsx' })], {
			type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
		})
		const url = URL.createObjectURL(file)
		const a = document.createElement('a')
		a.href = url
		a.download = 'OK-Whip-收件人导入模板.xlsx'
		document.body.appendChild(a)
		a.click()
		a.remove()
		window.setTimeout(() => URL.revokeObjectURL(url), 60000)
	} catch {
		downloadError.value = true
	} finally {
		downloading.value = false
	}
}
const historyState = ref<'empty' | 'checking' | 'ready' | 'error'>('empty')
const companies = shallowRef<Map<string, CompanyHistoryEntry>>()
const matches = shallowRef(new Map<string, HistoryEntry>())
const allValid = computed(() =>
	selectedAddresses(report.value?.rows ?? [], undefined, selectionLimit.value)
)
const sentCount = computed(
	() => Array.from(matches.value.values()).filter(r => r.sent_at > 0).length
)
const pendingCount = computed(() => matches.value.size - sentCount.value)
const unmatched = computed(() =>
	allValid.value.filter(email => !matches.value.has(email.toLowerCase()))
)
const historyLabel = (key: string) => {
	if (historyState.value === 'checking') return '核对中'
	if (historyState.value !== 'ready') return '未核实'
	const row = matches.value.get(key)
	if (!row) return '未查到发送记录'
	if (!row.sent_at) return '结果待核实'
	return (
		'已发过 · ' +
		new Date(row.sent_at * 1000).toLocaleDateString('zh-CN') +
		(row.pending ? ' · 另有待核实' : '')
	)
}
let checking: AbortController | undefined
async function checkHistory() {
	checking?.abort()
	checking = undefined
	matches.value = new Map()
	companies.value = undefined
	historyState.value = 'empty'
	if (!props.amanda || !allValid.value.length) return
	const task = new AbortController()
	checking = task
	const keys = allValid.value.map(a => a.toLowerCase())
	const timeout = window.setTimeout(() => task.abort(), 20000)
	historyState.value = 'checking'
	try {
		const result = await requestHealth('amanda_send_index', {}, user.login.token, task.signal)
		const hits = await matchHistory(result, keys, task.signal)
		if (checking !== task) return
		matches.value = hits.sent
		companies.value = hits.companies
		historyState.value = 'ready'
	} catch {
		if (checking === task) {
			historyState.value = 'error'
			if (['sent', 'unknown', 'unmatched'].includes(filter.value)) filter.value = 'available'
		}
	} finally {
		window.clearTimeout(timeout)
		if (checking === task) checking = undefined
	}
}
watch(
	[
		sheet,
		() => columns.value.email,
		() => columns.value.header,
		() => props.amanda,
		() => props.historyRevision,
	],
	checkHistory
)
watch(
	() => [user.login.token, user.isLogin],
	() => {
		session.value++
		version++
		checking?.abort()
		checking = undefined
		setBusy(false)
		file.value = sheet.value = undefined
		names.value = []
		resetSelection()
	},
	{ flush: 'sync' }
)

watch([filter, search], () => {
	page.value = 1
})
watch(
	() => filtered.value.length,
	count => {
		page.value = Math.min(page.value, Math.max(1, Math.ceil(count / PAGE_SIZE)))
	}
)
watch([processed, reviewed], resetSelection)
watch(selectionLimit, resetSelection)
watch(
	() => props.disabled,
	disabled => {
		if (disabled && loading.value) {
			version++
			setBusy(false)
		}
	}
)
onBeforeUnmount(() => {
	checking?.abort()
	checking = undefined
	version++
	setBusy(false)
})

function setBusy(value: boolean) {
	if (value === loading.value) return
	loading.value = value
	emit('busy', value)
}

function resetSelection() {
	selected.value = new Set()
	pickCount.value = ''
	search.value = ''
	filter.value = defaultFilter(reviewed.value)
	page.value = 1
	emit('change', '')
}

function removeFile() {
	if (locked.value) return
	version++
	file.value = undefined
	names.value = []
	sheet.value = undefined
	sheetIndex.value = null
	error.value = ''
	resetSelection()
}

function chooseFile(event: Event) {
	const element = event.target as HTMLInputElement
	const candidate = element.files?.[0]
	element.value = ''
	if (locked.value || !candidate) return
	removeFile()
	file.value = candidate
	void readFile(candidate)
}

function chooseSheet(index: number) {
	if (locked.value || !file.value || !names.value[index]) return
	sheet.value = undefined
	sheetIndex.value = index
	resetSelection()
	void readFile(file.value, index)
}

async function readFile(current: File, index?: number) {
	const id = ++version
	const active = () => id === version && current === file.value && !props.disabled
	setBusy(true)
	error.value = ''
	try {
		if (index === undefined) {
			const list = await parseLocalFile(current)
			if (!active()) return
			if (!Array.isArray(list) || !list.length) throw new Error()
			names.value = list
			if (list.length > 1) return
			index = 0
			sheetIndex.value = index
		}
		const parsed = await parseLocalFile(current, index, 'recipients')
		if (!active()) return
		if (
			Array.isArray(parsed) ||
			parsed.sheet !== names.value[index] ||
			!parsed.firstRow ||
			!parsed.formulaCells
		)
			throw new Error()
		columns.value = suggestColumns(parsed)
		sheet.value = parsed
		if (!allValid.value.length && report.value?.rows.length) filter.value = 'all'
	} catch (cause) {
		if (!active()) return
		sheetIndex.value = null
		const message = cause instanceof Error ? cause.message : ''
		error.value =
			/^(文件|请选择|压缩文件|加密文件|CSV |工作表 |解析超过)/.test(message) && message.length < 100
				? message
				: '无法读取表格，请核对文件格式和工作表。'
	} finally {
		if (id === version) setBusy(false)
	}
}

function chooseEmail(email: number) {
	if (locked.value) return
	columns.value.email = email
	if (columns.value.company === email) columns.value.company = null
	if (columns.value.contact === email) columns.value.contact = null
	resetSelection()
}
function chooseContact(contact: number | null) {
	if (locked.value) return
	columns.value.contact = contact
	resetSelection()
}
function chooseCompany(company: number | null) {
	if (locked.value) return
	columns.value.company = company
	resetSelection()
}
function chooseHeader(header: boolean) {
	if (locked.value) return
	columns.value.header = header
	resetSelection()
}

function update(keys: Set<string>) {
	if (locked.value) return
	const addresses = selectedAddresses(report.value?.rows ?? [], keys, selectionLimit.value)
	selected.value = processedKeys(addresses)
	emit('change', addresses.join('\n'))
}
const pending = computed(() => !!manual.value?.pending)
function recheck() {
	if (locked.value) return ''
	if (manual.value?.pending) {
		if (manual.value.add()) return ''
		if (manual.value.pending) return '请先修正手动输入的邮箱或联系人信息。'
	}
	if (!allValid.value.length) return '请先选择表格或手动输入邮箱，再核对是否发过。'
	void checkHistory()
	return ''
}
defineExpose({ contacts, recheck, pending, focus: () => manual.value?.focus(), historyState })
function toggle(row: SheetRecipient, checked: boolean) {
	if (locked.value || !canSelect(row)) return
	const keys = new Set(selected.value)
	if (checked && keys.size < selectionLimit.value) keys.add(row.key)
	else if (!checked) keys.delete(row.key)
	else return
	update(keys)
}
function selectFirst() {
	if (!selected.value.size) update(processedKeys(first.value))
}
function selectCount() {
	if (props.amanda && validCount.value && !selected.value.size)
		update(processedKeys(first.value.slice(0, validCount.value)))
}
function showOnly(kind: RecipientFilter) {
	if (locked.value) return
	search.value = ''
	filter.value = kind
	page.value = 1
}
function pickFiltered(include: boolean) {
	if (locked.value || !props.amanda || !filtering.value) return
	const keys = new Set(selected.value)
	for (const address of first.value) {
		if (include) keys.add(address.toLowerCase())
		else keys.delete(address.toLowerCase())
	}
	update(keys)
}
function clearSelection() {
	update(new Set())
}
</script>

<style scoped>
.sheet-picker {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 12px;
	margin-top: 12px;
}
.history-check {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	gap: 6px 12px;
	background: var(--color-bg-2);
	padding: 10px 12px;
	border-radius: 6px;
}
.history-check small {
	width: 100%;
	color: var(--color-text-2);
}
.row-history {
	display: block;
	font-weight: 500;
}
.row-history.prior {
	color: #b65c05;
	font-weight: 600;
}
.personal-fields {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 6px 12px;
}
.personal-fields small {
	width: 100%;
}
.selection-scope {
	display: grid;
	gap: 8px;
	padding: 10px 12px;
	border-left: 3px solid var(--color-primary-1);
	background-color: var(--color-bg-2);
}
.next-step {
	font-weight: 600;
}
.sheet-file {
	overflow-wrap: anywhere;
	min-width: 0;
}
.sheet-fields,
.sheet-filters {
	display: grid;
	align-items: end;
	grid-template-columns: repeat(auto-fit, minmax(min(100%, 156px), 1fr));
	gap: 10px;
}
.sheet-picker > p {
	margin: 0;
}
.sheet-fields > div:not(.n-checkbox) {
	display: grid;
	gap: 4px;
	min-width: 0;
}
.sheet-fields > .n-checkbox {
	display: inline-flex;
	min-height: 34px;
	align-items: center;
}
.sheet-list {
	border: 1px solid var(--n-border-color, #e5e7eb);
	border-radius: 6px;
	max-height: 288px;
	overflow-y: auto;
}
.sheet-row {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 6px;
	padding: 8px 12px;
	min-height: 44px;
}
.sheet-row + .sheet-row {
	border-top: 1px solid var(--n-border-color, #e5e7eb);
}
.sheet-row :deep(.n-checkbox__label) {
	min-width: 0;
	overflow-wrap: anywhere;
}
.sheet-row :deep(.n-checkbox) {
	min-width: 0;
	flex: 1;
}
.sheet-company {
	display: block;
	font-size: 13px;
}
.sheet-status {
	max-width: 32%;
	text-align: right;
	font-size: 12px;
}
.sheet-picker :deep(.n-pagination) {
	max-width: 100%;
	justify-self: end;
	overflow-x: auto;
}
@media (max-width: 640px) {
	.sheet-fields > div:not(.n-checkbox) {
		grid-template-columns: 8em minmax(0, 1fr);
		align-items: center;
	}
	.sheet-fields,
	.sheet-filters {
		grid-template-columns: minmax(0, 1fr);
	}
	.sheet-picker :deep(.n-pagination > .n-pagination-item:not(:first-child)) {
		margin: 0 0 0 4px;
	}
	.sheet-picker :deep(.personal-fields .n-button) {
		min-height: 34px;
	}
	.sheet-picker :deep(.n-input__input-el) {
		font-size: 16px;
	}
	.sheet-row {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-items: start;
		gap: 4px;
		padding: 10px;
	}
	.sheet-status {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 8px;
		padding-left: 22px;
		text-align: left;
		max-width: none;
	}
}
</style>

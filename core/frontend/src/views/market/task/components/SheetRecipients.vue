<template>
	<section class="sheet-picker" aria-label="从表格选择收件人" :aria-busy="loading">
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
			<span v-if="file" class="sheet-file">{{ file.name }}</span>
			<n-button v-if="file" text :disabled="locked" @click="removeFile">移除表格</n-button>
			<span v-else class="text-secondary">CSV、XLS、XLSX · 5 MiB 以内 · 最多 1000 行数据</span>
		</n-flex>
		<p class="text-secondary">
			表格只在浏览器中读取。点击下方“{{
				amanda ? '核对并保存所选名单' : '群发预检'
			}}”后，才会把勾选的邮箱提交到自有后台。不会上传原表和公司名，也不会发信。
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
				<div>
					<div>公司列（选填）</div>
					<n-select
						aria-label="公司列"
						placeholder="不显示公司"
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
		<p v-if="loading" role="status">正在本地读取表格…</p>
		<n-alert v-if="error" type="error" role="alert">{{ error }}</n-alert>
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
			<div class="sheet-filters">
				<n-select
					aria-label="筛选收件人"
					:options="filters"
					:value="filter"
					:disabled="locked"
					@update:value="filter = $event" />
				<n-input
					v-model:value="search"
					aria-label="搜索邮箱或公司"
					placeholder="搜索邮箱或公司"
					clearable
					:disabled="locked"
					:maxlength="320"
					autocomplete="off" />
			</div>
			<n-flex align="center">
				<strong aria-live="polite">已选 {{ selected.size }} / {{ selectionLimit }}</strong>
				<template v-if="amanda">
					<n-input
						v-model:value="pickCount"
						placeholder="输入数量"
						:input-props="{ inputmode: 'numeric', 'aria-label': '按顺序选择的邮箱数量' }"
						:maxlength="4"
						style="width: 110px"
						:disabled="locked || !!selected.size" />
					<n-button :disabled="locked || !!selected.size || !validCount" @click="selectCount">
						按数量选择
					</n-button>
					<n-button :disabled="locked || !!selected.size || !first.length" @click="selectFirst">
						全选当前结果（{{ first.length }}）
					</n-button>
				</template>
				<n-button
					v-else
					:disabled="locked || !!selected.size || !first.length"
					@click="selectFirst">
					选择前 50 个
				</n-button>
				<n-button :disabled="locked || !selected.size" @click="clearSelection">清空选择</n-button>
			</n-flex>
			<p v-if="amanda" class="text-secondary">
				当前可选 {{ first.length }} 个，按筛选后的表格顺序选择，翻页保留勾选。
				<template v-if="selected.size">可手动增减，重新按数量选择前请清空。</template>
				<template v-else-if="pickCount && !validCount">请输入不超过当前可选数量的正整数。</template>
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
						<span v-if="row.company" class="sheet-company text-secondary" dir="auto">{{
							row.company
						}}</span>
					</n-checkbox>
					<span class="text-secondary sheet-status">
						第 {{ row.line }} 行<template v-if="row.status !== 'available'">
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
		</template>
	</section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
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
}>()
const emit = defineEmits<{ change: [addresses: string]; busy: [value: boolean] }>()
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
const filter = ref<RecipientFilter>('available')
const page = ref(1)
const selected = shallowRef(new Set<string>())
const processed = computed(() => processedKeys(props.processed))
const reviewed = computed(() => processedKeys(props.reviewed))
const report = computed(
	() =>
		sheet.value && inspectRecipients(sheet.value, columns.value, processed.value, reviewed.value)
)
const columnOptions = computed(
	() =>
		sheet.value?.columns.map((name, value) => ({
			value,
			label: columns.value.header
				? `第 ${value + 1} 列 · ${name.trim().slice(0, 64)}`
				: `第 ${value + 1} 列`,
		})) ?? []
)
const companyOptions = computed(() =>
	columnOptions.value.filter(option => option.value !== columns.value.email)
)
const filters = computed(() => [
	{ label: '未提交审核', value: 'unreviewed' },
	{ label: '全部记录', value: 'all' },
	{ label: '已选择', value: 'selected' },
	...Object.entries(ROW_LABELS).map(([value, label]) => ({ value, label })),
])
const filtered = computed(() =>
	filterRecipients(report.value?.rows ?? [], filter.value, search.value, selected.value)
)
const selectionLimit = computed(() => (props.amanda ? AMANDA_SHEET_LIMIT : RECIPIENT_LIMIT))
const first = computed(() => selectedAddresses(filtered.value, undefined, selectionLimit.value))
const pickCount = ref('')
const validCount = computed(() => parseBatchCount(pickCount.value, first.value.length))
const pageRows = computed(() =>
	filtered.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE)
)
let version = 0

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
</style>

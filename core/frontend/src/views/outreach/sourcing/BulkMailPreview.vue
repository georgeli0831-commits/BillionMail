<template>
	<section class="mt-16px" aria-label="群发预检">
		<n-flex align="center">
			<n-button
				v-if="!savedDirect"
				type="primary"
				:disabled="disabled || !canPreview"
				:loading="busy"
				@click="preview">
				{{ amandaSheet ? '核对并保存所选名单' : '群发预检' }}
			</n-button>
			<slot name="recipient-tools" />
			<template v-if="!isManual && !separateCampaign && !savedDirect">
				<span v-if="companyIds.length">已选 {{ companyIds.length }} 家公司</span>
				<span v-else>勾选要检查的公司</span>
			</template>
			<n-button
				v-if="!isManual"
				:disabled="disabled || busy"
				:loading="listBusy"
				@click="loadReviews">
				{{ reviews ? '刷新审核名单' : '查看已提交名单' }}
			</n-button>
		</n-flex>
		<span v-if="fromSheet && manualRecipients" class="text-secondary">
			仅提交勾选的 {{ manualRecipients.split('\n').length }} 个邮箱到本后台核查，<template
				v-if="amandaSheet"
				>保存名单后还需审核邮件并确认发送。</template
			><template v-else>不会发送邮件。</template>
		</span>
		<p v-if="amandaSheet && busy" role="status">
			已核对 {{ checkedCount }} 个邮箱，请保持页面打开。
		</p>
		<n-alert v-if="error" class="mt-12px" type="error" role="alert">{{ error }}</n-alert>
		<n-alert v-if="listError" class="mt-12px" type="error" role="alert">{{ listError }}</n-alert>
		<n-alert v-if="consentNotice" class="mt-12px" type="info">{{ consentNotice }}</n-alert>
		<n-flex v-if="reviews?.length" class="mt-12px" align="center">
			<n-select
				v-model:value="selectedReviewId"
				:options="reviewOptions"
				:disabled="disabled || busy || listBusy"
				placeholder="选择已提交名单"
				aria-label="选择本批次已提交名单"
				style="width: min(100%, 360px)" />
			<n-button :disabled="disabled || busy || listBusy || !selectedReviewId" @click="openReview">
				打开审核名单
			</n-button>
		</n-flex>
		<p v-else-if="reviews" class="text-secondary mt-12px">暂无已提交的审核名单。</p>
		<template v-if="rows">
			<n-alert v-if="activeReview" class="mt-12px" type="info">
				<template v-if="activeReview.review_ids"
					>已分 {{ activeReview.review_ids.length }} 组保存，可一起审核</template
				>
				<template v-else
					>名单 #{{ activeReview.id }} ·
					{{ activeReview.campaign ? '已提交营销任务' : '待审核' }}</template
				>
				· {{ formatDate(activeReview.created_at) }}（新加坡时间）。此处显示提交时的记录。
			</n-alert>
			<p class="mt-12px" role="status">
				共 {{ rows.length }} 个邮箱，{{ amanda ? '可由你审核' : '可进入最终预览' }}
				{{ eligibleRecipients.length }} 个，已排除
				{{ rows.length - eligibleRecipients.length }} 个<template v-if="!amanda"
					>（含待核实）</template
				>。
			</p>
			<p class="text-secondary mt-12px mb-8px">
				<template v-if="amanda"
					>同一批每个邮箱只发一封。已发过的可以再次选择，退订、禁止联系和结果待核实的邮箱会被排除。</template
				>
				<template v-else
					>预检按邮箱去重，只查后台能核实的记录。其他系统或已经删除的历史需要人工核对。</template
				>
			</p>
			<n-flex class="mb-12px" align="center">
				<n-select
					v-model:value="filter"
					:options="statusOptions"
					aria-label="筛选预检结果"
					style="width: 220px" />
				<n-popconfirm v-if="reviewSelection && rows.length" @positive-click="submitReview">
					<template #trigger>
						<n-button :disabled="disabled || busy" :loading="busy">提交名单审核</n-button>
					</template>
					按提交时的后台记录重新核对并保存。提交仅供审核，不发送邮件。
				</n-popconfirm>
			</n-flex>
			<n-data-table
				:columns="visibleColumns"
				:data="visibleRows"
				:row-key="row => row.key"
				:scroll-x="amanda ? 630 : fromSheet || savedDirect ? 730 : 790"
				:max-height="360"
				:pagination="amandaSheet && visibleRows.length > 50 ? { pageSize: 50, pageSlot: 5 } : false"
				size="small" />
			<bulk-mail-campaign
				v-if="
					!amanda &&
					!separateCampaign &&
					activeReview &&
					(activeReview.campaign || rows.some(row => row.status === 'eligible'))
				"
				:key="activeReview.id"
				:review-id="activeReview.id"
				:expected-recipients="eligibleRecipients"
				:disabled="disabled || busy"
				:existing-receipt="activeReview.campaign"
				@busy="setCampaignBusy"
				@queued="setQueuedCampaign" />
			<p
				v-else-if="activeReview && !activeReview.campaign && !eligibleRecipients.length"
				class="mt-12px">
				这份名单目前没有符合发送条件的邮箱。
			</p>
		</template>
		<bulk-mail-consent
			v-if="!amanda && consentEmail"
			:key="consentEmail"
			:email="consentEmail"
			@close="consentEmail = ''"
			@changed="consentChanged" />
	</section>
</template>

<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NButton, type DataTableColumns } from 'naive-ui'
import type { BatchCompany } from '@/types/customer-batches'
import {
	MAX_MAIL_PREVIEW_COMPANIES,
	getBulkMailReview,
	listBulkMailReviews,
	listMyDirectReviews,
	previewBulkMail,
	previewManualBulkMail,
	submitBulkMailReview,
	submitManualBulkMail,
	type BulkMailPreviewRow,
	type BulkMailCampaignReceipt,
	type BulkMailReview,
	type BulkMailReviewSummary,
} from '@/api/modules/bulk-mail-preview'
import { writeIntent, type Intent } from './state'
import {
	canReviewAmanda,
	matchesSheetRows,
	newSheetIntent,
	saveAmandaSheet,
} from '@/views/market/task/amanda-sheet'
import { AMANDA_SHEET_LIMIT, RECIPIENT_LIMIT } from '@/views/market/task/sheet-recipients'
import BulkMailCampaign from './BulkMailCampaign.vue'
import BulkMailConsent from './BulkMailConsent.vue'

const props = defineProps<{
	batchId: number
	companyIds: number[]
	companies: BatchCompany[]
	disabled: boolean
	manualRecipients?: string
	separateCampaign?: boolean
	fromSheet?: boolean
	fromGroup?: boolean
	fromManual?: boolean
	savedDirect?: boolean
	amanda?: boolean
}>()
const emit = defineEmits<{ busy: [value: boolean]; review: [value: BulkMailReview | null] }>()

const labels = {
	invalid: '地址无效',
	blocked: '禁止联系',
	already_sent: props.amanda ? '已发过 · 可再次审核' : '已有发送记录',
	review: '待核实',
	eligible: props.amanda ? '可由你审核' : '符合预检条件',
}
const reasons: Record<string, string> = {
	invalid_email: '邮箱格式无效',
	missing_email: '这家公司没有可核对的邮箱',
	suppressed: '命中禁止联系名单',
	company_excluded: '公司已排除',
	archived_duplicate: '关联资料已归档为重复项',
	contact_opted_out: '原联系人已停用或退订',
	email_opt_in_revoked: '收件人已撤回营销邮件订阅许可',
	positive_send_evidence: '后台有发送成功证据',
	pending_or_unknown_send: '存在待发或结果未确认的记录',
	missing_email_opt_in: '缺少邮箱订阅同意记录',
	opt_in_without_matching_send: '有订阅同意，未找到匹配的发送记录',
}
const historyLabels: Record<string, string> = {
	outreach: '商务邮箱直发',
	campaign_https: 'HTTPS 营销邮件',
	campaign_smtp: '旧版 SMTP 营销邮件',
	api_mail: 'API 投递',
}
const singaporeTime = new Intl.DateTimeFormat('zh-CN', {
	timeZone: 'Asia/Singapore',
	year: 'numeric',
	month: '2-digit',
	day: '2-digit',
	hour: '2-digit',
	minute: '2-digit',
	hourCycle: 'h23',
})
const busy = ref(false)
const campaignBusy = ref(false)
const consentEmail = ref('')
const consentNotice = ref('')
const error = ref('')
const listBusy = ref(false)
const listError = ref('')
const reviews = ref<BulkMailReviewSummary[] | null>(null)
const activeReview = ref<BulkMailReview | null>(null)
const selectedReviewId = ref<number | null>(null)
const isManual = computed(() => props.manualRecipients !== undefined)
const amandaSheet = computed(() => !!props.amanda && !!props.fromSheet)
const checkedCount = ref(0)
const reviewSelection = ref<number[] | string | null>(null)
type PreviewTableRow = BulkMailPreviewRow & { key: number }
const rows = ref<PreviewTableRow[] | null>(null)
const eligibleRecipients = computed(() =>
	(rows.value ?? [])
		.filter(row => (props.amanda ? canReviewAmanda(row) : statusOf(row) === 'eligible'))
		.map(row => row.delivery_address ?? '')
)
const filter = ref('all')
const reviewOptions = computed(() =>
	(reviews.value ?? []).map(review => ({
		label: `#${review.id} · ${formatDate(review.created_at)} · ${review.recipient_count} 条`,
		value: review.id,
	}))
)
const visibleRows = computed(() =>
	filter.value === 'all'
		? (rows.value ?? [])
		: (rows.value ?? []).filter(row => statusOf(row) === filter.value)
)
const statusOptions = computed(() => {
	const counts = { invalid: 0, blocked: 0, already_sent: 0, review: 0, eligible: 0 }
	for (const row of rows.value ?? []) counts[statusOf(row)]++
	return [
		{ label: `全部（${rows.value?.length ?? 0}）`, value: 'all' },
		...Object.entries(counts).map(([value, count]) => ({
			label: `${labels[value as keyof typeof labels]}（${count}）`,
			value,
		})),
	]
})
const canPreview = computed(
	() =>
		!props.savedDirect &&
		!(amandaSheet.value && activeReview.value) &&
		!busy.value &&
		!campaignBusy.value &&
		(isManual.value
			? !!props.manualRecipients?.trim()
			: props.batchId > 0 &&
				props.companyIds.length > 0 &&
				props.companyIds.length <= MAX_MAIL_PREVIEW_COMPANIES)
)
const companyNames = computed(() => new Map(props.companies.map(row => [row.id, row.name])))
const columns: DataTableColumns<PreviewTableRow> = [
	{
		title: props.fromSheet || props.savedDirect ? '来源' : '公司',
		key: 'company_ids',
		minWidth: props.fromSheet || props.savedDirect ? 100 : 160,
		render: row =>
			props.fromSheet
				? props.fromGroup
					? '客户分组'
					: props.fromManual
						? '手动录入'
						: props.amanda
							? '邮件地址列表'
							: '表格选择'
				: props.savedDirect
					? props.amanda
						? '已存名单'
						: '表格或手动'
					: isManual.value
						? '手动录入'
						: row.company_ids.map(id => companyNames.value.get(id) || `公司 #${id}`).join('、'),
	},
	{ title: '邮箱', key: 'email', minWidth: 180, render: row => row.email || '—' },
	{
		title: '预检结果',
		key: 'status',
		minWidth: 170,
		render: row => {
			const label = labels[statusOf(row)]
			if (props.amanda && canReviewAmanda(row)) return label
			const detail = lookup(reasons, row.reason) || '请核对原始记录'
			return `${label} · ${detail}`
		},
	},
	{
		title: props.amanda ? '最近发送（北京时间）' : '最近发送（新加坡时间）',
		key: 'last_sent_at',
		minWidth: 180,
		render: row => {
			const source = lookup(historyLabels, row.history_source)
			return [formatDate(row.last_sent_at), source].filter(Boolean).join(' · ') || '—'
		},
	},
	{
		title: '订阅许可',
		key: 'permission',
		width: 100,
		render: row =>
			row.email && statusOf(row) !== 'invalid'
				? h(
						NButton,
						{
							size: 'tiny',
							disabled: props.disabled || busy.value || campaignBusy.value,
							onClick: () => {
								consentEmail.value = row.email
							},
						},
						{ default: () => '查看 / 记录' }
					)
				: '—',
	},
]
const visibleColumns = computed(() =>
	props.amanda ? columns.filter(c => !('key' in c && c.key === 'permission')) : columns
)

function lookup(values: Record<string, string>, key?: string) {
	return key && Object.hasOwn(values, key) ? values[key] : ''
}

function formatDate(seconds?: number) {
	const date = new Date((seconds ?? 0) * 1000)
	return seconds && !Number.isNaN(date.getTime()) ? singaporeTime.format(date) : ''
}

function statusOf(row: BulkMailPreviewRow): keyof typeof labels {
	if (props.amanda) {
		if (canReviewAmanda(row)) return row.status === 'already_sent' ? 'already_sent' : 'eligible'
		if (row.status === 'eligible' || row.status === 'already_sent') return 'review'
	}
	return Object.hasOwn(labels, row.status) ? (row.status as keyof typeof labels) : 'review'
}

let requestId = 0
let listRequestId = 0
let submitIntent: Intent | null = null
let sheetIntent: ReturnType<typeof newSheetIntent> | null = null
function setBusy(value: boolean) {
	busy.value = value
	emit('busy', value || campaignBusy.value)
}

function setCampaignBusy(value: boolean) {
	campaignBusy.value = value
	emit('busy', value || busy.value)
}

function setQueuedCampaign(receipt: BulkMailCampaignReceipt) {
	if (activeReview.value) activeReview.value.campaign = receipt
}

function resetResult() {
	rows.value = null
	error.value = ''
	consentEmail.value = ''
	consentNotice.value = ''
	activeReview.value = null
	reviewSelection.value = null
	filter.value = 'all'
}

watch(activeReview, value => emit('review', value), { flush: 'sync' })

function consentChanged() {
	resetResult()
	consentNotice.value = '订阅许可已更新。请重新预检名单，使用最新状态。'
}

watch(
	() => props.batchId,
	() => {
		requestId++
		listRequestId++
		resetResult()
		reviews.value = null
		selectedReviewId.value = null
		listError.value = ''
		listBusy.value = false
		submitIntent = null
		sheetIntent = null
		if (busy.value) setBusy(false)
	},
	{ flush: 'sync' }
)

watch(
	[() => props.companyIds, () => props.manualRecipients, amandaSheet],
	() => {
		if (!props.separateCampaign && activeReview.value) return
		requestId++
		sheetIntent = null
		resetResult()
		if (busy.value) setBusy(false)
	},
	{ flush: 'sync' }
)

watch(
	selectedReviewId,
	id => {
		if (props.savedDirect && activeReview.value && id !== activeReview.value.id) resetResult()
	},
	{ flush: 'sync' }
)

onMounted(() => {
	if (props.savedDirect) void loadReviews()
})
onBeforeUnmount(() => {
	requestId++
	listRequestId++
})

// A spreadsheet uses the same server checks as manual entry. Never accept
// extra addresses, lost rows or a changed delivery address in either response.
function matchesSheet(result: BulkMailPreviewRow[]) {
	if (!props.fromSheet) return true
	const selected = props.manualRecipients?.split('\n') ?? []
	return matchesSheetRows(
		selected,
		result,
		amandaSheet.value ? AMANDA_SHEET_LIMIT : RECIPIENT_LIMIT
	)
}

async function preview() {
	if (props.disabled || !canPreview.value) return
	const ticket = ++requestId
	const batchId = props.batchId
	const companyIds = [...props.companyIds].sort((a, b) => a - b)
	const addresses = props.manualRecipients?.trim()
	setBusy(true)
	resetResult()
	checkedCount.value = 0
	try {
		if (amandaSheet.value && addresses) {
			if (sheetIntent?.selection !== addresses) sheetIntent = newSheetIntent(addresses)
			const current = () =>
				ticket === requestId &&
				props.manualRecipients === addresses &&
				amandaSheet.value &&
				!props.disabled
			const combined = await saveAmandaSheet(sheetIntent, submitManualBulkMail, current, count => {
				checkedCount.value = count
			})
			if (ticket !== requestId) return
			if (!current() || !combined) throw new Error('Selection no longer active')
			showSavedReview(combined)
			sheetIntent = null
			return
		}
		const result =
			addresses === undefined
				? await previewBulkMail(batchId, companyIds)
				: await previewManualBulkMail(addresses)
		if (ticket !== requestId) return
		const expectedIds = new Set(companyIds)
		if (
			result?.batch_id !== batchId ||
			!Array.isArray(result.rows) ||
			!matchesSheet(result.rows) ||
			result.rows.some(
				row =>
					!Array.isArray(row?.company_ids) ||
					(addresses === undefined && row.company_ids.length === 0) ||
					(addresses === undefined && row.company_ids.some(id => !expectedIds.has(id)))
			)
		) {
			throw new Error('Invalid preview')
		}
		rows.value = result.rows.map((row, key) => ({ ...row, key }))
		reviewSelection.value = addresses ?? companyIds
	} catch {
		if (ticket === requestId)
			error.value = amandaSheet.value
				? `核对未完成，已确认保存 ${checkedCount.value} 个邮箱。整批尚未发信，请保留当前选择重试。`
				: addresses === undefined
					? '群发预检失败，请重试。'
					: '无法预检。请检查邮箱格式，单次最多 50 个地址。'
	} finally {
		if (ticket === requestId) setBusy(false)
	}
}

async function loadReviews() {
	if (props.disabled || listBusy.value || (!props.savedDirect && props.batchId <= 0)) return
	const ticket = ++listRequestId
	const batchId = props.batchId
	listBusy.value = true
	listError.value = ''
	try {
		const result = props.savedDirect
			? await listMyDirectReviews()
			: await listBulkMailReviews(batchId)
		if (ticket !== listRequestId) return
		if (!Array.isArray(result?.list) || result.list.some(row => row.batch_id !== batchId)) {
			throw new Error('Invalid review list')
		}
		reviews.value = result.list
		if (!result.list.some(row => row.id === selectedReviewId.value)) selectedReviewId.value = null
	} catch {
		if (ticket === listRequestId) listError.value = '审核名单读取失败，请重试。'
	} finally {
		if (ticket === listRequestId) listBusy.value = false
	}
}

function showSavedReview(record: BulkMailReview) {
	if (
		(!amandaSheet.value && record?.review_ids !== undefined) ||
		record?.batch_id !== props.batchId ||
		record.status !== 'pending_review' ||
		record.snapshot?.batch_id !== props.batchId ||
		!Array.isArray(record.snapshot.rows) ||
		!matchesSheet(record.snapshot.rows) ||
		!Number.isSafeInteger(record.id) ||
		record.id <= 0 ||
		record.recipient_count !== record.snapshot.rows.length
	) {
		throw new Error('Invalid saved review')
	}
	rows.value = record.snapshot.rows.map((row, key) => ({ ...row, key }))
	activeReview.value = record
	reviewSelection.value = null
	filter.value = 'all'
}

async function openReview() {
	if (props.disabled || busy.value || campaignBusy.value || !selectedReviewId.value) return
	const id = selectedReviewId.value
	const ticket = ++requestId
	setBusy(true)
	error.value = ''
	try {
		const record = await getBulkMailReview(id)
		if (ticket !== requestId) return
		if (record?.id !== id || (props.savedDirect && !reviews.value?.some(row => row.id === id)))
			throw new Error('Unexpected review ID')
		showSavedReview(record)
	} catch {
		if (ticket === requestId) error.value = '无法打开这份审核名单，请重试。'
	} finally {
		if (ticket === requestId) setBusy(false)
	}
}

async function submitReview() {
	if (props.disabled || busy.value || !reviewSelection.value || !rows.value?.length) return
	const ticket = ++requestId
	const batchId = props.batchId
	const selection = reviewSelection.value
	setBusy(true)
	error.value = ''
	try {
		submitIntent = writeIntent(submitIntent, [batchId, selection])
		const record =
			typeof selection === 'string'
				? await submitManualBulkMail(selection, submitIntent.key)
				: await submitBulkMailReview(batchId, selection, submitIntent.key)
		if (ticket !== requestId) return
		showSavedReview(record)
		submitIntent = null
		selectedReviewId.value = record.id
		await loadReviews()
	} catch {
		if (ticket === requestId) error.value = '提交结果未确认。请保留同一份名单重试。'
	} finally {
		if (ticket === requestId) setBusy(false)
	}
}
</script>

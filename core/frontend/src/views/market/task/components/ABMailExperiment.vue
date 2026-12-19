<template>
	<n-space class="ab-test" vertical size="large">
		<n-alert v-if="error" type="warning" role="alert">{{ error }}</n-alert>
		<n-card v-if="!run && !ready" size="small">
			<p class="mb-12px">{{ busy ? '正在核对测试状态…' : '暂时无法确认是否已有测试。' }}</p>
			<n-button :loading="busy" @click="refresh">刷新回执</n-button>
		</n-card>
		<n-alert v-else-if="!run && !enabled" type="warning">
			当前未启用五址测试，请先核对后台配置。
			<n-button text type="primary" :disabled="busy" @click="refresh">重新检查</n-button>
		</n-alert>
		<n-card v-else-if="!run" size="small" title="登记五址测试许可">
			<n-form label-placement="top" :disabled="busy">
				<n-form-item label="本次测试范围">
					<n-radio-group v-model:value="aOnly" class="ab-modes" aria-label="本次测试范围">
						<n-radio :value="true">每址只发一封（A 版）</n-radio>
						<n-radio :value="false">每址接收 A、B 各一封（共 10 封）</n-radio>
					</n-radio-group>
				</n-form-item>
				<p class="mb-12px">登记后无法更换范围。登记只锁定名单，核对并确认入队后才开始测试。</p>
				<n-form-item
					label="五个已确认同意的邮箱，每行一个"
					:feedback="addressError"
					:validation-status="addressError ? 'error' : undefined">
					<n-input
						v-model:value="addresses"
						placeholder="输入已获许可的 5 个不同测试邮箱"
						type="textarea"
						:rows="5"
						:maxlength="1280" />
				</n-form-item>
				<n-grid cols="1 m:2" responsive="screen" :x-gap="16">
					<n-gi>
						<n-form-item label="A 版模板">
							<n-select v-model:value="templateA" :options="choices('A')" />
						</n-form-item>
					</n-gi>
					<n-gi v-if="!aOnly || choices('B').length !== 1">
						<n-form-item :label="aOnly ? 'B 版模板（仅校验，不发送）' : 'B 版模板'">
							<n-select v-model:value="templateB" :options="choices('B')" />
						</n-form-item>
					</n-gi>
				</n-grid>
				<p v-if="!templateA || !templateB" class="mb-12px">
					两版锁定模板均须通过后台校验。{{ aOnly ? '本次只发送 A 版。' : '' }}
				</p>
				<p class="mb-8px text-secondary">发件人 {{ senderLabel || '待配置' }}</p>
				<p class="mb-12px text-secondary">页脚邮寄地址 {{ postalAddress || '待配置' }}</p>
				<n-checkbox v-model:checked="consent">
					{{ consentText }}
				</n-checkbox>
				<div class="mt-16px">
					<n-button type="primary" :loading="busy" :disabled="!canPrepare" @click="prepare">
						登记许可并锁定名单
					</n-button>
				</div>
			</n-form>
		</n-card>
		<template v-else>
			<n-card size="small" :title="`${run.a_only ? 'A 版测试' : 'A/B 测试'} #${run.id}`">
				<template #header-extra>
					<n-button :loading="busy" @click="refresh">刷新回执</n-button>
				</template>
				<p class="mb-8px">许可记录 {{ run.consent_reference }}</p>
				<p v-if="run.closed_at" class="mb-8px">
					已于
					{{ formatTime(run.closed_at) }} 关闭，无法恢复。关闭不会解除五址限制，也不会向客户发信。
				</p>
				<p v-else-if="expired" class="mb-8px">
					本次许可已过期，不能再入队。仍可核对回执并关闭测试。
				</p>
				<p v-else class="mb-8px">发送许可有效至 {{ formatTime(run.expires_at) }}（新加坡时间）。</p>
				<p v-if="run.a_only" class="mb-8px">每址只发一封 A 版，共 5 封，不追踪打开和点击。</p>
				<p v-else class="mb-8px">
					每址接收两封，共 10 封。A 版不追踪打开和点击。B 版开启追踪，须在 A
					版五封全部获服务商接收满 10 分钟后另行确认入队。
				</p>
				<p v-if="run.canary_verified_at" class="mb-8px">
					A 版首封已核验 · SPF {{ run.canary_spf }} · DKIM {{ run.canary_dkim }} · DMARC
					{{ run.canary_dmarc }}
				</p>
				<p v-if="!run.a_only && !run.closed_at && run.b_not_before">
					B 版最早可入队时间 {{ formatTime(run.b_not_before) }}（新加坡时间）
				</p>
			</n-card>
			<n-card
				v-for="variant in visibleVariants"
				:key="variant.variant"
				size="small"
				:title="`AB-TEST-${variant.variant}`">
				<template #header-extra>
					<n-button
						v-if="canPreview(variant.variant)"
						:loading="busy"
						@click="readPreview(variant.variant)">
						核对{{ variant.variant }}版
					</n-button>
				</template>
				<p v-if="variant.task_id" class="mb-8px">队列任务 #{{ variant.task_id }}</p>
				<p v-if="variant.template_sha256" class="mb-8px break-all">
					模板 SHA-256 {{ variant.template_sha256 }}
				</p>
				<n-table striped class="ab-receipts">
					<thead>
						<tr>
							<th>邮箱</th>
							<th>状态</th>
							<th>服务商编号</th>
							<th>接收时间</th>
							<th v-if="variant.variant === 'B'">首次打开 / 点击</th>
						</tr>
					</thead>
					<tbody>
						<tr v-for="row in variant.recipients" :key="row.position">
							<td data-label="邮箱">{{ row.email }}</td>
							<td data-label="状态">{{ receiptLabel(row.state) }}</td>
							<td data-label="服务商编号">{{ row.provider_id || '—' }}</td>
							<td data-label="接收时间">{{ formatTime(row.accepted_at) }}</td>
							<td v-if="variant.variant === 'B'" data-label="首次打开 / 点击">
								{{ formatTime(row.opened_at) }} / {{ formatTime(row.clicked_at) }}
							</td>
						</tr>
					</tbody>
				</n-table>
			</n-card>
			<n-card v-if="canVerify" size="small" title="核验 A 版首封原始邮件头">
				<p class="mb-12px">
					在已收到的 A 版首封邮件中打开 Gmail「显示原始邮件」，只复制邮件头。核验 SPF、DKIM、DMARC
					及退订签名通过后，队列将自动继续处理 A 版余下四封。
				</p>
				<n-input
					v-model:value="headers"
					type="textarea"
					:rows="7"
					:maxlength="30000"
					placeholder="粘贴首封邮件的邮件头"
					:disabled="busy" />
				<n-button
					class="mt-12px"
					type="primary"
					:loading="busy"
					:disabled="!headers.trim()"
					@click="verify">
					核实首封并放行 A 版余下四封
				</n-button>
			</n-card>
			<n-card
				v-if="preview && canPreview(preview.variant)"
				size="small"
				:title="`核对 ${preview.variant} 版并确认入队`">
				<p>发件人 {{ preview.sender }} · 回复到 {{ preview.reply_to }}</p>
				<p>主题 {{ preview.subject }}</p>
				<p>收件人 {{ preview.recipients.join('、') }}</p>
				<p class="break-all">模板 SHA-256 {{ preview.template_sha256 }}</p>
				<p class="mb-8px">
					打开追踪{{ preview.track_open ? '开启' : '关闭' }} · 点击追踪{{
						preview.track_click ? '开启' : '关闭'
					}}
				</p>
				<bt-preview :value="preview.html" height="350" />
				<n-popconfirm @positive-click="queue">
					<template #trigger>
						<n-button class="mt-12px" type="primary" :loading="busy" :disabled="busy">
							确认{{ preview.variant }}版入队
						</n-button>
					</template>
					<div class="ab-prompt">
						{{
							preview.variant === 'A'
								? '确认 5 个收件人和内容。先发 A 版首封，核验通过后放行余下四封。'
								: '确认向这 5 个测试邮箱各发送一封 B 版邮件。'
						}}
					</div>
				</n-popconfirm>
			</n-card>
			<n-card v-if="!run.closed_at" size="small" title="关闭测试">
				<p class="mb-12px">
					关闭后无法恢复，尚未发送的测试邮件将停止。此操作不会解除五址限制，也不会向客户发信。
				</p>
				<p v-if="!ready || unsettled" class="mb-12px" role="status">
					{{ ready ? '仍有邮件正在提交或结果未确认。请核实后刷新回执。' : '请先刷新回执。' }}
				</p>
				<n-alert v-if="confirmingClose" type="warning" role="alert">
					确定永久关闭测试 #{{ run.id }} 吗？关闭后无法重新登记。
					<n-space class="mt-12px">
						<n-button :disabled="busy" @click="cancelClose">取消</n-button>
						<n-button type="error" :loading="busy" :disabled="!canClose" @click="closeRun">
							确认永久关闭
						</n-button>
					</n-space>
				</n-alert>
				<n-button v-else :disabled="!canClose" @click="askClose">关闭本次测试</n-button>
			</n-card>
		</template>
	</n-space>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
	closeABMail,
	confirmABMailProof,
	getABMailStatus,
	prepareABMail,
	previewABMail,
	queueABMail,
	type ABMailPreview,
	type ABMailRun,
	type ABVariant,
} from '@/api/modules/ab-mail-experiment'
import type { Template } from '../../template/interface'

const props = defineProps<{
	sender: string | null
	senderLabel: string
	postalAddress: string
	templates: Template[]
}>()
const emit = defineEmits<{ busy: [value: boolean] }>()
const run = ref<ABMailRun>()
const preview = ref<ABMailPreview>()
const templateA = ref<number | null>(null)
const templateB = ref<number | null>(null)
const addresses = ref('')
const aOnly = ref(true)
const consent = ref(false)
const headers = ref('')
const busy = ref(false)
const ready = ref(false)
const enabled = ref(false)
const confirmingClose = ref(false)
const now = ref(Date.now() / 1000)
const error = ref('')
let prepareKey = ''
const consentText = computed(() =>
	aOnly.value
		? '确认这 5 个测试邮箱均已同意每址只接收 A 版一封，共 5 封。'
		: '确认这 5 个测试邮箱均已同意每址接收 A、B 各一封，共 10 封，B 版开启打开和点击追踪。'
)
const recipients = computed(() =>
	addresses.value
		.split(/\r?\n/)
		.map(value => value.trim())
		.filter(Boolean)
)
const addressError = computed(() => {
	const entries = recipients.value
	if (entries.length > 5) return '本次测试仅限 5 个邮箱。'
	if (new Set(entries.map(value => value.toLowerCase())).size !== entries.length)
		return '邮箱重复，请核对 5 个测试地址。'
	return ''
})
const canPrepare = computed(
	() =>
		ready.value &&
		enabled.value &&
		!run.value &&
		consent.value &&
		recipients.value.length === 5 &&
		!addressError.value &&
		!!templateA.value &&
		!!templateB.value &&
		!!props.sender &&
		!!props.postalAddress &&
		!busy.value
)
const visibleVariants = computed(
	() => run.value?.variants.filter(item => !run.value?.a_only || item.variant === 'A') ?? []
)
const expired = computed(() => !!run.value && now.value >= run.value.expires_at)
const unsettled = computed(() =>
	run.value?.variants.some(variant =>
		variant.recipients.some(row =>
			['sending', 'unknown', 'processing', 'uncertain'].includes(row.state)
		)
	)
)
const canClose = computed(
	() => !!run.value && ready.value && !busy.value && !run.value.closed_at && !unsettled.value
)
const canOperate = computed(
	() =>
		!!run.value &&
		enabled.value &&
		ready.value &&
		!run.value.closed_at &&
		!expired.value &&
		!confirmingClose.value
)
const canVerify = computed(
	() => canOperate.value && !!run.value?.canary_provider_id && !run.value.canary_verified_at
)
function canPreview(variant: ABVariant) {
	if (!canOperate.value || !run.value) return false
	if (
		variant === 'B' &&
		(!run.value.canary_verified_at || !run.value.b_not_before || now.value < run.value.b_not_before)
	)
		return false
	return visibleVariants.value.some(item => item.variant === variant && !item.task_id)
}
const localTime = new Intl.DateTimeFormat('zh-CN', {
	dateStyle: 'short',
	timeStyle: 'medium',
	timeZone: 'Asia/Singapore',
})
const receiptLabels: Record<string, string> = {
	accepted: '服务商已接收',
	pending: '等待发送',
	queued: '已入队',
	sending: '提交服务商中',
	reserved: '等待发送',
	not_queued: '未入队',
	processing: '提交服务商中',
	held: '等待顺序条件',
	rejected: '服务商拒收',
	failed: '发送失败',
	blocked: '已拦截',
	uncertain: '结果未确认',
	unknown: '结果未确认',
}
const receiptLabel = (state: string) => {
	if (run.value?.closed_at && ['queued', 'pending', 'reserved', 'held'].includes(state))
		return '测试已关闭，停止投递'
	return receiptLabels[state] || state || '未入队'
}
const formatTime = (seconds?: number) => (seconds ? localTime.format(seconds * 1000) : '—')

const choices = (variant: ABVariant) =>
	props.templates
		.filter(item => item.temp_name.startsWith(`AB-TEST-${variant} · `))
		.map(item => ({ label: item.temp_name, value: item.id }))

watch(
	() => props.templates,
	() => {
		for (const [variant, target] of [
			['A', templateA],
			['B', templateB],
		] as const) {
			const options = choices(variant)
			if (!options.some(choice => choice.value === target.value))
				target.value = options.length === 1 ? options[0].value : null
		}
	},
	{ immediate: true }
)
watch(
	[aOnly, addresses, templateA, templateB, () => props.sender, () => props.postalAddress],
	() => {
		consent.value = false
		prepareKey = ''
		clearPending()
	},
	{ flush: 'sync' }
)

function clearPending() {
	headers.value = ''
	preview.value = undefined
	confirmingClose.value = false
}

async function act(operation: () => Promise<void>) {
	if (busy.value) return
	busy.value = true
	emit('busy', true)
	error.value = ''
	try {
		await operation()
	} catch (failure) {
		ready.value = false
		clearPending()
		const body = failure as { msg?: unknown }
		error.value = typeof body?.msg === 'string' ? body.msg : '操作结果未确认，请刷新回执后再操作。'
	} finally {
		busy.value = false
		emit('busy', false)
	}
}

function applyRun(next: ABMailRun, id?: number) {
	if (
		!next?.id ||
		(id && id !== next.id) ||
		(id && !!run.value?.a_only !== !!next.a_only) ||
		(run.value?.closed_at && !next.closed_at) ||
		!next.variants?.some(item => item.variant === 'A') ||
		!next.variants.every(item => Array.isArray(item.recipients) && item.recipients.length === 5)
	)
		throw new Error()
	clearPending()
	now.value = Date.now() / 1000
	run.value = next
	addresses.value = ''
	ready.value = true
}

async function loadRun(id = 0) {
	clearPending()
	const status = await getABMailStatus(id)
	if (typeof status?.enabled !== 'boolean' || (id && !status.run)) throw new Error()
	enabled.value = status.enabled
	if (status.run) applyRun(status.run, id)
	else ready.value = true
}

const refresh = () => act(() => loadRun(run.value?.id))
function prepare() {
	if (!canPrepare.value) return
	return act(async () => {
		if (!templateA.value || !templateB.value || !props.sender) return
		prepareKey ||= crypto.randomUUID()
		const prepared = await prepareABMail({
			a_only: aOnly.value,
			recipients: recipients.value,
			consent_reference: '管理员' + consentText.value,
			confirmed: consent.value,
			template_a_id: templateA.value,
			template_b_id: templateB.value,
			sender: props.sender,
			postal_address: props.postalAddress,
			idempotency_key: prepareKey,
		})
		if (!!prepared.a_only !== aOnly.value) throw new Error()
		applyRun(prepared)
	})
}

const readPreview = (variant: ABVariant) =>
	act(async () => {
		if (!run.value || !canPreview(variant)) return
		preview.value = undefined
		const next = await previewABMail(run.value.id, variant)
		if (next.run_id !== run.value.id || next.variant !== variant || next.recipients?.length !== 5)
			throw new Error()
		preview.value = next
	})

const queue = () =>
	act(async () => {
		const item = preview.value
		if (!item || item.run_id !== run.value?.id || !canPreview(item.variant)) return
		preview.value = undefined
		await queueABMail(item)
		await loadRun(item.run_id)
	})

const verify = () =>
	act(async () => {
		const active = run.value
		if (!canVerify.value || !active?.canary_provider_id || !headers.value.trim()) return
		const original = headers.value
		headers.value = ''
		const verified = await confirmABMailProof(
			active.id,
			active.canary_provider_id,
			'Gmail 显示原始邮件',
			original
		)
		applyRun(verified, active.id)
	})

function askClose() {
	if (!canClose.value) return
	clearPending()
	confirmingClose.value = true
}
function cancelClose() {
	if (!busy.value) confirmingClose.value = false
}
function closeRun() {
	const id = run.value?.id
	if (!id || !confirmingClose.value || !canClose.value) return
	return act(async () => {
		const closed = await closeABMail(id)
		if (!closed.closed_at) throw new Error()
		applyRun(closed, id)
	})
}

let clock: number
onMounted(() => {
	clock = window.setInterval(() => {
		now.value = Date.now() / 1000
	}, 1000)
	void refresh()
})
onUnmounted(() => window.clearInterval(clock))
</script>

<style scoped>
.ab-test {
	min-width: 0;
	overflow-wrap: anywhere;
}
.ab-modes {
	display: grid;
	gap: 10px;
}
.ab-modes :deep(.n-radio__label) {
	white-space: normal;
}
.ab-prompt {
	max-width: min(250px, 65vw);
}
.ab-receipts {
	table-layout: fixed;
}
@media (max-width: 760px) {
	.ab-test :deep(.n-button) {
		max-width: 100%;
		min-height: 34px;
		height: auto;
		white-space: normal;
	}
	.ab-test :deep(.n-button__content) {
		line-height: 1.5;
		white-space: normal;
	}
	.ab-test :deep(.n-card-header) {
		flex-wrap: wrap;
		gap: 8px;
	}
	.ab-test :deep(.n-card-header__main) {
		flex: 1 1 130px;
	}
	.ab-receipts,
	.ab-receipts tbody,
	.ab-receipts tr {
		display: block;
	}
	.ab-receipts thead {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
	}
	.ab-receipts td {
		display: grid;
		grid-template-columns: minmax(4em, 30%) minmax(0, 1fr);
		gap: 8px;
		padding: 6px 8px;
	}
	.ab-receipts td::before {
		content: attr(data-label);
		opacity: 0.75;
	}
}
</style>

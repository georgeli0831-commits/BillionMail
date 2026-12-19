<template>
	<n-card size="small" class="mt-16px" title="确认群发">
		<n-alert v-if="receipt" type="success">
			{{ receipt.recipient_count }} 个邮箱已加入营销任务 #{{
				receipt.task_id
			}}。可在「邮件营销」查看发送状态。
		</n-alert>
		<template v-else>
			<n-alert v-if="error" type="warning" class="mb-12px" role="alert">{{ error }}</n-alert>
			<p v-if="!reviewId" class="text-secondary mb-12px">
				提交合格的收件名单后，可核对最终发送内容。
			</p>
			<n-alert v-if="!loading && (!senders.length || !postal)" type="info" class="mb-12px">
				请先保存{{ missingSettings }}。
				<n-button
					tag="a"
					href="/settings/mail-provider"
					target="_blank"
					rel="noopener"
					text
					type="primary"
					class="ml-8px">
					打开 HTTPS 邮件服务设置
				</n-button>
				<n-button
					text
					type="primary"
					class="ml-8px"
					:disabled="busy || uncertain"
					@click="loadOptions">
					刷新配置
				</n-button>
			</n-alert>
			<n-form label-placement="top" :disabled="disabled || loading || busy || uncertain">
				<p class="text-secondary mb-12px">
					本页使用 Resend 投递营销邮件。如需由 Amanda
					回复客户指定的业务资料，请在添加任务时选择「Amanda · 批量商务回复」。
				</p>
				<n-form-item label="发件身份">
					<n-select v-model:value="sender" :options="senders" placeholder="选择已确认的发件身份" />
				</n-form-item>
				<n-form-item label="已有邮件模板">
					<n-select
						v-model:value="template"
						:options="templates"
						filterable
						placeholder="选择模板" />
				</n-form-item>
				<n-form-item label="邮件主题">
					<n-input
						v-model:value="subject"
						:maxlength="220"
						placeholder="选择模板后自动带入，可修改" />
					<template v-if="selectedTemplate && !selectedTemplate.subject?.trim()" #feedback>
						此模板未设主题，暂用模板名称，可修改。
					</template>
				</n-form-item>
			</n-form>
			<div class="mb-12px">
				<div>邮件页脚邮寄地址</div>
				<div v-if="postal" aria-label="已配置的邮件页脚邮寄地址">{{ postal }}</div>
				<div v-else class="text-secondary">
					用于接收纸质信件的地址，保存后会自动加在每封营销邮件的页脚。
				</div>
			</div>
			<n-button
				v-if="!uncertain"
				:disabled="disabled || loading || busy || !complete"
				@click="preview">
				核对最终发送名单和正文
			</n-button>
			<n-alert v-if="prepared" type="info" class="mt-12px campaign-final" title="最终发送预览">
				<div>
					发件人 {{ prepared.result.sender.display_name }} &lt;{{
						prepared.result.sender.email
					}}&gt;
				</div>
				<div>回复地址 {{ prepared.result.sender.reply_to }}</div>
				<div>模板 {{ prepared.result.template_name }}</div>
				<div>主题 {{ prepared.result.subject }}</div>
				<div>企业邮寄地址 {{ prepared.result.postal_address }}</div>
				<p class="mt-12px"><strong>邮件正文</strong> · 仅显示文字和链接地址，图片不加载</p>
				<div class="mail-review" role="region" aria-label="邮件正文和退订说明" tabindex="0">
					{{ prepared.result.body_text }}
				</div>
				<div>实际收件人 {{ prepared.result.recipients.length }} 个</div>
				<n-scrollbar style="max-height: 124px">
					<ul class="pl-20px">
						<li v-for="email in prepared.result.recipients" :key="email">{{ email }}</li>
					</ul>
				</n-scrollbar>
			</n-alert>
			<n-alert v-if="prepared && blockMessage" role="status" type="warning" class="mt-12px">
				{{ blockMessage }}
			</n-alert>
			<n-popconfirm v-if="prepared && !blockMessage" @positive-click="queue">
				<template #trigger>
					<n-button type="primary" class="mt-12px" :loading="busy" :disabled="disabled || busy">
						{{ uncertain ? '重试确认同一任务' : '确认并加入发送队列' }}
					</n-button>
				</template>
				确认后将向以上 {{ prepared.result.recipients.length }} 个邮箱发送真实邮件。
			</n-popconfirm>
		</template>
	</n-card>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getMailProviderSettings } from '@/api/modules/mail-provider'
import { getTemplateAll } from '@/api/modules/market/template'
import type { Template } from '@/views/market/template/interface'
import { selectSender, senderChoices, templateSubject } from '@/views/market/task/compose-defaults'
import {
	previewBulkMailCampaign,
	queueBulkMailCampaign,
	type BulkMailCampaignInput,
	type BulkMailCampaignPreview,
	type BulkMailCampaignReceipt,
} from '@/api/modules/bulk-mail-preview'

const props = defineProps<{
	reviewId?: number
	expectedRecipients: string[]
	disabled: boolean
	existingReceipt?: BulkMailCampaignReceipt
}>()
const emit = defineEmits<{
	busy: [value: boolean]
	locked: [value: boolean]
	queued: [receipt: BulkMailCampaignReceipt]
}>()
const sender = ref<string | null>(null)
const template = ref<number | null>(null)
const subject = ref('')
const postal = ref('')
const senders = ref<{ label: string; value: string }[]>([])
const templateList = ref<Template[]>([])
const templates = computed(() =>
	templateList.value.map(item => ({ label: item.temp_name, value: item.id }))
)
const selectedTemplate = computed(() => templateList.value.find(item => item.id === template.value))
const missingSettings = computed(() =>
	[!senders.value.length && '已确认回复地址的发件身份', !postal.value && '邮件页脚邮寄地址']
		.filter(Boolean)
		.join('和')
)
const loading = ref(false)
const busy = ref(false)
const uncertain = ref(false)
const error = ref('')
const prepared = ref<{ input: BulkMailCampaignInput; result: BulkMailCampaignPreview } | null>(null)
const queued = ref<BulkMailCampaignReceipt | null>(null)
const receipt = computed(() => props.existingReceipt ?? queued.value)
const blockMessage = computed(() => {
	const policy = prepared.value?.result
	if (policy?.queue_allowed === true && policy.queue_block_reason === '') return ''
	if (policy?.queue_block_reason === 'test_scope')
		return '客户发送已锁定。当前仅允许指定的测试地址，可核对预览，不能加入发送队列。'
	if (policy?.queue_block_reason === 'test_open')
		return '客户发送已锁定。还有未结束的投递测试，本名单暂不能加入发送队列。'
	return '无法确认后台是否允许客户发送。请刷新后重新预览。'
})

function matchesRecipients(actual: string[]) {
	const expected = props.expectedRecipients
	return (
		Array.isArray(expected) &&
		expected.length > 0 &&
		expected.length <= 50 &&
		actual.length === expected.length &&
		actual.every(
			(email, index) => typeof email === 'string' && email.length > 0 && email === expected[index]
		) &&
		new Set(actual.map(email => email.toLowerCase())).size === actual.length
	)
}

let generation = 0

const complete = computed(
	() =>
		props.reviewId &&
		sender.value &&
		template.value &&
		subject.value.trim() &&
		postal.value.trim().length >= 10
)

function setBusy(value: boolean) {
	busy.value = value
	emit('busy', value)
}

watch(
	selectedTemplate,
	(next, previous) => {
		if (!subject.value.trim() || subject.value === templateSubject(previous))
			subject.value = templateSubject(next)
	},
	{ flush: 'sync' }
)

watch(
	[sender, template, subject, postal, () => props.reviewId],
	() => {
		prepared.value = null
		error.value = ''
	},
	{ flush: 'sync' }
)
watch(uncertain, value => emit('locked', value), { flush: 'sync' })
watch(
	() => props.reviewId,
	() => {
		queued.value = null
		uncertain.value = false
	},
	{ flush: 'sync' }
)

async function loadOptions() {
	if (loading.value) return
	const ticket = ++generation
	loading.value = true
	error.value = ''
	try {
		const [settings, items] = await Promise.all([getMailProviderSettings(), getTemplateAll()])
		if (ticket !== generation) return
		senders.value = settings.ready ? senderChoices(settings) : []
		sender.value = selectSender(senders.value, sender.value, settings.default_sender_email)
		postal.value = settings.postal_address?.trim() ?? ''
		templateList.value = Array.isArray(items)
			? items.filter(
					item =>
						Number.isSafeInteger(item?.id) && item.id > 0 && typeof item?.temp_name === 'string'
				)
			: []
	} catch {
		if (ticket === generation) error.value = '无法读取发件设置或邮件模板，请刷新配置重试。'
	} finally {
		if (ticket === generation) loading.value = false
	}
}

async function preview() {
	if (
		!complete.value ||
		!props.reviewId ||
		!sender.value ||
		!template.value ||
		receipt.value ||
		props.disabled ||
		busy.value ||
		uncertain.value
	)
		return
	const ticket = ++generation
	const input: BulkMailCampaignInput = {
		review_id: props.reviewId,
		template_id: template.value,
		sender: sender.value,
		subject: subject.value.trim(),
		postal_address: postal.value.trim(),
	}
	prepared.value = null
	error.value = ''
	setBusy(true)
	try {
		const result = await previewBulkMailCampaign(input)
		if (ticket !== generation) return
		if (
			props.reviewId !== input.review_id ||
			sender.value !== input.sender ||
			template.value !== input.template_id ||
			subject.value.trim() !== input.subject ||
			postal.value.trim() !== input.postal_address
		)
			return
		if (
			result?.review_id !== input.review_id ||
			result.sender?.email !== input.sender ||
			result.subject !== input.subject ||
			typeof result.body_text !== 'string' ||
			!result.body_text.trim() ||
			result.postal_address !== input.postal_address ||
			!Array.isArray(result.recipients) ||
			!result.recipients.length ||
			!matchesRecipients(result.recipients) ||
			!/^[a-f0-9]{64}$/.test(result.fingerprint)
		) {
			throw new Error('Invalid campaign preview')
		}
		prepared.value = { input, result }
	} catch {
		if (ticket === generation)
			error.value = '未能生成最终预览。请按提示检查收件人资格与发件设置，必要时重新预检。'
	} finally {
		if (ticket === generation) setBusy(false)
	}
}

async function queue() {
	const selection = prepared.value
	if (
		!selection ||
		blockMessage.value ||
		!matchesRecipients(selection.result.recipients) ||
		receipt.value ||
		props.disabled ||
		busy.value ||
		selection.input.review_id !== props.reviewId
	)
		return
	const ticket = ++generation
	error.value = ''
	setBusy(true)
	try {
		const result = await queueBulkMailCampaign(selection.input, selection.result.fingerprint)
		if (ticket !== generation) return
		if (
			!Number.isSafeInteger(result?.task_id) ||
			result.task_id < 1 ||
			result.recipient_count !== selection.result.recipients.length
		) {
			throw new Error('Invalid queue receipt')
		}
		queued.value = result
		emit('queued', result)
		prepared.value = null
		uncertain.value = false
	} catch {
		if (ticket === generation) {
			uncertain.value = true
			error.value = '提交结果未确认。可重试同一任务，也可到邮件营销核对。'
		}
	} finally {
		if (ticket === generation) setBusy(false)
	}
}

onMounted(() => {
	if (!receipt.value) void loadOptions()
})
onBeforeUnmount(() => {
	generation++
	if (busy.value) setBusy(false)
})
</script>

<style scoped>
.campaign-final {
	overflow-wrap: anywhere;
}
.mail-review {
	max-height: 320px;
	overflow: auto;
	white-space: pre-wrap;
	overflow-wrap: anywhere;
	margin: 8px 0 12px;
	padding: 12px;
	line-height: 1.65;
	border: 1px solid currentColor;
	border-radius: 6px;
}
</style>

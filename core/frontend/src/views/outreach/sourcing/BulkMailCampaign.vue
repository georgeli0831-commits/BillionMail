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
			<n-alert v-if="!loading && !senders.length" type="info" class="mb-12px">
				请在「设置 → HTTPS 邮件服务」配置群发发件邮箱并确认回复地址。
				<n-button text type="primary" :disabled="busy || uncertain" @click="loadOptions"
					>刷新配置</n-button
				>
			</n-alert>
			<n-form label-placement="top" :disabled="disabled || loading || busy || uncertain">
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
					<n-input v-model:value="subject" :maxlength="220" />
				</n-form-item>
				<n-form-item label="企业邮寄地址">
					<n-input
						v-model:value="postal"
						type="textarea"
						:maxlength="600"
						placeholder="填写邮件页脚使用的企业邮寄地址" />
				</n-form-item>
			</n-form>
			<n-button
				v-if="!uncertain"
				:disabled="disabled || loading || busy || !complete"
				@click="preview">
				核对最终发送名单
			</n-button>
			<n-alert v-if="prepared" type="info" class="mt-12px" title="最终发送预览">
				<div>
					发件人 {{ prepared.result.sender.display_name }} &lt;{{
						prepared.result.sender.email
					}}&gt;
				</div>
				<div>回复地址 {{ prepared.result.sender.reply_to }}</div>
				<div>模板 {{ prepared.result.template_name }}</div>
				<div>主题 {{ prepared.result.subject }}</div>
				<div>企业邮寄地址 {{ prepared.result.postal_address }}</div>
				<div>实际收件人 {{ prepared.result.recipients.length }} 个</div>
				<n-scrollbar style="max-height: 124px">
					<ul class="pl-20px">
						<li v-for="email in prepared.result.recipients" :key="email">{{ email }}</li>
					</ul>
				</n-scrollbar>
			</n-alert>
			<n-popconfirm v-if="prepared" @positive-click="queue">
				<template #trigger>
					<n-button type="primary" class="mt-12px" :loading="busy" :disabled="disabled || busy">
						{{ uncertain ? '重试确认同一任务' : '确认并加入发送队列' }}
					</n-button>
				</template>
				确认后后台会向上面列出的邮箱发送真实邮件。
			</n-popconfirm>
		</template>
	</n-card>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getMailProviderSettings } from '@/api/modules/mail-provider'
import { getTemplateAll } from '@/api/modules/market/template'
import {
	previewBulkMailCampaign,
	queueBulkMailCampaign,
	type BulkMailCampaignInput,
	type BulkMailCampaignPreview,
	type BulkMailCampaignReceipt,
} from '@/api/modules/bulk-mail-preview'

const props = defineProps<{
	reviewId?: number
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
const templates = ref<{ label: string; value: number }[]>([])
const loading = ref(false)
const busy = ref(false)
const uncertain = ref(false)
const error = ref('')
const prepared = ref<{ input: BulkMailCampaignInput; result: BulkMailCampaignPreview } | null>(null)
const queued = ref<BulkMailCampaignReceipt | null>(null)
const receipt = computed(() => props.existingReceipt ?? queued.value)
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
		const [settings, templateList] = await Promise.all([
			getMailProviderSettings(),
			getTemplateAll(),
		])
		if (ticket !== generation) return
		senders.value = settings.ready
			? (settings.sender_identities ?? [])
					.filter(item => item.reply_confirmed)
					.map(item => ({ label: `${item.display_name} <${item.email}>`, value: item.email }))
			: []
		templates.value = Array.isArray(templateList)
			? templateList
					.filter(
						item =>
							Number.isSafeInteger(item?.id) && item.id > 0 && typeof item?.temp_name === 'string'
					)
					.map(item => ({ label: item.temp_name, value: item.id }))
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
			result?.review_id !== input.review_id ||
			result.sender?.email !== input.sender ||
			result.subject !== input.subject ||
			result.postal_address !== input.postal_address ||
			!Array.isArray(result.recipients) ||
			!result.recipients.length ||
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
	if (!selection || receipt.value || props.disabled || busy.value) return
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

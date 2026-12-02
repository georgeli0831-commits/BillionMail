<template>
	<n-modal
		:show="true"
		preset="card"
		title="营销邮件订阅许可"
		style="width: min(580px, 94vw)"
		:mask-closable="!writing"
		:close-on-esc="!writing"
		:closable="!writing"
		@update:show="close">
		<p class="mb-12px">{{ email }}</p>
		<n-alert v-if="error" type="error" class="mb-12px" role="alert">{{ error }}</n-alert>
		<n-spin :show="loading">
			<n-alert v-if="permission" type="info" class="mb-12px">
				<div>当前状态 {{ statusLabels[permission.state] }}</div>
				<div v-if="permission.source">来源 {{ sourceLabels[permission.source] }}</div>
				<div v-if="permission.reference">凭证 {{ permission.reference }}</div>
				<div v-if="permission.occurred_at">
					{{ formatDate(permission.occurred_at) }}（新加坡时间）
				</div>
			</n-alert>
			<n-form v-if="permission" label-placement="top" :disabled="writing">
				<n-form-item label="操作">
					<n-radio-group v-model:value="mode">
						<n-space>
							<n-radio value="record">登记明确同意</n-radio>
							<n-radio value="revoke">记录收件人撤回</n-radio>
						</n-space>
					</n-radio-group>
				</n-form-item>
				<n-form-item v-if="mode === 'record'" label="许可来源">
					<n-select v-model:value="source" :options="sources" placeholder="选择同意凭证来源" />
				</n-form-item>
				<n-form-item label="可追溯的凭证编号">
					<n-input
						v-model:value="reference"
						:maxlength="320"
						placeholder="填写表单记录或确认邮件的凭证编号" />
				</n-form-item>
				<n-form-item label="收件人确认或撤回的时间（设备时区）">
					<n-date-picker v-model:value="occurredAt" type="datetime" clearable />
				</n-form-item>
				<n-checkbox v-if="mode === 'record'" v-model:checked="explicit" class="mb-12px">
					我已核对凭证，收件人明确同意接收营销邮件
				</n-checkbox>
				<n-popconfirm @positive-click="save">
					<template #trigger>
						<n-button type="primary" :loading="writing" :disabled="!valid">
							{{ mode === 'record' ? '保存许可' : '记录撤回' }}
						</n-button>
					</template>
					{{ mode === 'record' ? '确认登记这份订阅许可凭证？' : '确认记录该收件人撤回订阅许可？' }}
				</n-popconfirm>
			</n-form>
			<n-button v-else-if="!loading" @click="load">重新读取许可</n-button>
		</n-spin>
	</n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
	getBulkMailConsent,
	recordBulkMailConsent,
	revokeBulkMailConsent,
	type BulkMailConsent,
	type BulkMailConsentSource,
} from '@/api/modules/bulk-mail-preview'

const props = defineProps<{ email: string }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const permission = ref<BulkMailConsent | null>(null)
const loading = ref(false)
const writing = ref(false)
const error = ref('')
const mode = ref<'record' | 'revoke'>('record')
const source = ref<BulkMailConsentSource | null>(null)
const reference = ref('')
const occurredAt = ref<number | null>(null)
const explicit = ref(false)
let generation = 0

const statusLabels = { none: '无明确许可', granted: '已登记明确同意', revoked: '已撤回' }
const sourceLabels = {
	confirmed_form: '收件人确认的订阅表单',
	recipient_reply: '收件人明确同意的回复',
	signed_agreement: '收件人签署的营销邮件条款',
	recipient_withdrawal: '收件人请求撤回',
	system_unsubscribe: '系统退订',
}
const sources: { label: string; value: BulkMailConsentSource }[] = [
	{ label: sourceLabels.confirmed_form, value: 'confirmed_form' },
	{ label: sourceLabels.recipient_reply, value: 'recipient_reply' },
	{ label: sourceLabels.signed_agreement, value: 'signed_agreement' },
]
const singaporeTime = new Intl.DateTimeFormat('zh-CN', {
	timeZone: 'Asia/Singapore',
	dateStyle: 'medium',
	timeStyle: 'short',
})
const valid = computed(
	() =>
		!!permission.value &&
		!writing.value &&
		!!reference.value.trim() &&
		!!occurredAt.value &&
		occurredAt.value > 0 &&
		occurredAt.value <= Date.now() &&
		(mode.value === 'revoke' || (!!source.value && explicit.value))
)

watch(
	[mode, source, reference, occurredAt],
	() => {
		explicit.value = false
	},
	{ flush: 'sync' }
)

function formatDate(seconds: number) {
	return singaporeTime.format(seconds * 1000)
}

function close(show: boolean) {
	if (!show && !writing.value) emit('close')
}

function requirePermission(result: BulkMailConsent) {
	if (result?.email !== props.email || !Object.hasOwn(statusLabels, result.state)) {
		throw new Error('Invalid consent response')
	}
	return result
}

async function load() {
	if (loading.value) return
	const ticket = ++generation
	loading.value = true
	error.value = ''
	try {
		const value = await getBulkMailConsent(props.email)
		if (ticket !== generation) return
		permission.value = requirePermission(value)
		mode.value = permission.value.state === 'granted' ? 'revoke' : 'record'
	} catch {
		if (ticket === generation) error.value = '订阅许可读取失败，请重试。'
	} finally {
		if (ticket === generation) loading.value = false
	}
}

async function save() {
	if (!valid.value || !occurredAt.value) return
	const ticket = ++generation
	const evidence = {
		email: props.email,
		reference: reference.value.trim(),
		occurred_at: Math.floor(occurredAt.value / 1000),
	}
	error.value = ''
	writing.value = true
	try {
		const result =
			mode.value === 'record' && source.value
				? await recordBulkMailConsent({ ...evidence, source: source.value, explicit: true })
				: await revokeBulkMailConsent(evidence)
		if (ticket !== generation) return
		permission.value = requirePermission(result)
		emit('changed')
	} catch {
		if (ticket === generation) error.value = '许可更新未确认，请核对凭证后重试。'
	} finally {
		if (ticket === generation) writing.value = false
	}
}

onMounted(load)
onBeforeUnmount(() => {
	generation++
})
</script>

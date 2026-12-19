<template>
	<n-grid cols="1 m:2" responsive="screen" :x-gap="24" :y-gap="16">
		<n-gi>
			<p class="mb-12px text-secondary">
				手动输入 2 至 3 个已同意收取本次测试的邮箱，每个邮箱单独收到一封。
			</p>
			<n-form label-placement="top" :disabled="busy || uncertain">
				<n-form-item label="发件身份">
					<n-select
						v-model:value="sender"
						:options="senderOptions"
						placeholder="选择已确认的发件身份" />
				</n-form-item>
				<n-form-item label="测试邮箱">
					<n-input
						v-model:value="addresses"
						type="textarea"
						:maxlength="800"
						:autosize="{ minRows: 3, maxRows: 5 }"
						placeholder="每行一个测试邮箱，也可用逗号分隔" />
				</n-form-item>
				<n-form-item label="邮件模板">
					<n-select
						v-model:value="templateId"
						:options="templateOptions"
						filterable
						placeholder="选择测试邮件模板" />
				</n-form-item>
				<n-form-item label="邮件主题">
					<n-input v-model:value="subject" :maxlength="200" placeholder="选择模板后带入，可修改" />
				</n-form-item>
			</n-form>
			<n-alert v-if="error" type="warning" class="mb-12px" role="alert">{{ error }}</n-alert>
			<n-alert v-else-if="addresses.trim() && invalidRecipients" type="info" class="mb-12px">
				请输入 2 至 3 个不同的有效邮箱。
			</n-alert>
			<n-button v-if="!prepared" type="primary" :disabled="!canPreview" @click="prepare">
				预览批量测试
			</n-button>
			<n-popconfirm v-else-if="!results.length || canRetry" @positive-click="send">
				<template #trigger>
					<n-button type="primary" :loading="busy" :disabled="busy">
						{{ uncertain ? '核对同一批测试' : '确认发送本批测试' }}
					</n-button>
				</template>
				{{
					uncertain
						? '沿用原批次编号核对结果。'
						: `向预览列出的 ${prepared.request.recipients.length} 个邮箱各发送一封真实测试邮件。`
				}}
			</n-popconfirm>
			<div v-if="results.length" class="mt-12px" role="status">
				<p>
					{{ acceptedCount }} / {{ results.length }} 封已被邮件服务接收。到达收件箱请核对投递日志。
				</p>
				<ul class="mt-6px pl-20px">
					<li v-for="row in results" :key="row.recipient">
						{{ row.recipient }} · {{ resultLabels[row.status] }}
					</li>
				</ul>
			</div>
		</n-gi>
		<n-gi>
			<n-card title="批量测试预览" size="small">
				<template v-if="prepared">
					<p>发件人 {{ prepared.senderLabel }}</p>
					<ul aria-label="本批测试邮箱" class="pl-20px">
						<li v-for="email in prepared.request.recipients" :key="email">{{ email }}</li>
					</ul>
					<p class="mb-12px">主题 {{ prepared.request.subject }}</p>
					<bt-preview :value="prepared.content" height="420" />
				</template>
				<p v-else class="text-secondary">填写邮箱并选择模板后，可核对本批收件人和正文。</p>
			</n-card>
		</n-gi>
	</n-grid>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { sendTestBatch, type TestBatchRequest, type TestBatchRow } from '@/api/modules/market/task'
import type { Template } from '@/views/market/template/interface'
import { selectSender, templateSubject } from '../compose-defaults'

const props = defineProps<{
	senderOptions: { value: string; label: string }[]
	defaultSender: string | null
	templates: Template[]
}>()
const emit = defineEmits<{ busy: [value: boolean] }>()
const sender = ref<string | null>(null)
const templateId = ref<number | null>(null)
const addresses = ref('')
const subject = ref('')
const busy = ref(false)
const uncertain = ref(false)
const error = ref('')
const results = ref<TestBatchRow[]>([])
const requests = new Map<string, TestBatchRequest>()
const prepared = ref<{ request: TestBatchRequest; senderLabel: string; content: string } | null>(
	null
)
const selectedSender = computed(() =>
	props.senderOptions.find(option => option.value === sender.value)
)
const selectedTemplate = computed(() =>
	props.templates.find(template => template.id === templateId.value)
)
const templateOptions = computed(() =>
	props.templates.map(item => ({ label: item.temp_name, value: item.id }))
)
const recipients = computed(() => {
	const parsed = addresses.value
		.split(/[\r\n,;，；、]+/u)
		.map(email => email.trim())
		.filter(Boolean)
	return [...new Map(parsed.map(email => [email.toLowerCase(), email])).values()]
})
const invalidRecipients = computed(
	() =>
		recipients.value.length < 2 ||
		recipients.value.length > 3 ||
		recipients.value.some(
			email => email.length > 254 || !/^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/u.test(email)
		)
)
const canPreview = computed(
	() =>
		!busy.value &&
		!uncertain.value &&
		!!selectedSender.value &&
		!!selectedTemplate.value?.html_content &&
		!!subject.value.trim() &&
		!invalidRecipients.value
)
const resultLabels: Record<TestBatchRow['status'], string> = {
	accepted: '邮件服务已接收',
	blocked: '禁止联系',
	failed: '投递失败',
	unknown: '结果待确认',
	not_attempted: '尚未投递',
}
const acceptedCount = computed(() => results.value.filter(row => row.status === 'accepted').length)
const canRetry = computed(
	() =>
		results.value.some(row => row.status === 'unknown') ||
		(results.value.some(row => row.status === 'not_attempted') &&
			!results.value.some(row => row.status === 'blocked'))
)

watch(
	() => [props.senderOptions, props.defaultSender] as const,
	([options, defaultEmail]) => {
		if (!uncertain.value)
			sender.value = selectSender(options, sender.value, defaultEmail ?? undefined)
	},
	{ immediate: true }
)
watch(
	selectedTemplate,
	(next, previous) => {
		if (!subject.value.trim() || subject.value === templateSubject(previous))
			subject.value = templateSubject(next)
	},
	{ flush: 'sync' }
)
watch(
	[sender, templateId, addresses, subject],
	() => {
		prepared.value = null
		results.value = []
		error.value = ''
	},
	{ flush: 'sync' }
)
watch(busy, value => emit('busy', value), { flush: 'sync' })

async function fingerprint(value: string) {
	const hash = new Uint8Array(
		await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))
	)
	return Array.from(hash, byte => byte.toString(16).padStart(2, '0')).join('')
}

function batchRequestID(key: string) {
	const newID = crypto.randomUUID()
	try {
		const existing = sessionStorage.getItem(key)
		if (existing && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/u.test(existing)) return existing
		sessionStorage.setItem(key, newID)
	} catch {
		// The in-memory request still protects retries when storage is unavailable.
	}
	return newID
}

async function prepare() {
	const template = selectedTemplate.value
	const identity = selectedSender.value
	if (!canPreview.value || !template || !identity) return
	busy.value = true
	error.value = ''
	try {
		const fields = {
			addresser: identity.value,
			subject: subject.value.trim(),
			recipients: [...recipients.value].sort((a, b) =>
				a.toLowerCase().localeCompare(b.toLowerCase(), 'en')
			),
			template_id: template.id,
			template_sha256: await fingerprint(template.html_content),
		}
		const signature = 'okwhip-test-batch:' + (await fingerprint(JSON.stringify(fields)))
		const request = requests.get(signature) ?? {
			...fields,
			request_id: batchRequestID(signature),
			confirmed: true as const,
		}
		requests.set(signature, request)
		prepared.value = {
			request,
			senderLabel: identity.label,
			content: template.html_content,
		}
	} catch {
		error.value = '暂时无法生成预览，请重试。'
	} finally {
		busy.value = false
	}
}

async function send() {
	const request = prepared.value?.request
	if (busy.value || !request) return
	busy.value = true
	error.value = ''
	try {
		const receipt = await sendTestBatch(request)
		const expected = new Set(request.recipients.map(email => email.toLowerCase()))
		if (
			receipt?.request_id !== request.request_id ||
			!Array.isArray(receipt?.results) ||
			receipt.results.length !== expected.size ||
			!receipt.results.every(
				row =>
					Object.hasOwn(resultLabels, row.status) && expected.delete(row.recipient.toLowerCase())
			)
		) {
			throw new Error('Invalid test receipt')
		}
		results.value = receipt.results
		uncertain.value = canRetry.value
	} catch (reason) {
		if (
			!uncertain.value &&
			!results.value.length &&
			reason &&
			typeof reason === 'object' &&
			'code' in reason &&
			[403, 1003, 1006, 1007].includes(Number(reason.code))
		) {
			error.value = '发件设置、模板或名单未通过核对。请查看提示后重新预览。'
			prepared.value = null
			return
		}
		uncertain.value = true
		error.value = '未能确认本批结果。可沿用原批次编号核对，已接收的邮件不会重复投递。'
	} finally {
		busy.value = false
	}
}
</script>

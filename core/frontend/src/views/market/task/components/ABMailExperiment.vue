<template>
	<n-space vertical size="large">
		<n-alert v-if="error" type="warning" role="alert">{{ error }}</n-alert>
		<n-card v-if="!run" size="small" title="登记五址测试许可">
			<n-form label-placement="top" :disabled="busy">
				<n-form-item label="五个已确认同意的邮箱，每行一个">
					<n-input v-model:value="addresses" type="textarea" :rows="5" :maxlength="1280" />
				</n-form-item>
				<n-grid cols="1 m:2" responsive="screen" :x-gap="16">
					<n-gi>
						<n-form-item label="A 版模板">
							<n-select v-model:value="templateA" :options="choices('A')" />
						</n-form-item>
					</n-gi>
					<n-gi>
						<n-form-item label="B 版模板">
							<n-select v-model:value="templateB" :options="choices('B')" />
						</n-form-item>
					</n-gi>
				</n-grid>
				<p class="mb-8px text-secondary">发件人 {{ senderLabel || '待配置' }}</p>
				<p class="mb-12px text-secondary">页脚邮寄地址 {{ postalAddress || '待配置' }}</p>
				<n-checkbox v-model:checked="consent">
					确认这五个邮箱均同意本次测试，每址分别接收 A、B 各一封
				</n-checkbox>
				<div class="mt-16px">
					<n-button type="primary" :loading="busy" :disabled="!canPrepare" @click="prepare">
						登记许可并锁定名单
					</n-button>
				</div>
			</n-form>
		</n-card>
		<template v-else>
			<n-card size="small" :title="`A/B 试验 #${run.id}`">
				<template #header-extra>
					<n-button :loading="busy" @click="refresh">刷新回执</n-button>
				</template>
				<p class="mb-8px">许可记录 {{ run.consent_reference }}</p>
				<p v-if="run.closed_at" class="mb-8px">本次试验已结束。</p>
				<p v-else class="mb-8px">发送许可有效至 {{ formatTime(run.expires_at) }}。</p>
				<p class="mb-8px">
					A 版关闭打开和点击追踪。B 版开启追踪，并在 A 版五封全部获服务商接收满 10 分钟后开放。
				</p>
				<p v-if="run.canary_verified_at" class="mb-8px">
					A 版首封已核验 · SPF {{ run.canary_spf }} · DKIM {{ run.canary_dkim }} · DMARC
					{{ run.canary_dmarc }}
				</p>
				<p v-if="run.b_not_before">B 版最早可发送时间 {{ formatTime(run.b_not_before) }}</p>
			</n-card>
			<n-card
				v-for="variant in run.variants"
				:key="variant.variant"
				size="small"
				:title="`AB-TEST-${variant.variant}`">
				<template #header-extra>
					<n-button
						v-if="!variant.task_id && !run.closed_at"
						:loading="busy"
						@click="readPreview(variant.variant)">
						核对{{ variant.variant }}版
					</n-button>
				</template>
				<p v-if="variant.task_id" class="mb-8px">队列任务 #{{ variant.task_id }}</p>
				<p v-if="variant.template_sha256" class="mb-8px break-all">
					模板 SHA-256 {{ variant.template_sha256 }}
				</p>
				<n-table striped>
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
							<td>{{ row.email }}</td>
							<td>{{ receiptLabel(row.state) }}</td>
							<td class="break-all">{{ row.provider_id || '—' }}</td>
							<td>{{ formatTime(row.accepted_at) }}</td>
							<td v-if="variant.variant === 'B'">
								{{ formatTime(row.opened_at) }} / {{ formatTime(row.clicked_at) }}
							</td>
						</tr>
					</tbody>
				</n-table>
			</n-card>
			<n-card
				v-if="run.canary_provider_id && !run.canary_verified_at && !run.closed_at"
				size="small"
				title="核验 A 版首封原始邮件头">
				<p class="mb-12px">
					在已收到的 A 版首封邮件中打开
					Gmail「显示原始邮件」，复制邮件头。首封核验通过后，队列才会发送 A 版余下四封。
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
			<n-card v-if="preview" size="small" :title="`核对 ${preview.variant} 版并确认入队`">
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
					确认这批五个收件人及邮件内容。
				</n-popconfirm>
			</n-card>
		</template>
	</n-space>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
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
const consent = ref(false)
const headers = ref('')
const busy = ref(false)
const error = ref('')
let prepareKey = ''
const consentReference = '业主提供并确认的测试地址，2026-12-03'
const recipients = computed(() =>
	addresses.value
		.split(/\r?\n/)
		.map(value => value.trim())
		.filter(Boolean)
)
const canPrepare = computed(
	() =>
		consent.value &&
		recipients.value.length === 5 &&
		!!templateA.value &&
		!!templateB.value &&
		!!props.sender &&
		!!props.postalAddress &&
		!busy.value
)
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
const receiptLabel = (state: string) => receiptLabels[state] || state || '未入队'
const formatTime = (seconds?: number) => (seconds ? localTime.format(seconds * 1000) : '—')

const choices = (variant: ABVariant) =>
	props.templates
		.filter(item => item.temp_name.startsWith(`AB-TEST-${variant} · `))
		.map(item => ({ label: item.temp_name, value: item.id }))

watch(
	() => props.templates,
	() => {
		templateA.value ??= choices('A')[0]?.value ?? null
		templateB.value ??= choices('B')[0]?.value ?? null
	},
	{ immediate: true }
)
watch([addresses, templateA, templateB], () => {
	prepareKey = ''
})

async function act(operation: () => Promise<void>) {
	if (busy.value) return
	busy.value = true
	emit('busy', true)
	error.value = ''
	try {
		await operation()
	} catch (failure) {
		const body = failure as { msg?: unknown }
		error.value = typeof body?.msg === 'string' ? body.msg : '操作结果未确认，请刷新回执。'
	} finally {
		busy.value = false
		emit('busy', false)
	}
}

async function loadRun(id = 0) {
	const status = await getABMailStatus(id)
	run.value = status.run
}

const refresh = () => act(() => loadRun(run.value?.id))
const prepare = () =>
	act(async () => {
		if (!templateA.value || !templateB.value || !props.sender || !consent.value) return
		prepareKey ||= crypto.randomUUID()
		run.value = await prepareABMail({
			recipients: recipients.value,
			consent_reference: consentReference,
			confirmed: consent.value,
			template_a_id: templateA.value,
			template_b_id: templateB.value,
			sender: props.sender,
			postal_address: props.postalAddress,
			idempotency_key: prepareKey,
		})
		addresses.value = ''
	})

const readPreview = (variant: ABVariant) =>
	act(async () => {
		if (!run.value) return
		preview.value = undefined
		preview.value = await previewABMail(run.value.id, variant)
	})

const queue = () =>
	act(async () => {
		if (!preview.value) return
		await queueABMail(preview.value)
		preview.value = undefined
		await loadRun(run.value?.id)
	})

const verify = () =>
	act(async () => {
		const active = run.value
		if (!active?.canary_provider_id || !headers.value.trim()) return
		run.value = await confirmABMailProof(
			active.id,
			active.canary_provider_id,
			'Gmail 显示原始邮件',
			headers.value
		)
		headers.value = ''
	})

onMounted(refresh)
</script>

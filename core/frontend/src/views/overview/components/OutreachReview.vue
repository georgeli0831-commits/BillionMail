<template>
	<n-button size="small" :disabled="disabled" @click="visible = true">单封审核</n-button>
	<n-modal
		:show="visible"
		preset="card"
		title="商务联系单封审核"
		:style="{ width: 'min(600px, calc(100vw - 24px))', margin: '20px auto' }"
		:closable="!busy"
		:close-on-esc="!busy"
		:mask-closable="false"
		@update:show="close">
		<template v-if="receipt">
			<n-alert :type="receipt.state === 'accepted' ? 'success' : 'warning'" role="status">{{
				receiptText[receipt.state]
			}}</n-alert>
			<p v-if="receipt.reference">发件回执 ID {{ receipt.reference }}</p>
			<p v-if="receipt.state === 'unknown'">
				断网后请刷新总览，在“回执与反馈”中核对最近回执。暂未找到记录时也请勿重发。
			</p>
		</template>
		<template v-else>
			<p>
				公开来源不能代替收件许可。仅限已登记明确同意证据的美国企业。发信默认关闭，后台会复核许可、禁发、额度和时段。
			</p>
			<n-alert v-if="!ready" type="warning"
				>请先在 HTTPS 后台配置加密密钥，并启用至少一个参与排期的邮箱。</n-alert
			>
			<template v-if="preview">
				<p>
					美国 · {{ draft.candidate.state || '州未填，按美东时间' }} · {{ draft.candidate.category
					}}<br />{{ draft.candidate.source_url }}
				</p>
				<div class="letter">
					<p>发件人及回复地址 {{ preview.name }} &lt;{{ preview.mailbox }}&gt;</p>
					<p>收件人 {{ draft.candidate.email }}</p>
					<strong>{{ draft.subject }}</strong>
					<pre>{{ draft.body }}</pre>
					<pre
						>{{ preview.company }}
{{ preview.postal_address }}</pre
					>
					<p>
						To stop receiving these emails, reply "unsubscribe" or use this link:<br />[发送时生成个人退订链接]
					</p>
				</div>
				<p>
					序列第 {{ preview.step }} 封 · 邮箱日限 {{ preview.daily_limit }} 封 · 预览有效至
					{{ new Date(preview.expires_at * 1000).toLocaleString('zh-CN') }}
				</p>
				<p v-if="preview.reference">
					回执 ID {{ preview.reference }}。如遇断网，请在“回执与反馈”中核对后再处理，勿重复发送。
				</p>
				<n-checkbox v-model:checked="confirmed" :disabled="busy"
					>已核对本封邮件和许可，确认向此收件人发送一封真实邮件</n-checkbox
				>
			</template>
			<n-form v-else label-placement="top" :disabled="busy" @submit.prevent>
				<n-form-item label="美国企业邮箱">
					<n-input
						v-model:value="draft.candidate.email"
						placeholder="收件人的商务邮箱"
						:maxlength="254" />
				</n-form-item>
				<div class="fields">
					<n-form-item label="州代码">
						<n-input v-model:value="draft.candidate.state" placeholder="例如 CA" :maxlength="2" />
					</n-form-item>
					<n-form-item label="企业分类">
						<n-input
							v-model:value="draft.candidate.category"
							placeholder="例如餐饮设备经销商"
							:maxlength="120" />
					</n-form-item>
				</div>
				<n-form-item label="公开来源网址">
					<n-input
						v-model:value="draft.candidate.source_url"
						placeholder="列出此邮箱的公开网页"
						:maxlength="2048" />
				</n-form-item>
				<n-checkbox v-model:checked="draft.candidate.verified"
					>已在来源页核对确切邮箱和美国企业身份</n-checkbox
				>
				<n-form-item label="邮件主题" class="subject">
					<n-input v-model:value="draft.subject" :maxlength="160" placeholder="输入邮件主题" />
				</n-form-item>
				<n-form-item label="纯文本正文">
					<n-input
						v-model:value="draft.body"
						type="textarea"
						:maxlength="32000"
						:rows="4"
						placeholder="后台会附上运营主体、邮寄地址和退订链接" />
				</n-form-item>
			</n-form>
		</template>
		<n-alert v-if="error" type="error" role="alert">{{ error }}</n-alert>
		<template #footer>
			<div class="buttons">
				<n-button :disabled="busy" @click="close">关闭</n-button>
				<template v-if="!receipt">
					<n-button v-if="preview" :disabled="busy" @click="invalidate">返回修改</n-button>
					<n-button
						v-if="preview"
						type="warning"
						:loading="busy"
						:disabled="!confirmed || !ready"
						@click="submit(true)"
						>确认发出一封</n-button
					>
					<n-button
						v-else
						type="primary"
						:loading="busy"
						:disabled="!ready || !complete"
						@click="submit(false)"
						>核对并预览</n-button
					>
				</template>
			</div>
		</template>
	</n-modal>
</template>

<script setup lang="ts">
import { useUserStore } from '@/store'
import { type Health, NoAccess, requestHealth, ReviewRefused } from '../mail-health'

interface Preview {
	reference: string
	state: 'preview'
	mailbox: string
	name: string
	company: string
	postal_address: string
	fingerprint: string
	step: number
	daily_limit: number
	expires_at: number
}
const receiptText = {
	accepted: '发件服务已接受这封邮件。是否送达请查看后续回执。',
	rejected: '发件请求已被拒绝，请检查发信设置和许可。',
	unknown: '发信结果未确认，请先核对回执，切勿重发。',
}
type Receipt = { state: keyof typeof receiptText; reference: string }
const props = defineProps<{ status: Health; disabled: boolean }>()
const emit = defineEmits<{ denied: []; finished: [] }>()
const user = useUserStore()
const visible = ref(false)
const busy = ref(false)
const error = ref('')
const confirmed = ref(false)
const preview = ref<Preview | null>(null)
const receipt = ref<Receipt | null>(null)
const initial = () => ({
	candidate: {
		basis: 'public_business_contact',
		email: '',
		country: 'US',
		state: '',
		category: '',
		source_url: '',
		verified: false,
	},
	subject: '',
	body: '',
})
const draft = ref(initial())
const ready = computed(
	() =>
		window.isSecureContext &&
		window.location.protocol === 'https:' &&
		props.status.key_ready &&
		props.status.mailboxes.some(box => (box.provider ?? 'gmail') === 'gmail' && box.active)
)
const complete = computed(() => {
	const { candidate: c, subject, body } = draft.value
	return (
		c.verified &&
		c.email.trim() &&
		c.category.trim() &&
		c.source_url.trim() &&
		subject.trim() &&
		body.trim()
	)
})
let controller: AbortController | null = null

function invalidate() {
	preview.value = null
	confirmed.value = false
	error.value = ''
}
watch(draft, invalidate, { deep: true, flush: 'sync' })
watch(
	() => [
		draft.value.candidate.email,
		draft.value.candidate.state,
		draft.value.candidate.category,
		draft.value.candidate.source_url,
	],
	() => {
		draft.value.candidate.verified = false
	},
	{ flush: 'sync' }
)
function close() {
	if (busy.value) return
	visible.value = false
	draft.value = initial()
	if (receipt.value) emit('finished')
	receipt.value = null
}
function record(result: Receipt | undefined, reference: string) {
	receipt.value = {
		state: result?.state === 'accepted' || result?.state === 'rejected' ? result.state : 'unknown',
		reference: (typeof result?.reference === 'string' && result.reference) || reference,
	}
}

async function submit(send: boolean) {
	if (
		!visible.value ||
		props.disabled ||
		!user.isLogin ||
		!ready.value ||
		!complete.value ||
		busy.value ||
		receipt.value
	)
		return
	const current = preview.value
	if (send && (!current || !confirmed.value)) return
	if (send && current!.expires_at * 1000 <= Date.now()) {
		invalidate()
		error.value = '预览已过期，请重新核对。'
		return
	}
	const payload = {
		...draft.value,
		candidate: { ...draft.value.candidate },
		fingerprint: send ? current!.fingerprint : '',
		confirmed: send,
	}
	const revision = JSON.stringify(draft.value)
	const task = new AbortController()
	controller = task
	const timer = window.setTimeout(() => task.abort(), send ? 60000 : 20000)
	busy.value = true
	confirmed.value = false
	error.value = ''
	try {
		const data = await requestHealth(
			send ? 'outreach_dispatch' : 'outreach_preview',
			payload,
			user.login.token,
			task.signal
		)
		if (send) record(data, current!.reference)
		else if (
			revision === JSON.stringify(draft.value) &&
			data?.state === 'preview' &&
			[data.mailbox, data.name, data.company, data.postal_address, data.fingerprint].every(
				field => typeof field === 'string' && field.trim()
			) &&
			Number.isInteger(data.step) &&
			data.step >= 1 &&
			data.step <= 3 &&
			Number.isInteger(data.daily_limit) &&
			data.daily_limit > 0 &&
			data.daily_limit <= 50 &&
			Number.isSafeInteger(data.expires_at) &&
			data.expires_at * 1000 > Date.now()
		)
			preview.value = data
		else error.value = '预览已失效，请重新核对。'
	} catch (reason) {
		if (reason instanceof NoAccess) emit('denied')
		else if (reason instanceof ReviewRefused) {
			if (send)
				record(
					reason.receipt?.state ? reason.receipt : { state: 'rejected', reference: '' },
					current!.reference
				)
			error.value = reason.message || '未通过发信检查。'
		} else if (send) record(undefined, current!.reference)
		else error.value = '暂时无法获取预览，请检查企业资料和收件许可。'
	} finally {
		window.clearTimeout(timer)
		controller = null
		busy.value = false
	}
}
onUnmounted(() => controller?.abort())
</script>
<style scoped>
p {
	margin: 0 0 12px;
	overflow-wrap: anywhere;
}
.buttons {
	display: flex;
	justify-content: flex-end;
	gap: 8px;
	flex-wrap: wrap;
}
.fields {
	display: grid;
	grid-template-columns: 90px 1fr;
	gap: 12px;
}
.subject,
.letter,
.n-alert {
	margin-block: 12px;
}
.letter {
	border: 1px solid var(--n-border-color);
	padding: 16px;
	overflow-wrap: anywhere;
}
pre {
	white-space: pre-wrap;
	font-family: inherit;
	margin-block: 14px;
}
</style>

<template>
	<div class="mail-writer">
		<n-button
			size="small"
			secondary
			type="primary"
			:disabled="disabled || busy"
			:aria-expanded="open"
			@click="open = !open"
			>{{
				open
					? '收起 AI 助手'
					: reply
						? 'AI 拟回复'
						: individual
							? 'AI 单独为此人拟稿'
							: 'AI 个性化拟稿'
			}}</n-button
		>
		<div v-if="open" class="writer-panel">
			<div class="writer-controls">
				<label
					>写信目的<select v-model="scenario" :disabled="busy || disabled">
						<option v-for="[value, label] of scenarios" :key="value" :value="value">
							{{ label }}
						</option>
					</select></label
				>
				<label
					>客户类型<select v-model="audience" :disabled="busy || disabled">
						<option value="general">一般采购</option>
						<option value="distributor">分销商</option>
						<option value="retail">零售商</option>
						<option value="foodservice">餐饮客户</option>
					</select></label
				>
				<label
					>语言<select v-model="language" :disabled="busy || disabled">
						<option value="en">英语</option>
						<option value="zh">中文</option>
						<option value="es">西班牙语</option>
						<option value="fr">法语</option>
						<option value="de">德语</option>
						<option value="pt">葡萄牙语</option>
					</select></label
				>
				<label
					>语气<select v-model="tone" :disabled="busy || disabled">
						<option value="short">简洁直接</option>
						<option value="warm">自然亲切</option>
						<option value="formal">正式商务</option>
					</select></label
				>
				<n-button :loading="busy" :disabled="busy || disabled" type="primary" @click="generate"
					>生成草稿</n-button
				>
			</div>
			<small
				>每次生成调用一次 DeepSeek，消耗模型额度。仅发送上方选项，不读取来信或上传客户资料。{{
					reply ? '使用后可继续修改。' : '姓名和公司在本页逐人填入。'
				}}</small
			>
			<p v-if="message" role="status">{{ message }}</p>
			<div v-if="copy" class="proposal">
				<strong v-if="!reply">{{ copy.subject }}</strong>
				<pre>{{ reply ? replyBody : copy.body }}</pre>
				<n-flex align="center">
					<n-button size="small" type="primary" :disabled="disabled || busy" @click="apply">{{
						replace ? '确认替换现有正文' : '使用这份草稿'
					}}</n-button>
					<n-button size="small" :disabled="busy" @click="copy = undefined">放弃建议</n-button>
					<small v-if="replace"
						>替换后原稿不再保留，请先核对。{{
							reply
								? ''
								: individual
									? '仅替换当前客户的主题和正文。'
									: '共用主题和单独编辑的文案也会被替换。'
						}}</small
					>
				</n-flex>
			</div>
		</div>
	</div>
</template>
<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth, ReviewRefused } from '@/views/overview/mail-health'
import { personalizeText } from '../amanda'

const props = defineProps<{
	disabled: boolean
	reply?: boolean
	individual?: boolean
	replace: boolean
}>()
const emit = defineEmits<{ apply: [copy: { subject: string; body: string }] }>()
const user = useUserStore()
const open = ref(false)
const busy = ref(false)
const scenario = ref(props.reply ? 'reply' : 'intro')
const scenarios = props.reply
	? [
			['reply', '确认收到询盘'],
			['details', '询问采购细节'],
			['thanks', '感谢回复'],
			['sample', '样品需求'],
		]
	: [
			['intro', '初次介绍'],
			['expo', '展会跟进'],
			['catalog', '发送目录前询问'],
			['quote', '报价前确认需求'],
			['sample', '样品需求'],
			['followup', '跟进采购意向'],
		]
const tone = ref('short')
const language = ref('en')
const audience = ref('general')
const copy = ref<{ subject: string; body: string }>()
const message = ref('')
const replyBody = computed(() => personalizeText(copy.value?.body ?? ''))
let task: AbortController | undefined
function reset() {
	task?.abort()
	task = undefined
	busy.value = false
	message.value = ''
	copy.value = undefined
}
watch([scenario, tone, language, audience, () => user.login.token, () => user.isLogin], reset, {
	flush: 'sync',
})
onBeforeUnmount(reset)
async function generate() {
	if (busy.value || props.disabled || !user.isLogin || !user.login.token) return
	reset()
	const current = new AbortController()
	task = current
	busy.value = true
	const timer = window.setTimeout(() => current.abort(), 48000)
	try {
		const data = await requestHealth(
			'amanda_ai_draft',
			{
				scenario: scenario.value,
				tone: tone.value,
				language: language.value,
				audience: audience.value,
				confirmed: true,
			},
			user.login.token,
			current.signal
		)
		if (task !== current) return
		current.signal.throwIfAborted()
		if (
			typeof data?.subject !== 'string' ||
			typeof data.body !== 'string' ||
			!data.subject.trim() ||
			!data.body.trim() ||
			/[\r\n]/.test(data.subject) ||
			data.subject.length > 160 ||
			data.body.length > 10000
		)
			throw new Error()
		copy.value = { subject: data.subject, body: data.body }
	} catch (e) {
		if (task === current)
			message.value =
				e instanceof ReviewRefused ? e.message : '生成未完成。已保留原稿，不会自动重试。'
	} finally {
		window.clearTimeout(timer)
		if (task === current) {
			task = undefined
			busy.value = false
		}
	}
}
function apply() {
	if (!copy.value || props.disabled || busy.value) return
	emit('apply', {
		subject: copy.value.subject,
		body: props.reply ? replyBody.value : copy.value.body,
	})
	reset()
	open.value = false
}
</script>
<style scoped>
.mail-writer {
	margin: 8px 0;
	min-width: 0;
}
.writer-panel {
	border: 1px solid var(--color-border-1);
	border-radius: 8px;
	margin-top: 8px;
	padding: 12px;
}
.writer-controls {
	display: flex;
	flex-wrap: wrap;
	align-items: flex-end;
	gap: 10px;
	margin-bottom: 8px;
}
label {
	display: grid;
	gap: 4px;
	font-size: 13px;
}
select {
	background: var(--n-color, transparent);
	color: inherit;
	border: 1px solid var(--color-border-1);
	padding: 6px;
	border-radius: 5px;
	min-height: 34px;
	max-width: 100%;
}
.proposal {
	border-top: 1px solid var(--color-border-1);
	margin-top: 10px;
	padding-top: 10px;
}
pre {
	white-space: pre-wrap;
	font: inherit;
	overflow-wrap: anywhere;
	margin: 8px 0;
}
small {
	color: var(--color-text-2);
}
</style>

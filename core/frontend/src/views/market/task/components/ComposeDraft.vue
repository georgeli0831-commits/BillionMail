<template>
	<div class="compose-draft" role="status">
		<span :class="{ warning: !!problem }">{{ problem || status }}</span>
		<n-button v-if="problem && !conflict" size="tiny" :disabled="!!pending" @click="retry"
			>重试</n-button
		>
		<small>{{
			channel === 'amanda'
				? '保存名单后，可在其他设备继续编辑。'
				: '只保存主题、正文和模板设置，收件人需重新选择。'
		}}</small>
	</div>
</template>
<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { useUserStore } from '@/store'
import { validDesign, sameDesign, type MailDesign } from '@/views/mail-design/design'
import { requestHealth, ReviewRefused } from '@/views/overview/mail-health'

type TextFields = {
	design?: MailDesign
	subject: string
	body: string
	body_mode: 'plain' | 'html' | 'template'
	name: string
	template_id: number
	include_logo: boolean
}
const props = defineProps<{
	channel: 'amanda' | 'single'
	design?: MailDesign
	subject: string
	body: string
	mode?: TextFields['body_mode']
	name?: string
	templateId?: number | null
	includeLogo?: boolean
	frozen: boolean
}>()
const emit = defineEmits<{ restore: [value: TextFields] }>()
const user = useUserStore()
const fields = computed<TextFields>(() => ({
	subject: props.subject,
	body: props.body,
	body_mode: props.mode ?? 'plain',
	name: props.name ?? '',
	template_id: props.templateId ?? 0,
	include_logo: !!props.includeLogo,
	...(props.channel === 'amanda' && props.design ? { design: props.design } : {}),
}))
const snapshot = computed(() => JSON.stringify(fields.value))
const status = ref('正在读取草稿…')
const problem = ref('')
const pending = ref(false)
const conflict = ref(false)
let generation = 0,
	version = -1,
	confirmed = '',
	timer: number | undefined
let active: Promise<void> | undefined
let disposed = false
let restoring = false
const stamp = (time: number) =>
	new Date(time * 1000).toLocaleString('zh-CN', {
		month: 'numeric',
		day: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
	})
function validate(raw: unknown) {
	const value = raw as TextFields & { channel: string; version: number; updated_at: number }
	if (
		!value ||
		value.channel !== props.channel ||
		!Number.isSafeInteger(value.version) ||
		value.version < 0 ||
		!Number.isSafeInteger(value.updated_at) ||
		value.updated_at < 0 ||
		!['template', 'plain', 'html'].includes(value.body_mode) ||
		typeof value.include_logo !== 'boolean' ||
		!Number.isSafeInteger(value.template_id) ||
		value.template_id < 0 ||
		typeof value.subject !== 'string' ||
		typeof value.body !== 'string' ||
		typeof value.name !== 'string' ||
		(value.design !== undefined && (props.channel !== 'amanda' || !validDesign(value.design))) ||
		(props.channel === 'amanda' &&
			(value.body_mode !== 'plain' || value.include_logo || value.template_id || value.name))
	)
		throw new Error()
	return value
}
function run(save: boolean) {
	if (active || conflict.value || !user.isLogin || !user.login.token) return active
	const id = generation
	const before = snapshot.value
	const sent = fields.value
	const task = new AbortController()
	const timeout = window.setTimeout(() => task.abort(), 20000)
	pending.value = true
	problem.value = ''
	status.value = save ? '正在保存草稿…' : '正在读取草稿…'
	active = (async () => {
		try {
			const input = save
				? { action: 'save', channel: props.channel, version, ...sent }
				: { action: 'get', channel: props.channel }
			const result = validate(
				await requestHealth('amanda_compose_draft', input, user.login.token, task.signal)
			)
			task.signal.throwIfAborted()
			if (id !== generation) return
			if (save) {
				if (
					result.version !== version + 1 ||
					!sameDesign(result.design, sent.design) ||
					Object.keys(sent).some(
						k => k !== 'design' && result[k as keyof TextFields] !== sent[k as keyof TextFields]
					)
				)
					throw new Error()
				confirmed = before
			} else {
				confirmed = JSON.stringify({
					subject: result.subject,
					body: result.body,
					body_mode: result.body_mode,
					name: result.name,
					template_id: result.template_id,
					include_logo: result.include_logo,
					design: result.design,
				})
				if (result.version && confirmed !== snapshot.value) {
					if (
						before !== snapshot.value ||
						props.frozen ||
						sent.subject ||
						sent.body ||
						sent.name ||
						sent.design ||
						sent.template_id ||
						sent.include_logo ||
						sent.body_mode !== (props.channel === 'single' ? 'template' : 'plain')
					) {
						conflict.value = true
						problem.value = '已有其他草稿，本页内容已保留。请复制当前文字后刷新查看。'
						return
					}
					restoring = true
					emit('restore', result)
					await nextTick()
					if (id !== generation) return
					restoring = false
				}
			}
			version = result.version
			status.value = version
				? (save ? '草稿已保存 · ' : '已恢复草稿 · ') + stamp(result.updated_at)
				: '草稿自动保存'
		} catch (e) {
			if (id !== generation) return
			conflict.value = e instanceof ReviewRefused && e.message.includes('其他页面')
			problem.value =
				e instanceof ReviewRefused && e.message
					? e.message
					: save
						? '草稿尚未保存，请保留本页并重试。'
						: '草稿暂时没有打开，可稍后重试。'
		} finally {
			window.clearTimeout(timeout)
			if (id === generation) {
				active = undefined
				pending.value = false
				if (!problem.value && confirmed !== snapshot.value) schedule()
			}
		}
	})()
	return active
}
function flush() {
	window.clearTimeout(timer)
	if (!problem.value && version >= 0 && snapshot.value !== confirmed) return run(true)
	return active
}
// Wait for an in-flight restore/save first. Never acknowledge a newer edit
// based on an earlier response or retry a conflicting version automatically.
async function saveNow() {
	const id = generation
	await nextTick()
	if (disposed || id !== generation || props.frozen) return false
	await active
	if (
		disposed ||
		id !== generation ||
		props.frozen ||
		conflict.value ||
		problem.value ||
		version < 0
	)
		return false
	await flush()
	return (
		id === generation &&
		!disposed &&
		!problem.value &&
		!pending.value &&
		version > 0 &&
		snapshot.value === confirmed
	)
}
defineExpose({ saveNow, status, problem })
function schedule() {
	window.clearTimeout(timer)
	if (restoring || problem.value || version < 0 || active || snapshot.value === confirmed) return
	if (disposed) {
		void flush()
		return
	}
	status.value = '草稿待保存…'
	timer = window.setTimeout(flush, 500)
}
function retry() {
	void run(version >= 0)
}
function hide() {
	if (document.hidden) void flush()
}
function warning(e: BeforeUnloadEvent) {
	if (version >= 0 && (active || confirmed !== snapshot.value)) {
		void flush()
		e.preventDefault()
		e.returnValue = ''
	}
}
watch(snapshot, schedule)
watch(
	() => [user.login.token, user.isLogin],
	() => {
		generation++
		window.clearTimeout(timer)
		active = undefined
		restoring = false
		version = -1
		conflict.value = true
		problem.value = '登录状态已改变，请刷新后继续。'
		emit('restore', {
			subject: '',
			body: '',
			body_mode: props.channel === 'single' ? 'template' : 'plain',
			template_id: 0,
			name: '',
			include_logo: false,
		})
	},
	{ flush: 'sync' }
)
onMounted(() => {
	void run(false)
	document.addEventListener('visibilitychange', hide)
	window.addEventListener('beforeunload', warning)
})
onBeforeRouteLeave(async to => {
	await flush()
	await flush()
	if (to.path !== '/mail-drafts') return
	// Never open an older version in the draft box while a local change is unsaved.
	if (version >= 0 && snapshot.value !== confirmed) {
		return window.confirm('这次修改还没保存。放弃修改并打开草稿箱？')
	}
	if (version < 0 && (props.body || props.subject || props.design || props.name))
		return window.confirm('还没能保存当前邮件。放弃修改并打开草稿箱？')
})
onBeforeUnmount(() => {
	disposed = true
	document.removeEventListener('visibilitychange', hide)
	window.removeEventListener('beforeunload', warning)
	void flush()
})
</script>
<style scoped>
.compose-draft {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	gap: 4px 12px;
	font-size: 13px;
	margin-bottom: 12px;
	color: var(--color-text-2);
}
.compose-draft .warning {
	color: var(--color-text-1);
}
</style>

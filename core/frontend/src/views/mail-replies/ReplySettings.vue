<template>
	<div class="mode-line">
		<strong v-if="current?.mode === 'ai' && !inbox?.ai_enabled">AI 回复未启用</strong>
		<strong v-else-if="current" :class="{ automatic: current.mode !== 'manual' }">
			{{ modeLabels[current.mode]
			}}<template v-if="current.mode === 'preset'">
				· {{ current.presets[current.selected].name }}</template
			>
		</strong>
		<span v-else>{{ loading ? '正在读取回复模式…' : '回复模式未知' }}</span>
		<n-button :disabled="disabled || loading" @click="open">回复设置</n-button>
		<small
			v-if="
				current && (current.mode !== 'ai' || inbox?.ai_enabled) && availability(current.mode, inbox)
			"
			role="status"
			>{{ availability(current.mode, inbox) }}</small
		>
		<small v-if="saved" role="status">回复设置已保存。</small>
		<small v-if="error && !form" role="alert">{{ error }}</small>
	</div>
	<n-modal
		:show="!!form"
		preset="card"
		title="回复设置"
		:style="{ width: 'min(670px, calc(100vw - 24px))' }"
		:closable="!saving"
		:close-on-esc="!saving && !review"
		:mask-closable="false"
		@update:show="
			show => {
				if (!show) close()
			}
		">
		<div v-if="form" class="settings-editor">
			<template v-if="review">
				<h3>确认启用或更新自动回复</h3>
				<strong class="automatic">{{ modeLabels[review.mode] }}</strong>
				<p>保存后，系统会直接回复新来信，无需你逐封审核。请先核对下方内容。</p>
				<template v-if="review.mode === 'preset'">
					<b>{{ review.presets[review.selected].name }}</b>
					<pre dir="auto">{{ review.presets[review.selected].body }}</pre>
				</template>
				<template v-else>
					<b>自有服务器 AI 要求</b>
					<pre dir="auto">{{ review.instruction || '使用系统默认要求' }}</pre>
					<p>AI 根据往来内容生成并发送回复，可能出错。</p>
				</template>
			</template>
			<template v-else>
				<fieldset>
					<legend>回复方式</legend>
					<label v-for="key in modes" :key="key">
						<input v-model="form.mode" type="radio" :value="key" name="reply-mode" />
						{{ modeLabels[key] }}
					</label>
					<small v-if="!inbox?.ai_enabled && form.mode !== 'ai'">AI 回复未启用</small>
				</fieldset>
				<p v-if="form.mode === 'manual'">由你编辑、预览并确认发送。不会自动回复。</p>
				<p v-else-if="form.mode === 'ai' && inbox?.ai_enabled">
					自有服务器 AI 根据邮件往来和下方要求自动生成回复，预设原文不会直接发送。
				</p>
				<p v-else-if="form.mode === 'preset'">
					仅在你确认开启后，才会使用所选预设原文自动回复。请使用通用称呼。
				</p>
				<div class="row">
					<strong>预设语句（{{ form.presets.length }}/10）</strong>
					<n-button size="small" :disabled="form.presets.length >= 10" @click="add"
						>添加预设</n-button
					>
				</div>
				<template v-if="preset">
					<div class="row">
						<select v-model="form.selected" aria-label="选择预设语句">
							<option v-for="(row, i) in form.presets" :key="i" :value="i">
								{{ i + 1 }} · {{ row.name || '未命名' }}
							</option>
						</select>
						<n-button size="small" @click="remove">移除本条</n-button>
					</div>
					<n-input
						v-model:value="preset.name"
						:input-props="{ 'aria-label': '预设名称' }"
						placeholder="预设名称，最多 30 字" />
					<n-input
						v-model:value="preset.body"
						:input-props="{ 'aria-label': '预设正文' }"
						type="textarea"
						:autosize="{ minRows: 3, maxRows: 8 }"
						placeholder="预设原文，最多 2,000 字" />
				</template>
				<p v-else>添加后可用于手动插入或预设原文自动回复。</p>
				<strong v-if="inbox?.ai_enabled">自有服务器 AI 要求（选填）</strong>
				<n-input
					v-if="inbox?.ai_enabled"
					v-model:value="form.instruction"
					:input-props="{ 'aria-label': 'AI 要求' }"
					type="textarea"
					:autosize="{ minRows: 2, maxRows: 6 }"
					placeholder="语气、语言、回答范围等，最多 1,000 字" />
			</template>
			<p v-if="form.mode !== 'manual'" class="automatic">
				仅回复启用后与 Amanda 已发记录匹配的新来信，不补发旧来信。每个会话 24 小时最多自动回复 1
				次，占用 Amanda 当日发送额度。
			</p>
			<p v-if="issue || error" role="alert">{{ issue || error }}</p>
			<div class="row actions">
				<n-button :disabled="saving" @click="review ? (review = undefined) : close()">{{
					review ? '返回修改' : '取消'
				}}</n-button>
				<n-button
					type="primary"
					:disabled="!!issue || saving || disabled || !current"
					:loading="saving"
					@click="submit">
					{{
						review ? '确认自动回复并保存' : form.mode === 'manual' ? '保存回复设置' : '核对自动回复'
					}}
				</n-button>
			</div>
		</div>
	</n-modal>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth, ReviewRefused } from '@/views/overview/mail-health'
import { inbox, refreshInbox } from './inbox'
import {
	modeLabels,
	settingsError,
	availability,
	copyPreferences,
	readPreferences,
	type Preferences,
	type ReplyMode,
} from './preferences'

const props = defineProps<{ disabled: boolean }>()
const emit = defineEmits<{ loaded: [settings: Preferences | undefined] }>()
const user = useUserStore()
const current = shallowRef<Preferences>()
const modes = computed<ReplyMode[]>(() =>
	inbox.value?.ai_enabled ? ['manual', 'preset', 'ai'] : ['manual', 'preset']
)
const form = ref<Preferences>()
const review = shallowRef<Preferences>()
const preset = computed(() => form.value?.presets[form.value.selected])
const issue = computed(() =>
	form.value ? settingsError(form.value) || availability(form.value.mode, inbox.value) : ''
)
const loading = ref(false)
const saving = ref(false)
const saved = ref(false)
const error = ref('')
let controller: AbortController | undefined

function update(value?: Preferences) {
	current.value = value
	emit('loaded', value)
}
function reset() {
	controller?.abort()
	controller = undefined
	loading.value = saving.value = saved.value = false
	error.value = ''
	form.value = review.value = undefined
	update()
}
async function request(input: object) {
	controller?.abort()
	const task = new AbortController()
	controller = task
	const timer = window.setTimeout(() => task.abort(), 15000)
	try {
		const raw = await requestHealth('amanda_preferences', input, user.login.token, task.signal)
		task.signal.throwIfAborted()
		return readPreferences(raw)
	} finally {
		window.clearTimeout(timer)
	}
}
async function load(show = false) {
	if (!user.isLogin || !user.login.token || form.value || saving.value) return
	loading.value = true
	const result = request({ action: 'get' })
	const task = controller
	try {
		const data = await result
		if (controller !== task) return
		update(data)
		error.value = ''
		if (show) form.value = copyPreferences(data)
	} catch {
		if (controller !== task) return
		update()
		error.value = '无法读取回复设置，请重试。'
	} finally {
		if (controller === task) loading.value = false
	}
}
function open() {
	if (props.disabled || loading.value || saving.value) return
	saved.value = false
	return load(true)
}
function close() {
	if (saving.value) return
	form.value = review.value = undefined
	void load()
}
function add() {
	const p = form.value
	if (!p || review.value || p.presets.length >= 10) return
	p.presets.push({ name: '', body: '' })
	p.selected = p.presets.length - 1
}
function remove() {
	const p = form.value
	if (!p || review.value || !p.presets.length) return
	p.presets.splice(p.selected, 1)
	p.selected = Math.max(0, Math.min(p.selected, p.presets.length - 1))
}
async function submit() {
	if (
		!form.value ||
		!current.value ||
		saving.value ||
		props.disabled ||
		issue.value ||
		!user.isLogin ||
		!user.login.token
	)
		return
	const next = copyPreferences(form.value)
	if (
		next.mode !== 'manual' &&
		(!review.value || JSON.stringify(next) !== JSON.stringify(review.value))
	) {
		review.value = next
		return
	}
	saving.value = true
	error.value = ''
	const result = request({ action: 'save', ...next, confirmed: true })
	const task = controller
	try {
		const data = await result
		if (controller !== task) return
		if (
			data.version <= next.version ||
			JSON.stringify({ ...data, version: next.version }) !== JSON.stringify(next)
		)
			throw new Error()
		update(data)
		form.value = review.value = undefined
		saved.value = true
		void refreshInbox()
	} catch (cause) {
		if (controller !== task) return
		update()
		error.value =
			cause instanceof ReviewRefused && cause.message
				? cause.message
				: '保存结果未确认，请取消并重新打开设置核对，系统不会自动重试。'
		review.value = undefined
	} finally {
		if (controller === task) saving.value = false
	}
}
watch(
	() => [user.isLogin, user.login.token],
	() => {
		reset()
		void load()
	},
	{ immediate: true, flush: 'sync' }
)
watch(
	() => inbox.value?.ai_enabled,
	enabled => {
		if (!enabled && review.value?.mode === 'ai') review.value = undefined
	}
)
watch(
	() => inbox.value?.revision,
	(value, previous) => {
		if (value && previous && !loading.value) void load()
	}
)
onBeforeUnmount(reset)
</script>
<style scoped>
.mode-line,
.row,
fieldset {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 10px;
}
.mode-line {
	margin-top: 14px;
}
.settings-editor {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 12px;
	overflow-wrap: anywhere;
}
fieldset {
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	padding: 10px;
	min-width: 0;
}
fieldset label {
	cursor: pointer;
}
input[type='radio'] {
	accent-color: var(--color-primary-1);
}
.row {
	justify-content: space-between;
}
.row select {
	min-width: 0;
	flex: 1;
	padding: 7px;
	border: 1px solid var(--color-border-1);
	border-radius: 5px;
	background: var(--color-bg-1);
	color: inherit;
}
.actions {
	justify-content: flex-end;
}
.automatic,
[role='alert'] {
	color: #b33a15;
}
pre {
	white-space: pre-wrap;
	font: inherit;
	padding: 10px;
	border-radius: 6px;
	background: var(--color-bg-2);
}
</style>

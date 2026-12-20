<template>
	<section class="quick-groups" aria-label="常用客户分组">
		<div class="quick-head">
			<strong>常用分组</strong>
			<small v-if="!error && activeId !== undefined">
				{{ selectedCount ? '已选 ' + selectedCount + ' 人，点分组加入或移出' : '点击分组筛选会话' }}
			</small>
			<small v-else-if="!error">点击分组选择收件人</small>
			<button v-if="error" type="button" :disabled="busy" @click="refresh">重新读取</button>
			<button
				class="quick-adjust"
				type="button"
				:disabled="busy || disabled || !data"
				@click="adjust">
				调整常用
			</button>
		</div>
		<p v-if="error && !editing" role="alert">{{ error }}</p>
		<div v-if="data" class="quick-list">
			<button
				v-if="activeId !== undefined"
				type="button"
				:disabled="disabled || busy"
				:aria-pressed="activeId === 0"
				@click="emit('choose', 0)">
				全部
			</button>
			<button
				v-for="g in pins"
				:key="g.id"
				type="button"
				:disabled="disabled || busy"
				:aria-pressed="activeId === undefined ? undefined : g.id === activeId"
				:title="g.name + ' · ' + g.count + ' 人'"
				@click="emit('choose', g.id)">
				<span>{{ g.name }}</span
				><small>{{ g.count }}</small>
			</button>
			<button
				v-if="pins.length < maxPins"
				type="button"
				:disabled="disabled || busy"
				@click="adjust">
				＋ 添加常用
			</button>
		</div>
	</section>
	<n-modal
		:show="editing"
		preset="card"
		title="调整常用分组"
		:style="{ width: 'min(580px, calc(100vw - 24px))' }"
		:closable="!busy"
		:mask-closable="false"
		:close-on-esc="!busy"
		@update:show="
			value => {
				if (!value && !busy) editing = false
			}
		">
		<div class="quick-editor">
			<p>邮件回复和邮件营销共用这个顺序。移出常用栏仍会保留分组和成员。</p>
			<p v-if="error" role="alert">{{ error }}</p>
			<ol>
				<li
					v-for="(g, i) in draftGroups"
					:key="g.id"
					:draggable="!busy && !disabled"
					@dragstart="dragging = i"
					@dragend="dragging = -1"
					@dragover.prevent
					@drop.prevent="move(dragging, i)">
					<span
						>{{ i + 1 }}. <bdi>{{ g.name }}</bdi></span
					>
					<div class="tools">
						<button
							type="button"
							:aria-label="'上移 ' + g.name"
							:disabled="disabled || busy || !i"
							@click="move(i, i - 1)">
							↑
						</button>
						<button
							type="button"
							:aria-label="'下移 ' + g.name"
							:disabled="disabled || busy || i === draft.length - 1"
							@click="move(i, i + 1)">
							↓
						</button>
						<button type="button" :disabled="busy || disabled || dirty" @click="manage(g.id)">
							编辑
						</button>
						<button type="button" :disabled="busy || disabled" @click="draft.splice(i, 1)">
							移出
						</button>
					</div>
				</li>
			</ol>
			<select
				v-if="available.length && draft.length < maxPins"
				aria-label="添加到常用分组"
				:disabled="busy || disabled"
				:value="0"
				@change="append($event)">
				<option :value="0">＋ 选择已有分组</option>
				<option v-for="g in available" :key="g.id" :value="g.id">{{ g.name }}</option>
			</select>
			<p v-if="dirty">先保存顺序，再编辑名称或删除分组。</p>
			<p v-else>点「编辑」可改名或删除分组。最多显示 8 个常用分组。</p>
			<n-flex align="center">
				<n-button :disabled="disabled || busy || dirty" @click="manage()">管理全部分组</n-button>
				<n-button :disabled="busy" @click="editing = false">取消</n-button>
				<n-button v-if="error" :disabled="busy" @click="reloadGroups">重新读取</n-button>
				<n-button
					v-else
					type="primary"
					:loading="busy"
					:disabled="disabled || busy || !dirty"
					@click="save"
					>保存常用（{{ draft.length }}/8）</n-button
				>
			</n-flex>
		</div>
	</n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { maxPins, readShortcuts, type GroupInfo, type QuickGroupData } from './groups'

const props = defineProps<{ disabled: boolean; activeId?: number; selectedCount?: number }>()
const emit = defineEmits<{
	choose: [id: number]
	edit: [id: number]
	manage: []
	loaded: [groups: GroupInfo[]]
}>()
const user = useUserStore()
const data = shallowRef<QuickGroupData>()
const draft = ref<number[]>([])
const dragging = ref(-1)
const editing = ref(false)
const busy = ref(false)
const error = ref('')
const dirty = computed(() => draft.value.join(',') !== data.value?.pin_ids.join(','))
const byId = computed(() => new Map(data.value?.groups.map(g => [g.id, g])))
const ordered = (ids: number[]) => ids.map(id => byId.value.get(id)!).filter(Boolean)
const pins = computed(() => ordered(data.value?.pin_ids ?? []))
const draftGroups = computed(() => ordered(draft.value))
const available = computed(() => data.value?.groups.filter(g => !draft.value.includes(g.id)) ?? [])
let current: AbortController | undefined
function reset() {
	current?.abort()
	current = undefined
	data.value = undefined
	draft.value = []
	busy.value = editing.value = false
	error.value = ''
	dragging.value = -1
}
async function load(save?: { pin_ids: number[]; pin_version: number }) {
	const token = user.login.token
	if (!token || !user.isLogin) return
	current?.abort()
	const task = new AbortController()
	current = task
	busy.value = true
	error.value = ''
	const timer = window.setTimeout(() => task.abort(), 18000)
	try {
		const result = await requestHealth(
			'amanda_groups',
			save ? { action: 'set_pins', ...save, confirmed: true } : { action: 'shortcuts' },
			token,
			task.signal
		)
		task.signal.throwIfAborted()
		if (current !== task) return
		data.value = readShortcuts(result, save)
		if (save) editing.value = false
		emit('loaded', data.value.groups)
	} catch {
		if (current === task) {
			if (!save) data.value = undefined
			error.value = save
				? '分组顺序尚未确认，请重新查看。'
				: props.activeId !== undefined
					? '分组暂时没有打开，仍可查看会话。'
					: '分组暂时没有打开，仍可导入表格或输入邮箱。'
		}
	} finally {
		window.clearTimeout(timer)
		if (current === task) {
			current = undefined
			busy.value = false
		}
	}
}
function reloadGroups() {
	editing.value = false
	refresh()
}
function refresh() {
	if (!editing.value) return load()
}
function onFocus() {
	if (!busy.value && !props.disabled && !document.hidden) void refresh()
}
watch(
	() => [user.login.token, user.isLogin],
	() => {
		reset()
		void refresh()
	},
	{ immediate: true, flush: 'sync' }
)
onMounted(() => window.addEventListener('focus', onFocus))
onBeforeUnmount(() => {
	window.removeEventListener('focus', onFocus)
	reset()
})
function adjust() {
	if (!data.value || props.disabled || busy.value) return
	if (error.value) return refresh()
	draft.value = [...data.value.pin_ids]
	editing.value = true
}
function move(from: number, to: number) {
	if (
		busy.value ||
		props.disabled ||
		from < 0 ||
		to < 0 ||
		from >= draft.value.length ||
		to >= draft.value.length ||
		from === to
	)
		return
	const [id] = draft.value.splice(from, 1)
	draft.value.splice(to, 0, id)
	dragging.value = -1
}
function append(event: Event) {
	const field = event.target as HTMLSelectElement
	const id = Number(field.value)
	field.value = '0'
	if (
		!props.disabled &&
		!busy.value &&
		draft.value.length < maxPins &&
		available.value.some(g => g.id === id)
	)
		draft.value.push(id)
}
function save() {
	if (!data.value || props.disabled || !editing.value || busy.value || !dirty.value || error.value)
		return
	return load({ pin_ids: [...draft.value], pin_version: data.value.pin_version })
}
function manage(id?: number) {
	if (props.disabled || !editing.value || busy.value || dirty.value) return
	editing.value = false
	if (id) emit('edit', id)
	else emit('manage')
}
defineExpose({ refresh })
</script>

<style scoped>
.quick-groups {
	margin: 10px 0 16px;
	min-width: 0;
}
.quick-head,
.quick-list,
.tools {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 8px;
}
.quick-head {
	margin-bottom: 8px;
}
.quick-head small,
.quick-editor p {
	color: var(--color-text-2);
}
.quick-head button,
.tools button,
.quick-list button {
	font: inherit;
	cursor: pointer;
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	background: var(--color-bg-1);
	color: inherit;
	min-height: 34px;
	padding: 4px 10px;
}
.quick-head button {
	border: none;
	color: var(--color-primary-hover-1);
	padding: 0 4px;
	background: transparent;
}
.quick-adjust {
	margin-left: auto;
}
.quick-list button {
	display: flex;
	align-items: center;
	gap: 8px;
	max-width: 100%;
}
.quick-list span {
	white-space: nowrap;
	text-overflow: ellipsis;
	overflow: hidden;
}
.quick-list small {
	font-variant-numeric: tabular-nums;
	background: var(--color-bg-2);
	border-radius: 10px;
	min-width: 20px;
	padding: 0 5px;
}
.quick-list button[aria-pressed='true'],
.quick-list button:enabled:hover,
.tools button:enabled:hover {
	border-color: var(--color-primary-1);
	color: var(--color-primary-hover-1);
	background: var(--color-primary-2);
}
button:disabled {
	opacity: 0.55;
	cursor: default;
}
.quick-editor {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 12px;
	max-height: 70vh;
	overflow: auto;
}
.quick-editor ol {
	margin: 0;
	padding: 0;
	list-style: none;
}
.quick-editor li {
	display: flex;
	align-items: center;
	gap: 6px;
	padding: 6px 0;
	border-bottom: 1px solid var(--color-border-1);
}
.quick-editor li > span {
	flex: 1;
	min-width: 0;
	overflow-wrap: anywhere;
	cursor: grab;
}
.tools {
	gap: 4px;
}
.tools button {
	padding: 3px 8px;
	min-width: 32px;
}
.quick-editor select {
	width: 100%;
	min-height: 36px;
	color: inherit;
	background: var(--color-bg-1);
	border: 1px solid var(--color-border-1);
}
.quick-editor [role='alert'],
.quick-groups [role='alert'] {
	color: var(--color-text-2);
}
@media (max-width: 640px) {
	.quick-list {
		flex-wrap: nowrap;
		overflow-x: auto;
		padding-bottom: 4px;
	}
	.quick-list button {
		flex-shrink: 0;
		min-height: 40px;
	}
	.tools button {
		padding-inline: 6px;
	}
	.quick-editor li {
		flex-wrap: wrap;
	}
	.quick-editor li > span {
		min-width: 78px;
	}
}
</style>

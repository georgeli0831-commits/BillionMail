<template>
	<n-card title="跟进待办" size="small">
		<n-empty v-if="!rows.list.length" description="还没有人工跟进待办" />
		<n-list v-else bordered>
			<n-list-item v-for="task in rows.list" :key="task.id">
				<n-space
					><n-tag size="small">人工登记</n-tag
					><n-tag size="small" :type="task.status === 'done' ? 'success' : 'warning'">{{
						task.status === 'done' ? '已完成' : '待跟进'
					}}</n-tag></n-space
				>
				<p class="task-title">{{ task.title }}</p>
				<p>截止：{{ timeText(task.due_at) }} · v{{ task.version }}</p>
				<n-flex v-if="task.status === 'open'"
					><n-button size="small" :disabled="busy" @click="edit(task)">修改待办</n-button
					><n-button size="small" :disabled="busy" @click="complete(task)"
						>标记完成</n-button
					></n-flex
				>
			</n-list-item>
		</n-list>
		<page-nav :page="page" :total="rows.total" :busy="busy" @change="emit('page', $event)" />
		<n-divider />
		<n-form label-placement="top" @submit.prevent="save">
			<p>{{ form.id ? `修改待办 #${form.id}` : '新增人工待办' }}；保存待办不会联系客户。</p>
			<n-form-item label="跟进事项"
				><n-input
					v-model:value="form.title"
					type="textarea"
					:maxlength="300"
					:disabled="busy"
					aria-label="WhatsApp 跟进事项"
			/></n-form-item>
			<n-form-item label="截止时间（可空，按本机时区输入，保存为 UTC）"
				><n-date-picker
					v-model:value="due"
					type="datetime"
					clearable
					:disabled="busy"
					aria-label="WhatsApp 待办截止时间"
			/></n-form-item>
			<n-flex
				><n-button
					type="primary"
					attr-type="submit"
					:disabled="busy || !form.title.trim()"
					:loading="busy"
					>保存待办</n-button
				><n-button :disabled="busy" @click="reset">清空 / 新建</n-button></n-flex
			>
		</n-form>
	</n-card>
</template>
<script setup lang="ts">
import type { Page } from '@/types/sourcing'
import type { TaskInput, WhatsAppTask, WorkspaceWriter } from '@/types/whatsapp'
import { timeText } from '@/views/outreach/sourcing/state'
import { secondsFromMillis } from './state'
import PageNav from './PageNav.vue'
const props = defineProps<{
	rows: Page<WhatsAppTask>
	identityID: number
	page: number
	busy: boolean
	write: WorkspaceWriter
}>()
const emit = defineEmits<{ page: [number: number] }>()
const blank = (): TaskInput => ({ id: 0, version: 0, title: '', due_at: 0 })
const form = ref(blank()),
	due = ref<number | null>(null)
function reset() {
	form.value = blank()
	due.value = null
}
function edit(task: WhatsAppTask) {
	form.value = { id: task.id, version: task.version, title: task.title, due_at: task.due_at }
	due.value = task.due_at ? task.due_at * 1000 : null
}
watch(() => props.identityID, reset)
async function save() {
	if (props.busy || !form.value.title.trim()) return
	if (
		await props.write({
			action: 'task',
			task: { ...form.value, title: form.value.title.trim(), due_at: secondsFromMillis(due.value) },
		})
	)
		reset()
}
async function complete(task: WhatsAppTask) {
	if (
		!props.busy &&
		task.status === 'open' &&
		(await props.write({ action: 'complete', task_id: task.id, task_version: task.version }))
	) {
		if (form.value.id === task.id) reset()
	}
}
</script>
<style scoped>
.task-title {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
</style>

<template>
	<n-card title="人工沟通时间线" size="small">
		<n-alert type="info" class="mb-12px"
			>下面是人工登记的历史沟通或内部操作，不是从 WhatsApp
			同步收到的消息。“去信记录”也不会在此发送。</n-alert
		>
		<n-empty v-if="!rows.list.length" description="尚无人工记录" />
		<n-list v-else bordered>
			<n-list-item v-for="event in rows.list" :key="event.id">
				<n-space align="center"
					><strong>{{ eventLabels[event.kind] || event.kind }}</strong
					><n-tag size="small">{{
						event.source === 'manual' ? '人工登记' : '来源待核实'
					}}</n-tag></n-space
				>
				<p class="record-text">{{ event.text }}</p>
				<small
					>录入：{{ timeText(event.created_at) }} · {{ event.actor }} ·
					{{ directionLabel(event.direction) }} · 人工声明发生时间：{{
						timeText(event.occurred_at)
					}}</small
				>
			</n-list-item>
		</n-list>
		<page-nav :page="page" :total="rows.total" :busy="busy" @change="emit('page', $event)" />
		<n-divider />
		<n-form label-placement="top" @submit.prevent="save">
			<n-form-item label="人工记录类型"
				><n-select
					v-model:value="direction"
					:options="directions"
					:disabled="busy"
					aria-label="人工沟通方向"
			/></n-form-item>
			<n-form-item label="历史沟通内容 / 内部备注"
				><n-input
					v-model:value="text"
					type="textarea"
					:maxlength="4000"
					:autosize="{ minRows: 3 }"
					:disabled="busy"
					aria-label="人工沟通记录内容"
			/></n-form-item>
			<n-form-item label="人工声明发生时间（本机时区，保存为 UTC；未知可留空）"
				><n-date-picker
					v-model:value="occurred"
					type="datetime"
					clearable
					:disabled="busy"
					aria-label="人工沟通发生时间"
			/></n-form-item>
			<n-button type="primary" attr-type="submit" :disabled="busy || !text.trim()" :loading="busy"
				>登记人工记录</n-button
			>
		</n-form>
	</n-card>
</template>
<script setup lang="ts">
import type { Page } from '@/types/sourcing'
import type { NoteInput, WhatsAppEvent, WorkspaceWriter } from '@/types/whatsapp'
import { timeText } from '@/views/outreach/sourcing/state'
import { directions, eventLabels, secondsFromMillis } from './state'
import PageNav from './PageNav.vue'
const props = defineProps<{
	rows: Page<WhatsAppEvent>
	page: number
	busy: boolean
	identityID: number
	write: WorkspaceWriter
}>()
const emit = defineEmits<{ page: [number: number] }>()
const text = ref(''),
	direction = ref<NoteInput['direction']>('note'),
	occurred = ref<number | null>(null)
watch(
	() => props.identityID,
	() => {
		text.value = ''
		occurred.value = null
		direction.value = 'note'
	}
)
const directionLabel = (value: string) =>
	directions.find(item => item.value === value)?.label || '内部操作'
async function save() {
	if (!text.value.trim() || props.busy) return
	if (
		await props.write({
			action: 'note',
			note: {
				direction: direction.value,
				text: text.value,
				occurred_at: secondsFromMillis(occurred.value),
			},
		})
	)
		text.value = ''
}
</script>
<style scoped>
.record-text {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
small {
	overflow-wrap: anywhere;
}
</style>

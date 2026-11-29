<template>
	<n-card title="手工服务草稿（未发送）" size="small">
		<n-alert v-if="identity.consent_status === 'unknown'" type="info" class="mb-12px"
			>许可未知时仅准备针对已有咨询的服务回复草稿。本页不提供营销模板，人工记录也不代表官方回复窗口已开启。</n-alert
		>
		<n-alert v-if="!identity.draft_allowed" type="warning" class="mb-12px"
			>{{ draftBlockReason(identity.draft_block_reason) }} 历史记录和待办仍可查看。</n-alert
		>
		<n-empty v-if="!rows.list.length" description="还没有手工草稿" />
		<n-list v-else bordered>
			<n-list-item v-for="draft in rows.list" :key="draft.id">
				<n-flex justify="space-between" align="center"
					><n-space
						><n-tag size="small">人工服务草稿 · 未发送</n-tag
						><span
							>#{{ draft.id }} · v{{ draft.version }} · {{ draft.language || '语言未标记' }}</span
						></n-space
					><n-button size="small" :disabled="busy || !identity.draft_allowed" @click="edit(draft)"
						>编辑草稿</n-button
					></n-flex
				>
				<p class="draft-text">
					{{ draft.kind === 'text' ? draft.text : draft.caption || '图片说明未填写' }}
				</p>
				<a
					v-if="draft.kind === 'image_caption' && referenceURL(draft.image_url)"
					:href="referenceURL(draft.image_url)"
					target="_blank"
					rel="noopener noreferrer"
					class="break-all"
					>查看图片来源链接（未自动加载）</a
				>
				<p class="text-secondary">更新于 {{ timeText(draft.updated_at) }}</p>
			</n-list-item>
		</n-list>
		<page-nav :page="page" :total="rows.total" :busy="busy" @change="emit('page', $event)" />
		<n-divider />
		<n-form label-placement="top" @submit.prevent="save">
			<p>
				{{
					form.id ? `编辑服务草稿 #${form.id} · v${form.version}` : '新增手工服务草稿'
				}}；本页没有发送或 AI 自动生成操作。
			</p>
			<n-form-item label="草稿类型"
				><n-radio-group v-model:value="form.kind" :disabled="busy || !identity.draft_allowed"
					><n-space
						><n-radio value="text">文本</n-radio
						><n-radio value="image_caption">图片与说明</n-radio></n-space
					></n-radio-group
				></n-form-item
			>
			<n-form-item v-if="form.kind === 'text'" label="文本内容"
				><n-input
					v-model:value="form.text"
					type="textarea"
					:maxlength="4000"
					:autosize="{ minRows: 4 }"
					:disabled="busy || !identity.draft_allowed"
					aria-label="WhatsApp 手工草稿文本"
			/></n-form-item>
			<template v-else
				><n-form-item label="图片来源 HTTPS 地址（仅保存引用）"
					><n-input
						v-model:value="form.image_url"
						:maxlength="2048"
						:disabled="busy || !identity.draft_allowed"
						aria-label="WhatsApp 图片来源引用" /></n-form-item
				><n-form-item label="图片说明"
					><n-input
						v-model:value="form.caption"
						type="textarea"
						:maxlength="1000"
						:disabled="busy || !identity.draft_allowed"
						aria-label="WhatsApp 图片说明草稿" /></n-form-item
			></template>
			<n-form-item label="语言标记（可空，例如 en、es、fr）"
				><n-input
					v-model:value="form.language"
					:maxlength="16"
					:disabled="busy || !identity.draft_allowed"
					aria-label="WhatsApp 草稿语言"
			/></n-form-item>
			<n-flex
				><n-button type="primary" attr-type="submit" :disabled="!canSave" :loading="busy"
					>保存草稿</n-button
				><n-button :disabled="busy" @click="reset">清空 / 新建</n-button></n-flex
			>
		</n-form>
	</n-card>
</template>
<script setup lang="ts">
import type { Page } from '@/types/sourcing'
import type { DraftInput, WhatsAppDraft, WhatsAppIdentity, WorkspaceWriter } from '@/types/whatsapp'
import { timeText } from '@/views/outreach/sourcing/state'
import { draftBlockReason, referenceURL } from './state'
import PageNav from './PageNav.vue'
const props = defineProps<{
	rows: Page<WhatsAppDraft>
	identity: WhatsAppIdentity
	page: number
	busy: boolean
	write: WorkspaceWriter
}>()
const emit = defineEmits<{ page: [number: number] }>()
const blank = (): DraftInput => ({
	id: 0,
	version: 0,
	purpose: 'service',
	kind: 'text',
	text: '',
	caption: '',
	image_url: '',
	language: '',
})
const form = ref(blank())
const canSave = computed(
	() =>
		!props.busy &&
		props.identity.draft_allowed &&
		(form.value.kind === 'text' ? !!form.value.text.trim() : !!referenceURL(form.value.image_url))
)
function reset() {
	form.value = blank()
}
function edit(draft: WhatsAppDraft) {
	form.value = {
		id: draft.id,
		version: draft.version,
		purpose: 'service',
		kind: draft.kind,
		text: draft.text,
		caption: draft.caption,
		image_url: draft.image_url,
		language: draft.language,
	}
}
watch(() => props.identity.id, reset)
async function save() {
	if (!canSave.value) return
	const draft = { ...form.value }
	if (draft.kind === 'text') {
		draft.caption = ''
		draft.image_url = ''
	} else draft.text = ''
	if (await props.write({ action: 'draft', draft })) reset()
}
</script>
<style scoped>
.draft-text {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
</style>

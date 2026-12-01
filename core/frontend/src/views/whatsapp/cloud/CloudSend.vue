<template>
	<n-card title="通过官方接口发送（人工确认）" size="small">
		<n-alert type="info" class="mb-12px"
			>只能把下方已保存的文字草稿发给本身份记录的号码；对方须在最近 24 小时内通过官方接口发来过消息，且未拒绝联系、未被拉黑、公司未排除或禁发。每次点击只发一次，不会自动重试。模板消息和图片发送暂未开放。</n-alert
		>
		<n-empty v-if="!textDrafts.length" description="没有可发送的文字草稿" />
		<n-list v-else bordered>
			<n-list-item v-for="draft in textDrafts" :key="draft.id">
				<n-flex justify="space-between" align="center"
					><span>草稿 #{{ draft.id }} · {{ draft.language || '语言未标记' }}</span
					><n-button
						size="small"
						type="primary"
						:disabled="busy || sending !== 0 || !identity.draft_allowed || !identity.phone"
						:loading="sending === draft.id"
						@click="ask(draft)"
						>发送</n-button
					></n-flex
				>
				<p class="whitespace-pre-wrap break-words">{{ draft.text }}</p>
			</n-list-item>
		</n-list>
		<n-divider />
		<p class="mb-8px">发送记录</p>
		<n-empty v-if="!sent.length" description="还没有官方发送记录" />
		<n-list v-else bordered>
			<n-list-item v-for="row in sent" :key="row.id">
				<n-space align="center"
					><n-tag size="small" :type="row.status === 'failed' ? 'error' : 'default'">{{
						statusText[row.status] || row.status
					}}</n-tag
					><span v-if="row.error_code">错误码 {{ row.error_code }}</span
					><span class="text-secondary">{{ new Date(row.created_at * 1000).toLocaleString() }}</span></n-space
				>
				<p class="whitespace-pre-wrap break-words">{{ row.text }}</p>
			</n-list-item>
		</n-list>
		<n-modal
			v-model:show="confirmVisible"
			preset="dialog"
			title="确认通过 WhatsApp 官方接口发送？"
			positive-text="确认发送"
			negative-text="取消"
			@positive-click="send">
			<p>发送给 {{ identity.phone }}：</p>
			<p class="whitespace-pre-wrap break-words">{{ pending?.text }}</p>
		</n-modal>
	</n-card>
</template>

<script setup lang="ts">
// Okwhip modification, 2026-12-01: the single explicit manual send path.
import type { WhatsAppDraft, WhatsAppIdentity } from '@/types/whatsapp'
import { getCloudSent, sendCloudDraft, type CloudOutbound } from '@/api/modules/whatsapp-cloud'
import { newIdempotencyKey, statusText } from './form'

const props = defineProps<{ identity: WhatsAppIdentity; drafts: WhatsAppDraft[]; busy: boolean }>()
const sent = ref<CloudOutbound[]>([]),
	sending = ref(0),
	confirmVisible = ref(false),
	pending = shallowRef<WhatsAppDraft | null>(null),
	key = ref('')

const textDrafts = computed(() => props.drafts.filter(draft => draft.kind === 'text' && draft.text))

function ask(draft: WhatsAppDraft) {
	pending.value = draft
	key.value = newIdempotencyKey()
	confirmVisible.value = true
}

async function loadSent() {
	try {
		const list = await getCloudSent(props.identity.id)
		sent.value = Array.isArray(list) ? list : []
	} catch {
		sent.value = []
	}
}

async function send() {
	const draft = pending.value
	if (!draft) return
	sending.value = draft.id
	try {
		await sendCloudDraft(props.identity.id, draft.id, key.value)
	} catch {
		// The request layer shows the server's reason (window closed, blocked…).
	} finally {
		sending.value = 0
		await loadSent()
	}
}

watch(() => props.identity.id, loadSent, { immediate: true })
</script>

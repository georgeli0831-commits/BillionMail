<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="t('outreach.mcp.revoke')"
		style="width: 520px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving"
		:close-on-esc="!saving">
		<n-alert type="warning" class="mb-16px">{{ t('outreach.mcp.revokeWarning') }}</n-alert>
		<p v-if="entry" class="break-all">{{ entry.client_id }} · #{{ entry.id }}</p>
		<n-checkbox v-model:checked="confirmed" :disabled="saving" class="mb-20px">
			{{ t('outreach.mcp.revokeConsent') }}
		</n-checkbox>
		<n-alert v-if="failed" type="error" class="mb-16px" role="alert">{{
			t('outreach.mcp.writeFailed')
		}}</n-alert>
		<n-flex justify="end">
			<n-button :disabled="saving" @click="show = false">{{ t('common.actions.cancel') }}</n-button>
			<n-button type="error" :disabled="!confirmed || !canWrite" :loading="saving" @click="revoke">
				{{ t(failed ? 'outreach.mcp.retryRevoke' : 'outreach.mcp.confirmRevoke') }}
			</n-button>
		</n-flex>
	</n-modal>
</template>

<script lang="ts" setup>
import { revokeMcpToken } from '@/api/modules/outreach/mcp'
import { writeIntent, type WriteIntent } from '../suppressions/state'
import { validRevocation, type TokenMetadata } from './state'
const { entry, canWrite } = defineProps<{ entry: TokenMetadata | null; canWrite: boolean }>()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const confirmed = ref(false)
const saving = ref(false)
const failed = ref(false)
let intent: WriteIntent | null = null
watch(show, open => {
	if (open) {
		confirmed.value = false
		failed.value = false
		intent = null
	}
})
async function revoke() {
	if (!entry || entry.revoked_at || !confirmed.value || !canWrite || saving.value) return
	const input = { id: entry.id, confirm: true as const }
	intent = writeIntent(intent, input)
	saving.value = true
	failed.value = false
	try {
		const data = await revokeMcpToken({ ...input, idempotency_key: intent.idempotency_key })
		if (!validRevocation(data, input.id)) throw new Error('Invalid revocation')
		show.value = false
		emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

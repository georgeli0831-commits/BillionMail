<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="t('outreach.suppressions.removeTitle')"
		style="width: 520px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving"
		:close-on-esc="!saving">
		<n-alert type="warning" class="mb-16px">{{ t('outreach.suppressions.removeWarning') }}</n-alert>
		<n-descriptions v-if="entry" :column="1" bordered label-placement="top" class="mb-16px">
			<n-descriptions-item :label="t('outreach.suppressions.value')">
				<span class="break-all">{{ entry.value }}</span>
			</n-descriptions-item>
			<n-descriptions-item :label="t('outreach.suppressions.reason')">{{
				entry.reason
			}}</n-descriptions-item>
			<n-descriptions-item :label="t('outreach.suppressions.source')">{{
				entry.source
			}}</n-descriptions-item>
		</n-descriptions>
		<n-checkbox v-model:checked="confirmed" :disabled="saving" class="mb-20px">
			{{ t('outreach.suppressions.removeConsent') }}
		</n-checkbox>
		<n-alert v-if="failed" type="error" class="mb-16px" role="alert">
			{{ t('outreach.suppressions.writeFailed') }}
		</n-alert>
		<n-flex justify="end">
			<n-button :disabled="saving" @click="show = false">{{ t('common.actions.cancel') }}</n-button>
			<n-button type="error" :disabled="!confirmed" :loading="saving" @click="remove">
				{{
					t(failed ? 'outreach.suppressions.retryRemove' : 'outreach.suppressions.confirmRemove')
				}}
			</n-button>
		</n-flex>
	</n-modal>
</template>

<script lang="ts" setup>
import { removeSuppression } from '@/api/modules/outreach/suppressions'
import { writeIntent, type SuppressionEntry, type WriteIntent } from './state'

const { t } = useI18n()
const show = defineModel<boolean>('show', { default: false })
const { entry } = defineProps<{ entry: SuppressionEntry | null }>()
const emit = defineEmits<{ removed: [] }>()
const confirmed = ref(false)
const saving = ref(false)
const failed = ref(false)
let intent: WriteIntent | null = null

watch(show, open => {
	if (!open) return
	confirmed.value = false
	failed.value = false
	intent = null
})

async function remove() {
	if (!entry || !confirmed.value || saving.value) return
	const input = { id: entry.id, confirm: true as const }
	intent = writeIntent(intent, input)
	saving.value = true
	failed.value = false
	try {
		await removeSuppression({ ...input, idempotency_key: intent.idempotency_key })
		show.value = false
		emit('removed')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

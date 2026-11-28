<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="t('outreach.suppressions.add')"
		style="width: 520px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving"
		:close-on-esc="!saving">
		<n-alert v-if="failed" type="error" class="mb-16px" role="alert">
			{{ t('outreach.suppressions.writeFailed') }}
		</n-alert>
		<n-form label-placement="top" @submit.prevent="save">
			<n-form-item :label="t('outreach.suppressions.kind')">
				<n-select v-model:value="form.kind" :options="kindOptions" :disabled="saving" />
			</n-form-item>
			<n-form-item
				:label="t('outreach.suppressions.value')"
				:feedback="valueError"
				:validation-status="valueError ? 'error' : undefined">
				<n-input
					v-model:value="form.value"
					:disabled="saving"
					:maxlength="320"
					:placeholder="form.kind === 'email' ? 'contact@example.com' : 'example.com'" />
			</n-form-item>
			<n-form-item
				:label="t('outreach.suppressions.reason')"
				:feedback="reasonError"
				:validation-status="reasonError ? 'error' : undefined">
				<n-input
					v-model:value="form.reason"
					type="textarea"
					:disabled="saving"
					:maxlength="500"
					:placeholder="t('outreach.suppressions.reasonPlaceholder')" />
			</n-form-item>
			<p class="mt-0 mb-20px text-secondary">{{ t('outreach.suppressions.firstRecord') }}</p>
			<n-flex justify="end">
				<n-button :disabled="saving" @click="show = false">{{
					t('common.actions.cancel')
				}}</n-button>
				<n-button type="primary" attr-type="submit" :loading="saving">
					{{ t(failed ? 'outreach.suppressions.retryAdd' : 'outreach.suppressions.add') }}
				</n-button>
			</n-flex>
		</n-form>
	</n-modal>
</template>

<script lang="ts" setup>
import { addSuppression } from '@/api/modules/outreach/suppressions'
import { writeIntent, type SuppressionInput, type WriteIntent } from './state'

const { t } = useI18n()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ saved: [] }>()
const form = reactive<SuppressionInput>({
	kind: 'email',
	value: '',
	reason: '',
	source: 'admin_ui',
})
const saving = ref(false)
const failed = ref(false)
const submitted = ref(false)
let intent: WriteIntent | null = null

const kindOptions = computed(() => [
	{ label: t('outreach.suppressions.email'), value: 'email' },
	{ label: t('outreach.suppressions.domain'), value: 'domain' },
])
const byteLength = (text: string) => new TextEncoder().encode(text).length
const valueError = computed(() => {
	if (!submitted.value) return ''
	const value = form.value.trim()
	const valid = form.kind === 'email' ? /^[^\s@]+@[^\s@]+$/.test(value) : !/[\s/@:]/.test(value)
	return value && valid && byteLength(value) <= 320 ? '' : t('outreach.suppressions.invalidValue')
})
const reasonError = computed(() =>
	submitted.value && (!form.reason.trim() || byteLength(form.reason.trim()) > 500)
		? t('outreach.suppressions.invalidReason')
		: ''
)

watch(show, open => {
	if (!open) return
	Object.assign(form, { kind: 'email', value: '', reason: '', source: 'admin_ui' })
	failed.value = false
	submitted.value = false
	intent = null
})

async function save() {
	if (saving.value) return
	submitted.value = true
	if (valueError.value || reasonError.value) return
	const input = { ...form, value: form.value.trim(), reason: form.reason.trim() }
	intent = writeIntent(intent, input)
	saving.value = true
	failed.value = false
	try {
		await addSuppression({ ...input, idempotency_key: intent.idempotency_key })
		show.value = false
		emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

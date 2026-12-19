<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="t('outreach.mcp.issue')"
		style="width: 600px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving"
		:close-on-esc="!saving">
		<template v-if="secret.outcome !== 'idle'">
			<n-alert :type="secret.outcome === 'shown' ? 'warning' : 'error'" class="mb-16px">
				{{ t(secret.outcome === 'shown' ? 'outreach.mcp.onceOnly' : 'outreach.mcp.unrecoverable') }}
			</n-alert>
			<template v-if="secret.outcome === 'shown'">
				<n-form-item :label="t('outreach.mcp.token')">
					<n-input
						:value="secret.token"
						type="textarea"
						readonly
						:autosize="{ minRows: 3 }"
						:input-props="{ autocomplete: 'off', spellcheck: false }" />
				</n-form-item>
				<p>{{ t('outreach.mcp.manualEntry') }}</p>
			</template>
			<n-flex justify="end"
				><n-button @click="show = false">{{ t('outreach.mcp.closeClear') }}</n-button></n-flex
			>
		</template>
		<n-form v-else label-placement="top" @submit.prevent="save">
			<n-alert type="warning" class="mb-16px">{{ t('outreach.mcp.issueWarning') }}</n-alert>
			<n-form-item :label="t('outreach.mcp.client')">
				<n-select v-model:value="form.client_id" :options="clientOptions" :disabled="saving" />
			</n-form-item>
			<n-alert v-if="searchClient(form.client_id)" type="info" class="mb-16px">
				{{ t('outreach.mcp.searchPresetHelp') }}
			</n-alert>
			<n-alert v-if="remotePreset" type="info" class="mb-16px">
				{{
					t(
						draftClient(form.client_id)
							? 'outreach.mcp.draftPresetHelp'
							: auditClient(form.client_id)
								? 'outreach.mcp.auditPresetHelp'
								: acquireClient(form.client_id)
									? 'outreach.mcp.acquirePresetHelp'
									: importClient(form.client_id)
										? 'outreach.mcp.importPresetHelp'
										: 'outreach.mcp.remotePresetHelp'
					)
				}}
			</n-alert>
			<n-alert v-if="blocked" type="warning" class="mb-16px">{{
				t('outreach.mcp.revokeFirst')
			}}</n-alert>
			<n-form-item :label="t('outreach.mcp.scopesLabel')">
				<n-checkbox-group v-model:value="form.scopes" :disabled="saving">
					<n-space vertical>
						<n-checkbox
							v-for="scope in selectableScopes"
							:key="scope"
							:value="scope"
							:disabled="scopeLocked(scope)"
							class="break-all"
							:label="`${t(`outreach.mcp.scopes.${scope}`)} (${scope})`" />
					</n-space>
				</n-checkbox-group>
			</n-form-item>
			<n-form-item
				:label="
					t(
						remotePreset && !oneDayClient(form.client_id)
							? 'outreach.mcp.remoteValidDays'
							: 'outreach.mcp.validDays'
					)
				">
				<n-input-number
					v-model:value="form.valid_days"
					:min="
						oneDayClient(form.client_id) ? DRAFT_VALID_DAYS : remotePreset ? REMOTE_VALID_DAYS : 1
					"
					:max="
						oneDayClient(form.client_id) ? DRAFT_VALID_DAYS : remotePreset ? REMOTE_VALID_DAYS : 90
					"
					:precision="0"
					:disabled="saving || remotePreset" />
			</n-form-item>
			<n-checkbox v-model:checked="confirmed" :disabled="saving" class="mb-20px">
				{{ t('outreach.mcp.issueConsent') }}
			</n-checkbox>
			<n-alert v-if="failed" type="error" class="mb-16px" role="alert">
				{{ t('outreach.mcp.writeFailed') }}
			</n-alert>
			<n-flex justify="end">
				<n-button :disabled="saving" @click="show = false">{{
					t('common.actions.cancel')
				}}</n-button>
				<n-button type="primary" attr-type="submit" :disabled="!canSubmit" :loading="saving">
					{{ t(failed ? 'outreach.mcp.retryIssue' : 'outreach.mcp.confirmIssue') }}
				</n-button>
			</n-flex>
		</n-form>
	</n-modal>
</template>

<script lang="ts" setup>
import { onBeforeRouteLeave } from 'vue-router'
import { issueMcpToken } from '@/api/modules/outreach/mcp'
import { writeIntent, type WriteIntent } from '../suppressions/state'
import {
	OneTimeIssue,
	type RemoteProfile,
	isRemoteProfile,
	draftClient,
	auditClient,
	acquireClient,
	importClient,
	AUDIT_READ_SCOPES,
	DRAFT_VALID_DAYS,
	REMOTE_VALID_DAYS,
	MAIL_HEALTH_SCOPE,
	clientIdsForProfile,
	remoteClient,
	searchClient,
	scopesForClient,
	clientNeedsRevocation,
	validIssueInput,
	type ClientId,
	type IssueInput,
	type McpScope,
	type TokenMetadata,
} from './state'
const props = defineProps<{
	canWrite: boolean
	clients: TokenMetadata[]
	availableScopes: McpScope[]
	profile?: RemoteProfile
}>()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const secret = reactive(new OneTimeIssue())
const remotePreset = computed(() => isRemoteProfile(props.profile))
const remoteDefaults = (client: string) =>
	scopesForClient(client, props.availableScopes).filter(scope => scope !== MAIL_HEALTH_SCOPE)
const preset = () => ({
	client_id: (remotePreset.value ? 'codex-remote' : 'codex-desktop') as ClientId,
	scopes: remotePreset.value ? remoteDefaults('codex-remote') : [],
	valid_days: remotePreset.value ? REMOTE_VALID_DAYS : 30,
})
const form = reactive<{ client_id: ClientId; scopes: McpScope[]; valid_days: number | null }>({
	...preset(),
})
const confirmed = ref(false)
const saving = ref(false)
const failed = ref(false)
let intent: WriteIntent | null = null
const blocked = computed(() => clientNeedsRevocation(props.clients, form.client_id))
const selectableScopes = computed(() => scopesForClient(form.client_id, props.availableScopes))
const scopeLocked = (scope: McpScope) =>
	remotePreset.value &&
	!auditClient(form.client_id) &&
	!(remoteClient(form.client_id) && scope === MAIL_HEALTH_SCOPE)
const clientOptions = computed(() =>
	clientIdsForProfile(props.profile).map(client => ({
		value: client,
		label: t(`outreach.mcp.clients.${client}`),
	}))
)
// Draft, customer audit and acquisition clients are all fixed to one day
// (DRAFT_VALID_DAYS === AUDIT_VALID_DAYS === ACQUIRE_VALID_DAYS === IMPORT_VALID_DAYS).
const oneDayClient = (client: string) =>
	draftClient(client) || auditClient(client) || acquireClient(client) || importClient(client)
watch(
	() => form.client_id,
	client => {
		// Audit execution scopes are explicit choices: only reads are preselected.
		form.scopes = auditClient(client)
			? scopesForClient(client, props.availableScopes).filter(scope =>
					(AUDIT_READ_SCOPES as readonly string[]).includes(scope)
				)
			: remoteClient(client)
				? remoteDefaults(client)
				: searchClient(client) || oneDayClient(client)
					? scopesForClient(client, props.availableScopes)
					: []
		if (remoteClient(client)) form.valid_days = REMOTE_VALID_DAYS
		if (oneDayClient(client)) form.valid_days = DRAFT_VALID_DAYS
		confirmed.value = false
		failed.value = false
		intent = null
	},
	{ flush: 'sync' }
)
watch(
	() => form.scopes.includes(MAIL_HEALTH_SCOPE),
	() => {
		confirmed.value = false
		failed.value = false
		intent = null
	},
	{ flush: 'sync' }
)
const input = computed<IssueInput>(() => ({
	client_id: form.client_id,
	scopes: [...form.scopes].sort(),
	valid_days: form.valid_days ?? 0,
	confirm: true,
}))
const canSubmit = computed(
	() =>
		props.canWrite &&
		!saving.value &&
		confirmed.value &&
		!blocked.value &&
		validIssueInput(input.value, props.availableScopes, props.profile)
)
watch(
	show,
	open => {
		secret.clear()
		if (!open) return
		Object.assign(form, preset())
		confirmed.value = false
		failed.value = false
		intent = null
	},
	{ flush: 'sync' }
)
onBeforeRouteLeave(() => {
	secret.clear()
})
onBeforeUnmount(() => {
	secret.clear()
})
async function save() {
	if (!canSubmit.value) return
	const payload = input.value
	intent = writeIntent(intent, payload)
	const revision = secret.begin()
	saving.value = true
	failed.value = false
	try {
		const data = await issueMcpToken({ ...payload, idempotency_key: intent.idempotency_key })
		if (secret.accept(revision, data)) emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

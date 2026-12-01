<template>
	<n-spin :show="capability.state === 'loading'">
		<n-alert v-if="!enabled" type="info" class="mb-16px">
			{{
				t(
					capability.state === 'unavailable' || suppression.state === 'unavailable'
						? 'outreach.mcp.capabilityFailed'
						: 'outreach.mcp.disabled'
				)
			}}
			<template #action
				><n-button :loading="checking" @click="refreshCapability">
					{{ t('common.actions.refresh') }}
				</n-button></template
			>
		</n-alert>
		<template v-else>
			<n-alert type="info" class="mb-16px">
				<p class="m-0">{{ t('outreach.mcp.help') }}</p>
				<p class="mt-8px mb-0">
					{{
						t(
							profileHasAudit(data?.profile)
								? 'outreach.mcp.auditManagementHelp'
								: profileHasDrafts(data?.profile)
									? 'outreach.mcp.draftManagementHelp'
								: remotePreset
									? 'outreach.mcp.remotePresetHelp'
									: 'outreach.mcp.limitations'
						)
					}}
				</p>
				<p v-if="profileHasAcquisition(data?.profile)" class="mt-8px mb-0">
					{{ t('outreach.mcp.acquisitionManagementHelp') }}
				</p>
				<p v-if="profileHasImport(data?.profile)" class="mt-8px mb-0">
					{{ t('outreach.mcp.importManagementHelp') }}
				</p>
				<p class="mt-8px mb-0">{{ t('outreach.mcp.historyOnly') }}</p>
			</n-alert>
			<n-alert v-if="error" type="error" class="mb-16px" role="alert">
				{{ t(error === 'forbidden' ? 'outreach.mcp.forbidden' : 'outreach.mcp.loadFailed') }}
			</n-alert>
			<bt-table-layout>
				<template #toolsLeft>
					<n-button type="primary" :disabled="!canWrite" @click="issueOpen = true">
						{{ t('outreach.mcp.issue') }}
					</n-button>
					<n-button :loading="loading" @click="loadList">{{
						t('common.actions.refresh')
					}}</n-button>
				</template>
				<template #table>
					<n-data-table
						:loading="loading"
						:columns="columns"
						:data="clients"
						:row-key="row => row.id"
						:scroll-x="1180">
						<template #empty>{{
							t(
								error
									? 'outreach.mcp.dataUnknown'
									: loading
										? 'outreach.mcp.loading'
										: 'outreach.mcp.empty'
							)
						}}</template>
					</n-data-table>
				</template>
			</bt-table-layout>
			<p v-if="data && !remotePreset" class="mt-16px text-secondary break-all">
				{{ t('outreach.mcp.agentAddress') }}：{{ data.agent_address }} ·
				{{ t('outreach.mcp.configurationUnknown') }}
			</p>
			<issue-token
				v-model:show="issueOpen"
				:can-write="canWrite"
				:clients="clients"
				:available-scopes="data?.available_scopes || []"
				:profile="data?.profile"
				@saved="loadList" />
			<revoke-token
				v-model:show="revokeOpen"
				:can-write="canWrite"
				:entry="selected"
				@saved="loadList" />
		</template>
	</n-spin>
</template>

<script lang="ts" setup>
import { h } from 'vue'
import { NButton, NTag, type DataTableColumns } from 'naive-ui'
import { getVersionInfo } from '@/api/modules/settings'
import { listMcpClients } from '@/api/modules/outreach/mcp'
import useMcpStore from '@/store/modules/mcp'
import useSuppressionStore from '@/store/modules/suppression'
import { formatTime } from '@/utils'
import {
	managementError,
	tokenStatus,
	validClientList,
	MCP_CLIENT_IDS,
	isRemoteProfile,
	profileHasAcquisition,
	profileHasImport,
	profileHasAudit,
	profileHasDrafts,
	legacySearchCollision,
	type ClientList,
	type TokenMetadata,
} from './state'
import IssueToken from './IssueToken.vue'
import RevokeToken from './RevokeToken.vue'
const { t } = useI18n()
const capability = useMcpStore()
const suppression = useSuppressionStore()
const enabled = computed(() => capability.enabled && suppression.enabled)
const data = ref<ClientList | null>(null)
const remotePreset = computed(() => isRemoteProfile(data.value?.profile))
const clients = computed(() => data.value?.clients || [])
const loading = ref(false)
const checking = ref(false)
const error = ref<'' | 'forbidden' | 'unavailable'>('')
const issueOpen = ref(false)
const revokeOpen = ref(false)
const selected = ref<TokenMetadata | null>(null)
const canWrite = computed(
	() => enabled.value && data.value !== null && !error.value && !loading.value
)
const now = ref(Math.floor(Date.now() / 1000))
const timer = setInterval(() => {
	now.value = Math.floor(Date.now() / 1000)
}, 30000)
let sequence = 0
const columns = computed<DataTableColumns<TokenMetadata>>(() => [
	{
		key: 'client_id',
		title: t('outreach.mcp.client'),
		width: 180,
		render: row =>
			h('div', [
				h(
					'div',
					legacySearchCollision(row)
						? t('outreach.mcp.legacySearchCollision')
						: (MCP_CLIENT_IDS as readonly string[]).includes(row.client_id)
							? t(`outreach.mcp.clients.${row.client_id}`)
							: row.client_id
				),
				h('div', { class: 'text-secondary' }, `${row.client_id} · #${row.id}`),
			]),
	},
	{
		key: 'status',
		title: t('outreach.mcp.status'),
		width: 100,
		render: row => {
			const status = tokenStatus(row, now.value)
			return h(
				NTag,
				{ type: status === 'valid' ? 'success' : 'default', size: 'small', bordered: false },
				() => t(`outreach.mcp.${status}`)
			)
		},
	},
	{
		key: 'scopes',
		title: t('outreach.mcp.scopesLabel'),
		minWidth: 240,
		render: row =>
			row.scopes.map(scope => h('div', { key: scope }, t(`outreach.mcp.scopes.${scope}`))),
	},
	{
		key: 'created_at',
		title: t('outreach.mcp.createdAt'),
		width: 170,
		render: row => formatTime(row.created_at),
	},
	{
		key: 'expires_at',
		title: t('outreach.mcp.expiresAt'),
		width: 170,
		render: row => formatTime(row.expires_at),
	},
	{
		key: 'last_used_at',
		title: t('outreach.mcp.lastUsedAt'),
		width: 180,
		render: row => (row.last_used_at ? formatTime(row.last_used_at) : t('outreach.mcp.neverUsed')),
	},
	{
		key: 'actions',
		title: t('common.columns.actions'),
		width: 100,
		fixed: 'right',
		align: 'right',
		render: row =>
			row.revoked_at
				? '—'
				: h(
						NButton,
						{
							text: true,
							type: 'error',
							disabled: !canWrite.value,
							onClick: () => {
								selected.value = row
								revokeOpen.value = true
							},
						},
						() => t('outreach.mcp.revoke')
					),
	},
])
async function loadList() {
	if (!enabled.value) return
	const current = ++sequence
	loading.value = true
	error.value = ''
	data.value = null
	try {
		const result = await listMcpClients()
		if (current !== sequence || !enabled.value) return
		if (!validClientList(result)) throw new Error('Invalid client metadata')
		data.value = result
	} catch (failure) {
		if (current === sequence) error.value = managementError(failure)
	} finally {
		if (current === sequence) loading.value = false
	}
}
async function refreshCapability() {
	checking.value = true
	try {
		const version = await getVersionInfo()
		capability.setVersion(version)
		suppression.setVersion(version)
	} catch {
		capability.unavailable()
		suppression.unavailable()
	} finally {
		checking.value = false
	}
}
watch(
	enabled,
	value => {
		if (value) loadList()
		else {
			sequence++
			data.value = null
			loading.value = false
			issueOpen.value = false
			revokeOpen.value = false
		}
	},
	{ immediate: true }
)
onBeforeUnmount(() => {
	sequence++
	clearInterval(timer)
})
</script>

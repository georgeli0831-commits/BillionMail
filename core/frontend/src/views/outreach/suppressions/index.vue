<template>
	<n-spin :show="capability.state === 'loading'">
		<n-alert v-if="!capability.enabled" type="info" class="mb-16px">
			{{
				t(
					capability.state === 'unavailable'
						? 'outreach.suppressions.capabilityFailed'
						: 'outreach.suppressions.disabled'
				)
			}}
			<template #action>
				<n-button :loading="checking" @click="refreshCapability">{{
					t('common.actions.refresh')
				}}</n-button>
			</template>
		</n-alert>
		<template v-else>
			<n-alert type="info" class="mb-16px">
				<p class="m-0">{{ t('outreach.suppressions.help') }}</p>
				<p class="mt-8px mb-0">{{ t('outreach.suppressions.scope') }}</p>
				<p class="mt-8px mb-0">{{ t('outreach.suppressions.smtp') }}</p>
			</n-alert>
			<n-alert v-if="error" type="error" class="mb-16px" role="alert">
				{{ t('outreach.suppressions.loadFailed') }}
			</n-alert>
			<bt-table-layout>
				<template #toolsLeft>
					<n-button type="primary" :disabled="loading || error" @click="addOpen = true">{{
						t('outreach.suppressions.add')
					}}</n-button>
					<n-button :loading="loading" @click="loadList">{{
						t('common.actions.refresh')
					}}</n-button>
				</template>
				<template #toolsRight>
					<n-input
						v-model:value="draftQuery"
						class="suppression-search"
						:maxlength="320"
						:aria-label="t('outreach.suppressions.search')"
						:placeholder="t('outreach.suppressions.search')"
						clearable
						@keyup.enter="search" />
					<n-button :disabled="loading" @click="search">{{ t('common.actions.search') }}</n-button>
				</template>
				<template #table>
					<n-data-table
						:loading="loading"
						:columns="columns"
						:data="entries"
						:row-key="row => row.id"
						:scroll-x="1100"
						:remote="true">
						<template #empty>
							{{
								t(
									error
										? 'outreach.suppressions.loadFailed'
										: query
											? 'outreach.suppressions.noMatch'
											: 'outreach.suppressions.empty'
								)
							}}
						</template>
					</n-data-table>
				</template>
				<template #pageRight>
					<n-pagination
						:page="page"
						:page-size="50"
						:item-count="total"
						:disabled="loading"
						:simple="true"
						@update:page="changePage" />
				</template>
			</bt-table-layout>
			<add-suppression v-model:show="addOpen" @saved="loadList" />
			<remove-suppression v-model:show="removeOpen" :entry="selected" @removed="loadList" />
		</template>
	</n-spin>
</template>

<script lang="tsx" setup>
import { NButton, NTag, type DataTableColumns } from 'naive-ui'
import { getVersionInfo } from '@/api/modules/settings'
import { listSuppressions } from '@/api/modules/outreach/suppressions'
import useSuppressionStore from '@/store/modules/suppression'
import { formatTime } from '@/utils'
import { validSuppressionPage, type SuppressionEntry } from './state'
import AddSuppression from './AddSuppression.vue'
import RemoveSuppression from './RemoveSuppression.vue'

const { t } = useI18n()
const capability = useSuppressionStore()
const entries = ref<SuppressionEntry[]>([])
const total = ref(0)
const page = ref(1)
const draftQuery = ref('')
const query = ref('')
const loading = ref(false)
const checking = ref(false)
const error = ref(false)
const addOpen = ref(false)
const removeOpen = ref(false)
const selected = ref<SuppressionEntry | null>(null)
let requestSequence = 0

const columns = computed<DataTableColumns<SuppressionEntry>>(() => [
	{
		key: 'kind',
		title: t('outreach.suppressions.kind'),
		width: 100,
		render: row => (
			<NTag size="small" bordered={false}>
				{t(`outreach.suppressions.${row.kind}`)}
			</NTag>
		),
	},
	{
		key: 'value',
		title: t('outreach.suppressions.value'),
		minWidth: 220,
		ellipsis: { tooltip: true },
	},
	{
		key: 'reason',
		title: t('outreach.suppressions.reason'),
		minWidth: 220,
		ellipsis: { tooltip: true },
	},
	{
		key: 'source',
		title: t('outreach.suppressions.source'),
		width: 130,
		ellipsis: { tooltip: true },
	},
	{
		key: 'created_at',
		title: t('outreach.suppressions.createdAt'),
		width: 170,
		render: row => formatTime(row.created_at),
	},
	{ key: 'created_by', title: t('outreach.suppressions.createdBy'), width: 120 },
	{
		key: 'actions',
		title: t('common.columns.actions'),
		width: 110,
		fixed: 'right',
		align: 'right',
		render: row => (
			<NButton
				text
				type="error"
				onClick={() => {
					selected.value = row
					removeOpen.value = true
				}}>
				{t('outreach.suppressions.remove')}
			</NButton>
		),
	},
])

async function loadList() {
	if (!capability.enabled) return
	const sequence = ++requestSequence
	loading.value = true
	error.value = false
	entries.value = []
	try {
		const data = await listSuppressions({
			q: query.value,
			limit: 50,
			offset: (page.value - 1) * 50,
		})
		if (sequence !== requestSequence) return
		if (!validSuppressionPage(data)) throw new Error('Invalid suppression page')
		total.value = data.total
		if (page.value > 1 && (page.value - 1) * 50 >= data.total) {
			page.value = Math.max(1, Math.ceil(data.total / 50))
			await loadList()
			return
		}
		entries.value = data.list
	} catch {
		if (sequence === requestSequence) {
			error.value = true
			total.value = 0
		}
	} finally {
		if (sequence === requestSequence) loading.value = false
	}
}

function search() {
	query.value = draftQuery.value.trim()
	page.value = 1
	loadList()
}

function changePage(value: number) {
	page.value = value
	loadList()
}

async function refreshCapability() {
	checking.value = true
	try {
		capability.setVersion(await getVersionInfo())
	} catch {
		capability.unavailable()
	} finally {
		checking.value = false
	}
}

watch(
	() => capability.enabled,
	enabled => {
		if (enabled) loadList()
	},
	{ immediate: true }
)
</script>

<style scoped>
.suppression-search {
	width: min(280px, calc(100vw - 96px));
}
</style>

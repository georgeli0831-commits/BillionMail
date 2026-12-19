<template>
	<n-drawer
		:show="show"
		placement="right"
		width="min(680px, 100vw)"
		@update:show="emit('update:show', $event)">
		<n-drawer-content title="从客户开发选收件人" closable>
			<template v-if="view === 'batches'">
				<n-flex align="center" class="mb-16px">
					<n-input
						v-model:value="date"
						aria-label="来源批次日期"
						placeholder="日期 YYYY-MM-DD"
						clearable
						style="width: 180px"
						@keyup.enter="loadBatches(1)" />
					<n-button :loading="busy" @click="loadBatches(1)">查找批次</n-button>
				</n-flex>
				<n-alert v-if="error" type="error" class="mb-12px" role="alert">{{ error }}</n-alert>
				<n-spin :show="busy">
					<n-list v-if="batches.length" bordered>
						<n-list-item v-for="batch in batches" :key="batch.id">
							<n-flex justify="space-between" align="center">
								<div class="picker-label">
									<div class="picker-name">{{ batch.name }}</div>
									<div v-if="batch.storage_mode === 'ephemeral'" class="text-secondary">
										临时结果未保存
									</div>
								</div>
								<n-button
									v-if="batch.storage_mode !== 'ephemeral'"
									:disabled="busy"
									:aria-label="`选择客户，${batch.name}`"
									size="small"
									@click="openBatch(batch)">
									选择客户
								</n-button>
							</n-flex>
						</n-list-item>
					</n-list>
					<n-empty v-else-if="!busy && !error" description="没有找到来源批次" />
				</n-spin>
				<n-flex v-if="total > pageSize" justify="end" class="mt-16px">
					<n-pagination
						:page="page"
						:page-size="pageSize"
						:item-count="total"
						:page-slot="5"
						:disabled="busy"
						@update:page="loadBatches" />
				</n-flex>
			</template>
			<template v-else>
				<n-flex justify="space-between" align="center" class="mb-12px">
					<strong class="picker-label">{{ activeBatch?.name }}</strong>
					<n-button size="small" @click="loadBatches(1)">返回批次</n-button>
				</n-flex>
				<p class="text-secondary mb-12px">
					每次选择一个批次，最多勾选 {{ MAX_MAIL_PREVIEW_COMPANIES }} 家。翻页会保留已勾选的客户。
				</p>
				<n-alert v-if="error" type="error" class="mb-12px" role="alert">
					{{ error }}
					<n-button text type="primary" @click="loadMembers(page)">重试</n-button>
				</n-alert>
				<n-spin :show="busy">
					<n-list v-if="members.length" bordered>
						<n-list-item v-for="company in members" :key="company.id">
							<n-checkbox
								:checked="companyIds.includes(company.id)"
								:disabled="
									busy ||
									(companyIds.length >= MAX_MAIL_PREVIEW_COMPANIES &&
										!companyIds.includes(company.id))
								"
								@update:checked="toggleCompany(company.id, $event)">
								<span class="picker-name">{{ company.name }}</span>
								<span v-if="company.domain" class="ml-8px text-secondary picker-domain">
									{{ company.domain }}
								</span>
							</n-checkbox>
						</n-list-item>
					</n-list>
					<n-empty v-else-if="!busy && !error" description="此批次暂无客户" />
				</n-spin>
				<n-flex v-if="total > pageSize" justify="end" class="mt-16px">
					<n-pagination
						:page="page"
						:page-size="pageSize"
						:item-count="total"
						:page-slot="5"
						:disabled="busy"
						@update:page="loadMembers" />
				</n-flex>
			</template>
			<template #footer>
				<n-flex align="center">
					<span v-if="activeBatch" aria-live="polite">已选 {{ companyIds.length }} 家</span>
					<n-button @click="emit('update:show', false)">取消</n-button>
					<n-button
						type="primary"
						:disabled="busy || view !== 'members' || !companyIds.length || !!error"
						@click="confirmSelection">
						使用所选客户
					</n-button>
				</n-flex>
			</template>
		</n-drawer-content>
	</n-drawer>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { MAX_MAIL_PREVIEW_COMPANIES } from '@/api/modules/bulk-mail-preview'
import { listBatchCompanies, listCustomerBatches } from '@/api/modules/customer-batches'
import type { BatchCompany, CustomerBatch } from '@/types/customer-batches'

interface RecipientSelection {
	batchId: number
	batchName: string
	companyIds: number[]
	companies?: BatchCompany[]
}

const props = defineProps<{
	show: boolean
	selection?: RecipientSelection | null
}>()
const emit = defineEmits<{
	'update:show': [value: boolean]
	confirm: [selection: RecipientSelection]
}>()

const pageSize = 50
const view = ref<'batches' | 'members'>('batches')
const activeBatch = ref<Pick<CustomerBatch, 'id' | 'name'> | null>(null)
const companyIds = ref<number[]>([])
const batches = ref<CustomerBatch[]>([])
const members = ref<BatchCompany[]>([])
const date = ref('')
const page = ref(1)
const total = ref(0)
const busy = ref(false)
const error = ref('')
const selectedCompanies = new Map<number, BatchCompany>()
let request = 0

function startPage(target: 'batches' | 'members', nextPage: number) {
	const ticket = ++request
	view.value = target
	page.value = nextPage
	busy.value = true
	error.value = ''
	return ticket
}

async function loadBatches(nextPage: number) {
	const ticket = startPage('batches', nextPage)
	try {
		const data = await listCustomerBatches({
			date: date.value.trim(),
			family: '',
			provider: '',
			status: '',
			limit: pageSize,
			offset: (nextPage - 1) * pageSize,
		})
		if (ticket !== request) return
		batches.value = data.list
		total.value = data.total
	} catch {
		if (ticket !== request) return
		batches.value = []
		total.value = 0
		error.value = '批次读取失败，请核对日期格式后重试。'
	} finally {
		if (ticket === request) busy.value = false
	}
}

async function loadMembers(nextPage: number) {
	const id = activeBatch.value?.id
	if (!id) return
	const ticket = startPage('members', nextPage)
	try {
		const data = await listBatchCompanies(id, (nextPage - 1) * pageSize)
		if (ticket !== request) return
		members.value = data.list
		total.value = data.total
	} catch {
		if (ticket !== request) return
		members.value = []
		total.value = 0
		error.value = '客户读取失败，请重试。'
	} finally {
		if (ticket === request) busy.value = false
	}
}

function openBatch(batch: CustomerBatch) {
	if (activeBatch.value?.id !== batch.id) {
		companyIds.value = []
		members.value = []
		selectedCompanies.clear()
	}
	activeBatch.value = batch
	total.value = 0
	void loadMembers(1)
}

function toggleCompany(id: number, checked: boolean) {
	if (!checked) {
		companyIds.value = companyIds.value.filter(value => value !== id)
		selectedCompanies.delete(id)
	} else if (
		!companyIds.value.includes(id) &&
		companyIds.value.length < MAX_MAIL_PREVIEW_COMPANIES
	) {
		companyIds.value = [...companyIds.value, id]
		const company = members.value.find(member => member.id === id)
		if (company) selectedCompanies.set(id, company)
	}
}

function confirmSelection() {
	const batch = activeBatch.value
	if (!batch || !companyIds.value.length || busy.value || error.value) return
	emit('confirm', {
		batchId: batch.id,
		batchName: batch.name,
		companyIds: [...companyIds.value],
		companies: [...selectedCompanies.values()],
	})
	emit('update:show', false)
}

watch(
	() => props.show,
	show => {
		if (!show) {
			request++
			return
		}
		const saved = props.selection
		batches.value = []
		members.value = []
		total.value = 0
		activeBatch.value = saved ? { id: saved.batchId, name: saved.batchName } : null
		companyIds.value = saved ? [...saved.companyIds] : []
		selectedCompanies.clear()
		for (const company of saved?.companies ?? []) selectedCompanies.set(company.id, company)
		if (saved) void loadMembers(1)
		else void loadBatches(1)
	},
	{ immediate: true }
)
</script>

<style scoped>
.picker-label {
	flex: 1 1 200px;
	min-width: 0;
}

.picker-name,
.picker-domain {
	overflow-wrap: anywhere;
}
</style>

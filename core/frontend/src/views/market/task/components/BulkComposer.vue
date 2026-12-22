<template>
	<amanda-compose
		v-if="amanda"
		ref="writer"
		:initial-status="initialStatus"
		:review-id="readyReview?.id"
		:review-ids="readyReview?.review_ids"
		:disabled="!!inactive || previewBusy || sheetBusy || manualPending"
		:contacts="contacts"
		:expected-recipients="eligibleRecipients"
		:other-campaign="!!review?.campaign"
		@busy="campaignBusy = $event"
		@selection="sendSelection = $event">
		<template #recipients="{ reopened, prepared, active, previewLocked }">
			<section v-show="!reopened && !prepared" class="recipients" aria-label="选择收件人">
				<n-radio-group
					v-model:value="source"
					:disabled="groupsDisabled || manualPending"
					aria-label="群发收件人来源">
					<n-space
						><n-radio value="sheet">选择收件人</n-radio
						><n-radio value="saved">已提交名单</n-radio></n-space
					>
				</n-radio-group>
				<sheet-recipients
					v-show="source === 'sheet'"
					ref="sheetPicker"
					amanda
					:history-groups="historyGroups"
					:history-revision="historyRevision"
					:disabled="previewBusy || campaignBusy || campaignLocked || !!inactive"
					:processed="processed"
					:reviewed="reviewed"
					:send-count="active ? sendSelection.length : undefined"
					@busy="sheetBusy = $event"
					@change="sheetChanged">
					<template #preview="{ row, locked: rowLocked }"
						><n-button
							class="preview-one"
							secondary
							type="primary"
							:disabled="rowLocked || previewLocked"
							:aria-label="'预览 ' + row.address"
							@click="previewRecipient(row)"
							>预览</n-button
						>
					</template>
					<template #write>
						<n-button size="small" :disabled="previewLocked" @click="writer?.goToEditor()"
							>去写邮件</n-button
						>
					</template>
					<template #customer-tools>
						<n-flex align="center">
							<n-button type="primary" :disabled="groupsDisabled" @click="manager?.open()"
								>导入客户列表</n-button
							>
							<div v-show="selectedContacts.length">
								<group-manager
									ref="manager"
									:recipients="selectedContacts"
									:contacts="activePicker?.contacts"
									:disabled="groupsDisabled"
									allow-pick
									show-delivery
									@pick="pickGroup"
									@changed="groupsChanged" />
							</div>

							<span class="text-secondary">{{
								selectedContacts.length
									? '点「客户分组」可把勾选的邮箱加入分组。'
									: '在分组里勾选客户，加入下方列表。'
							}}</span>
						</n-flex>
						<n-flex v-if="populatedGroups.length" align="center" class="existing-groups">
							<span>已有客户</span>
							<n-button
								v-for="group in populatedGroups"
								:key="group.id"
								secondary
								type="primary"
								:disabled="groupsDisabled"
								@click="manager?.openGroup(group.id)">
								<span>{{ group.name }}（{{ group.count }}）</span>
							</n-button>
						</n-flex>
						<QuickGroups
							v-if="!inactive"
							ref="quickGroups"
							:disabled="groupsDisabled"
							@loaded="historyGroups = $event"
							@choose="id => manager?.openGroup(id)"
							@edit="id => manager?.openGroup(id)"
							@manage="manager?.open()" />
					</template>
				</sheet-recipients>
				<p v-if="source === 'saved'" class="mt-12px">
					可重开最近提交的 30 份名单，每组最多 50 人。切换回「选择收件人」可继续编辑本次名单。
				</p>
				<bulk-mail-preview
					:key="'amanda-' + source"
					amanda
					:batch-id="0"
					:company-ids="emptyIds"
					:companies="emptyCompanies"
					:manual-recipients="reviewInput"
					:from-sheet="source === 'sheet'"
					:saved-direct="source === 'saved'"
					:disabled="
						sheetBusy ||
						campaignBusy ||
						manualPending ||
						!!inactive ||
						(source !== 'saved' && !!review?.campaign)
					"
					separate-campaign
					@busy="previewBusy = $event"
					@review="review = $event">
					<template #recipient-tools>
						<n-button
							v-if="readyReview && !review?.campaign"
							type="primary"
							:disabled="previewLocked"
							@click="writer?.goToEditor()">
							下一步 · 写邮件
						</n-button>
						<n-button :disabled="groupsDisabled" :loading="checking" @click="checkRecipients"
							>核对是否发过</n-button
						>
					</template>
				</bulk-mail-preview>
				<p v-if="historyTip" role="status" class="mt-8px">{{ historyTip }}</p>
				<address-history
					v-if="source === 'saved'"
					ref="existingHistory"
					:history-groups="historyGroups"
					:history-revision="historyRevision"
					:addresses="selectedContacts" />
				<n-flex v-if="source === 'sheet' && review" align="center" class="mt-12px">
					<n-button :disabled="locked" @click="nextGroup">继续选下一组</n-button>
					<span
						>已保存 {{ review.recipient_count }} 个邮箱。换组不会发送邮件，下一组需重新勾选。</span
					>
				</n-flex>
			</section>
		</template>
	</amanda-compose>
	<n-card v-else size="small" title="群发收件人">
		<n-radio-group
			v-model:value="source"
			:disabled="locked || queuedSheet"
			aria-label="群发收件人来源">
			<n-space>
				<n-radio value="sheet">从表格选择</n-radio>
				<n-radio value="customer">从客户开发选择</n-radio>
				<n-radio value="manual">手动输入邮箱</n-radio>
				<n-radio value="saved">已提交名单</n-radio>
			</n-space>
		</n-radio-group>
		<sheet-recipients
			v-show="source === 'sheet'"
			ref="sheetPicker"
			:disabled="previewBusy || campaignBusy || campaignLocked || queuedSheet"
			:processed="processed"
			:reviewed="reviewed"
			@busy="sheetBusy = $event"
			@change="sheetChanged" />
		<p v-if="source === 'saved'" class="mt-12px">
			可重开你最近提交的 30 份名单。客户批次的名单请在原批次中查看。
		</p>
		<p v-if="source === 'sheet' && reviewed.length" class="text-secondary mt-12px">
			本页已提交审核 {{ reviewed.length }} 个不同邮箱<span
				>，已加入队列 {{ processed.length }} 个</span
			>。刷新后可在「已提交名单」查看记录。
		</p>
		<n-flex v-if="source === 'customer'" class="mt-12px" align="center">
			<n-button type="primary" :disabled="locked" @click="pickerOpen = true">选择客户</n-button>
			<span v-if="selection"
				>{{ selection.batchName }} · 已选 {{ selection.companyIds.length }} 家公司</span
			>
			<n-button v-if="selection" text :disabled="locked" @click="selection = null"
				>清空选择</n-button
			>
		</n-flex>
		<div v-if="source === 'customer' && selectedCustomers.length" class="mt-8px">
			<ul class="selected-customers" aria-label="已选客户">
				<li v-for="customer in selectedCustomers" :key="customer.id">
					<n-tag :bordered="false" size="small" :title="customer.name">{{ customer.name }}</n-tag>
				</li>
			</ul>
		</div>
		<n-input
			v-if="source === 'manual'"
			v-model:value="addresses"
			class="mt-12px"
			type="textarea"
			:autosize="{ minRows: 3, maxRows: 8 }"
			:maxlength="16000"
			:disabled="locked"
			aria-label="手动输入群发邮箱"
			placeholder="每行一个邮箱，也可用逗号或分号分隔。最多 50 个地址。" />
		<bulk-mail-preview
			v-if="source !== 'customer' || selection"
			:key="source"
			:batch-id="source === 'customer' ? (selection?.batchId ?? 0) : 0"
			:company-ids="source === 'customer' ? (selection?.companyIds ?? emptyIds) : emptyIds"
			:companies="selection?.companies ?? emptyCompanies"
			:manual-recipients="reviewInput"
			:from-sheet="source === 'sheet'"
			:saved-direct="source === 'saved'"
			:disabled="
				sheetBusy || campaignBusy || campaignLocked || (source !== 'saved' && !!review?.campaign)
			"
			separate-campaign
			@busy="previewBusy = $event"
			@review="review = $event" /><n-flex
			v-if="source === 'sheet' && review"
			align="center"
			class="mt-12px">
			<n-button :disabled="locked" @click="nextGroup">继续选下一组</n-button>
			<span>已保存 {{ review.recipient_count }} 个邮箱。换组不会发送邮件，下一组需重新勾选。</span>
		</n-flex>
	</n-card>
	<bulk-mail-campaign
		v-if="!amanda"
		:review-id="readyReview?.id"
		:disabled="previewBusy || sheetBusy"
		:expected-recipients="eligibleRecipients"
		:existing-receipt="review?.campaign"
		@busy="campaignBusy = $event"
		@locked="campaignLocked = $event"
		@queued="saveReceipt" />
	<bulk-recipient-picker
		v-if="!amanda"
		v-model:show="pickerOpen"
		:selection="selection"
		@confirm="choose" />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { BulkMailCampaignReceipt, BulkMailReview } from '@/api/modules/bulk-mail-preview'
import type { BatchCompany } from '@/types/customer-batches'
import GroupManager from '@/views/mail-groups/GroupManager.vue'
import QuickGroups from '@/views/mail-groups/QuickGroups.vue'
import { uniqueAddresses, type GroupInfo, type GroupProfile } from '@/views/mail-groups/groups'
import type { SheetRecipient } from '../sheet-recipients'
import BulkMailCampaign from '@/views/outreach/sourcing/BulkMailCampaign.vue'
import BulkMailPreview from '@/views/outreach/sourcing/BulkMailPreview.vue'
import AmandaCompose from './AmandaCompose.vue'
import BulkRecipientPicker from './BulkRecipientPicker.vue'
import SheetRecipients from './SheetRecipients.vue'
import AddressHistory from './AddressHistory.vue'
import { canReviewAmanda } from '../amanda-sheet'

type CustomerSelection = {
	batchId: number
	batchName: string
	companyIds: number[]
	companies?: BatchCompany[]
}
const props = defineProps<{
	amanda?: boolean
	inactive?: boolean
	initialStatus?: import('../amanda').AmandaStatus
}>()
const emit = defineEmits<{ busy: [value: boolean] }>()
const source = ref<'customer' | 'manual' | 'sheet' | 'saved'>('sheet')
const sendSelection = ref<string[]>([])
const reviewInput = computed(() => {
	if (source.value === 'manual') return addresses.value
	if (source.value === 'sheet') return sheetAddresses.value
	return undefined
})
const writer = ref<InstanceType<typeof AmandaCompose>>()
defineExpose({
	historyReady: computed(() => !!writer.value?.historyReady),
	showHistory: () => writer.value?.showHistory(),
})
const sheetAddresses = ref('')
const sheetBusy = ref(false)
const reviewed = ref<string[]>([])
const processed = ref<string[]>([])
const queuedSheet = ref(false)
const manager = ref<InstanceType<typeof GroupManager>>()
const quickGroups = ref<InstanceType<typeof QuickGroups>>()
const selection = ref<CustomerSelection | null>(null)
const addresses = ref('')
const sheetPicker = ref<InstanceType<typeof SheetRecipients>>()
const existingHistory = ref<InstanceType<typeof AddressHistory>>()
const activePicker = computed(() => (source.value === 'sheet' ? sheetPicker.value : undefined))
const manualPending = computed(() => !!props.amanda && !!activePicker.value?.pending)
const checking = computed(
	() => activePicker.value?.historyState === 'checking' || !!existingHistory.value?.checking
)
const historyGroups = ref<GroupInfo[]>([])
const populatedGroups = computed(() => historyGroups.value.filter(group => group.count > 0))
const historyRevision = ref(0)
const historyTip = ref('')
const pickerOpen = ref(false)
const previewBusy = ref(false)
const campaignBusy = ref(false)
const campaignLocked = ref(false)
const review = ref<BulkMailReview | null>(null)
const emptyIds: number[] = []
const emptyCompanies: BatchCompany[] = []
const locked = computed(
	() => sheetBusy.value || previewBusy.value || campaignBusy.value || campaignLocked.value
)
const groupsDisabled = computed(() => locked.value || queuedSheet.value || !!props.inactive)
const eligibleRecipients = computed(() =>
	(review.value?.snapshot.rows ?? [])
		.filter(row => (props.amanda ? canReviewAmanda(row) : row.status === 'eligible'))
		.map(row => row.delivery_address ?? '')
)
const selectedCustomers = computed(() => {
	const current = selection.value
	if (!current) return []
	const names = new Map(current.companies?.map(company => [company.id, company.name]))
	return current.companyIds.map(id => ({ id, name: names.get(id) || `公司 #${id}` }))
})
const readyReview = computed(() => (eligibleRecipients.value.length ? review.value : null))

const selectedContacts = computed(() => {
	if (!props.amanda) return []
	if (source.value === 'saved')
		return (review.value?.snapshot.rows ?? []).map(row => row.delivery_address ?? row.email)
	if (source.value === 'sheet') return sheetAddresses.value ? sheetAddresses.value.split('\n') : []
	return []
})

const contacts = computed(() => {
	const hints: Record<string, { contact: string; company: string }> = {}
	if (!props.amanda || !readyReview.value || !activePicker.value) return hints
	const current = activePicker.value.contacts
	for (const email of eligibleRecipients.value) {
		const key = email.toLowerCase()
		if (current[key]) hints[key] = current[key]
	}
	return hints
})
function previewRecipient(row: SheetRecipient) {
	if (groupsDisabled.value || !props.amanda || source.value !== 'sheet') return
	writer.value?.previewRecipient(row.address, { contact: row.contact ?? '', company: row.company })
}
function checkRecipients() {
	if (!props.amanda || groupsDisabled.value) return
	if (activePicker.value) {
		historyTip.value = activePicker.value.recheck()
		return
	}
	historyTip.value = existingHistory.value?.recheck() || ''
}
watch([source, reviewInput], () => {
	historyTip.value = ''
})
function pickGroup(input: string[], groupId: number, profiles: GroupProfile[] = []) {
	if (!Number.isSafeInteger(groupId) || groupId <= 0) return
	if (!props.amanda || props.inactive || locked.value || queuedSheet.value) return
	const selected = uniqueAddresses(input)
	if (!selected?.length || selected.length !== input.length) return
	if (source.value !== 'sheet') return
	sheetPicker.value?.addGroup(selected, groupId, profiles)
}

function groupsChanged(removedFrom: number) {
	historyGroups.value = []
	historyRevision.value++
	void quickGroups.value?.refresh()
	// Never silently substitute rows from another source after a removal.
	if (removedFrom) sheetPicker.value?.dropGroup(removedFrom)
}

watch(locked, value => emit('busy', value), { flush: 'sync' })
watch(
	() => props.amanda,
	() => {
		source.value = 'sheet'
		addresses.value = ''
		sheetAddresses.value = ''
		review.value = null
	},
	{ flush: 'sync' }
)
watch(source, () => (review.value = null), { flush: 'sync' })
watch(selection, () => (review.value = null), { flush: 'sync' })

function choose(next: CustomerSelection) {
	const current = selection.value
	const companyIds = [...next.companyIds].sort((first, second) => first - second)
	if (
		current?.batchId === next.batchId &&
		current.companyIds.length === companyIds.length &&
		current.companyIds.every((id, index) => id === companyIds[index])
	)
		return
	selection.value = { ...next, companyIds }
}

function sheetChanged(addresses: string) {
	if (source.value === 'sheet' && addresses !== sheetAddresses.value) review.value = null
	sheetAddresses.value = addresses
}

function saveReceipt(receipt: BulkMailCampaignReceipt) {
	if (!review.value) return
	review.value.campaign = receipt
	if (source.value === 'sheet') queuedSheet.value = true
}

function nextGroup() {
	if (locked.value || source.value !== 'sheet' || !review.value) return
	reviewed.value = [
		...new Set([...reviewed.value, ...review.value.snapshot.rows.map(row => row.email)]),
	]
	if (queuedSheet.value && review.value.campaign) {
		processed.value = [
			...new Set([
				...processed.value,
				...eligibleRecipients.value.map(email => email.toLowerCase()),
			]),
		]
	}
	queuedSheet.value = false
	review.value = null
	sheetAddresses.value = ''
}
</script>

<style scoped>
.recipients {
	min-width: 0;
	margin: 16px 0;
	padding-block: 14px;
	border-block: 1px solid var(--n-border-color, #e5e7eb);
}
.existing-groups {
	max-height: 130px;
	overflow: auto;
}
.existing-groups :deep(.n-button__content) {
	min-width: 0;
	max-width: 100%;
	text-align: left;
}
.existing-groups :deep(.n-button) {
	max-width: 100%;
	white-space: normal;
	height: auto;
	min-height: 36px;
	padding-block: 6px;
	overflow-wrap: anywhere;
}

.selected-customers {
	display: flex;
	flex-wrap: wrap;
	gap: 6px;
	max-height: 104px;
	overflow: auto;
}

.selected-customers :deep(.n-tag) {
	max-width: min(440px, 65vw);
}

.selected-customers :deep(.n-tag__content) {
	overflow: hidden;
	text-overflow: ellipsis;
}
</style>

<template>
	<n-card size="small" :title="amanda ? '1 · 选择收件人' : '群发收件人'">
		<QuickGroups
			v-if="amanda && !inactive"
			ref="quickGroups"
			:disabled="groupsDisabled"
			@loaded="historyGroups = $event"
			@choose="id => manager?.openGroup(id)"
			@edit="id => manager?.openGroup(id)"
			@manage="manager?.open()" />
		<p v-if="amanda" class="text-secondary mb-12px">
			先选客户，再写邮件。核对名单不会发信，最后由你确认发送。
		</p>
		<n-flex v-if="amanda" class="mb-12px" align="center">
			<group-manager
				ref="manager"
				:recipients="selectedContacts"
				:disabled="groupsDisabled"
				allow-pick
				@pick="pickGroup"
				@changed="groupsChanged" />
			<span class="text-secondary">可按分组选人，也可把勾选的客户加入分组。</span>
		</n-flex>
		<n-radio-group
			v-model:value="source"
			:disabled="locked || queuedSheet"
			aria-label="群发收件人来源">
			<n-space>
				<n-radio value="sheet">从表格选择</n-radio>
				<n-radio v-if="!amanda" value="customer">从客户开发选择</n-radio>
				<n-radio v-if="amanda && (source === 'group' || groupAddresses.length)" value="group"
					>分组所选（{{ groupAddresses.length }}）</n-radio
				>
				<n-radio value="manual">手动输入邮箱</n-radio>
				<n-radio value="saved">已提交名单</n-radio>
			</n-space>
		</n-radio-group>
		<div v-if="amanda && source === 'group'" class="mt-12px">
			<n-flex align="center">
				<strong>本次已选 {{ groupAddresses.length }} 个邮箱</strong>
				<n-button size="small" :disabled="locked || !groupAddresses.length" @click="clearGroup"
					>清空本次选择</n-button
				>
			</n-flex>
			<p v-if="!groupAddresses.length" class="text-secondary">
				本次名单已清空。请打开「客户分组」重新选择。
			</p>
			<p v-else class="text-secondary">移除只影响本次名单。要重新选人，请打开「客户分组」。</p>
			<ul class="selected-customers" aria-label="本次分组收件人">
				<li v-for="address in groupAddresses" :key="address">
					<n-tag closable :disabled="locked" :title="address" @close="dropAddress(address)">
						{{ address }}
					</n-tag>
				</li>
			</ul>
		</div>
		<sheet-recipients
			v-show="source === 'sheet'"
			ref="sheetPicker"
			:history-groups="historyGroups"
			:history-revision="historyRevision"
			:amanda="amanda"
			:disabled="previewBusy || campaignBusy || campaignLocked || queuedSheet"
			:processed="processed"
			:reviewed="reviewed"
			@busy="sheetBusy = $event"
			@change="sheetChanged" />
		<sheet-recipients
			v-if="amanda"
			v-show="source === 'manual'"
			ref="manualPicker"
			:history-groups="historyGroups"
			:history-revision="historyRevision"
			:manual-mode="manualMode"
			amanda
			:disabled="locked || !!inactive"
			@change="manualChanged" />
		<p v-if="source === 'saved'" class="mt-12px">
			可重开你最近提交的 30 份名单。<template v-if="amanda"
				>超过 50 人的名单会分段保存，重新打开时每次查看一组。</template
			><template v-else>客户批次的名单请在原批次中查看。</template>
		</p>
		<p v-if="source === 'sheet' && reviewed.length" class="text-secondary mt-12px">
			本页已提交审核 {{ reviewed.length }} 个不同邮箱<span v-if="!amanda"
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
			v-if="!amanda && source === 'manual'"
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
			:key="(amanda ? 'amanda-' : '') + source"
			:amanda="amanda"
			:batch-id="source === 'customer' ? (selection?.batchId ?? 0) : 0"
			:company-ids="source === 'customer' ? (selection?.companyIds ?? emptyIds) : emptyIds"
			:companies="selection?.companies ?? emptyCompanies"
			:manual-recipients="reviewInput"
			:from-sheet="source === 'sheet' || source === 'group' || (amanda && source === 'manual')"
			:from-manual="amanda && source === 'manual'"
			:from-group="source === 'group'"
			:saved-direct="source === 'saved'"
			:disabled="
				sheetBusy ||
				campaignBusy ||
				campaignLocked ||
				manualPending ||
				(source !== 'saved' && !!review?.campaign)
			"
			separate-campaign
			@busy="previewBusy = $event"
			@review="review = $event">
			<template v-if="amanda" #recipient-tools>
				<n-button
					v-if="readyReview && !review?.campaign"
					type="primary"
					:disabled="locked"
					@click="writer?.goToEditor()">
					下一步 · 写邮件
				</n-button>
				<n-button :disabled="groupsDisabled" :loading="checking" @click="checkRecipients"
					>核对是否发过</n-button
				>
				<n-button-group aria-label="手动添加方式">
					<n-button
						v-for="option in manualOptions"
						:key="option.mode"
						:disabled="groupsDisabled"
						:aria-pressed="source === 'manual' && manualMode === option.mode"
						:type="source === 'manual' && manualMode === option.mode ? 'primary' : 'default'"
						@click="openManual(option.mode)"
						>{{ option.label }}</n-button
					>
				</n-button-group>
			</template>
		</bulk-mail-preview>
		<p v-if="amanda && historyTip" role="status" class="mt-8px">{{ historyTip }}</p>
		<address-history
			v-if="amanda && (source === 'saved' || source === 'group')"
			ref="existingHistory"
			:history-groups="historyGroups"
			:history-revision="historyRevision"
			:addresses="selectedContacts" />
		<n-flex v-if="source === 'sheet' && review" align="center" class="mt-12px">
			<n-button :disabled="locked" @click="nextGroup">继续选下一组</n-button>
			<span>已保存 {{ review.recipient_count }} 个邮箱。换组不会发送邮件，下一组需重新勾选。</span>
		</n-flex>
	</n-card>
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
		@busy="campaignBusy = $event" />
	<bulk-mail-campaign
		v-else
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
import { computed, nextTick, ref, watch } from 'vue'
import type { BulkMailCampaignReceipt, BulkMailReview } from '@/api/modules/bulk-mail-preview'
import type { BatchCompany } from '@/types/customer-batches'
import GroupManager from '@/views/mail-groups/GroupManager.vue'
import QuickGroups from '@/views/mail-groups/QuickGroups.vue'
import { uniqueAddresses, type GroupInfo } from '@/views/mail-groups/groups'
import { recipientAddress } from '../sheet-recipients'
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
const source = ref<'customer' | 'manual' | 'sheet' | 'saved' | 'group'>('sheet')
const groupAddresses = ref<string[]>([])
const pickedGroup = ref(0)
const reviewInput = computed(() => {
	if (source.value === 'manual') return addresses.value
	if (source.value === 'group') return groupAddresses.value.join('\n')
	if (source.value === 'sheet') return sheetAddresses.value
	return undefined
})
const writer = ref<InstanceType<typeof AmandaCompose>>()
const sheetAddresses = ref('')
const sheetBusy = ref(false)
const reviewed = ref<string[]>([])
const processed = ref<string[]>([])
const queuedSheet = ref(false)
const manager = ref<InstanceType<typeof GroupManager>>()
const quickGroups = ref<InstanceType<typeof QuickGroups>>()
const selection = ref<CustomerSelection | null>(null)
const addresses = ref('')
const manualOptions = [
	{ mode: 'single', label: '单个输入' },
	{ mode: 'batch', label: '批量输入' },
] as const
const manualMode = ref<'single' | 'batch'>('single')
const sheetPicker = ref<InstanceType<typeof SheetRecipients>>()
const manualPicker = ref<InstanceType<typeof SheetRecipients>>()
const existingHistory = ref<InstanceType<typeof AddressHistory>>()
const activePicker = computed(() =>
	source.value === 'manual'
		? manualPicker.value
		: source.value === 'sheet'
			? sheetPicker.value
			: undefined
)
const manualPending = computed(
	() => !!props.amanda && source.value === 'manual' && !!manualPicker.value?.pending
)
const checking = computed(
	() => activePicker.value?.historyState === 'checking' || !!existingHistory.value?.checking
)
const historyGroups = ref<GroupInfo[]>([])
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
	if (source.value === 'group') return groupAddresses.value
	if (source.value === 'saved')
		return (review.value?.snapshot.rows ?? []).map(row => row.delivery_address ?? row.email)
	if (source.value === 'sheet') return sheetAddresses.value ? sheetAddresses.value.split('\n') : []
	if (source.value === 'manual')
		return addresses.value
			.split(/[\r\n,;，；]+/)
			.map(item => item.trim())
			.filter(Boolean)
			.map(recipientAddress)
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
function manualChanged(next: string) {
	if (source.value === 'manual' && next !== addresses.value) review.value = null
	addresses.value = next
}
function openManual(mode: 'single' | 'batch') {
	if (!props.amanda || groupsDisabled.value) return
	manualMode.value = mode
	source.value = 'manual'
	historyTip.value = ''
	void nextTick(() => manualPicker.value?.focus())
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
function pickGroup(input: string[], groupId: number) {
	if (!Number.isSafeInteger(groupId) || groupId <= 0) return
	if (!props.amanda || props.inactive || locked.value || queuedSheet.value) return
	const selected = uniqueAddresses(input)
	if (!selected?.length || selected.length !== input.length) return
	pickedGroup.value = groupId
	if (source.value === 'group' && selected.join('\n') === reviewInput.value) return
	review.value = null
	groupAddresses.value = selected
	source.value = 'group'
}

function clearGroup() {
	if (locked.value) return
	if (source.value === 'group') review.value = null
	groupAddresses.value = []
}

function dropAddress(address: string) {
	if (locked.value || source.value !== 'group' || !groupAddresses.value.includes(address)) return
	review.value = null
	groupAddresses.value = groupAddresses.value.filter(item => item !== address)
	if (!groupAddresses.value.length) clearGroup()
}

function groupsChanged(removedFrom: number) {
	historyGroups.value = []
	historyRevision.value++
	void quickGroups.value?.refresh()
	// Never silently substitute rows from another source after a removal.
	if (removedFrom && pickedGroup.value === removedFrom) clearGroup()
}

watch(locked, value => emit('busy', value), { flush: 'sync' })
watch(
	() => props.amanda,
	() => {
		if (source.value === 'group' || source.value === 'manual') source.value = 'sheet'
		addresses.value = ''
		groupAddresses.value = []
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

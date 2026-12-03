<template>
	<n-card size="small" title="群发收件人">
		<n-radio-group v-model:value="source" :disabled="locked" aria-label="群发收件人来源">
			<n-space>
				<n-radio value="customer">从客户开发选择</n-radio>
				<n-radio value="manual">手动输入邮箱</n-radio>
			</n-space>
		</n-radio-group>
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
			v-if="source === 'manual' || selection"
			:key="source"
			:batch-id="source === 'customer' ? (selection?.batchId ?? 0) : 0"
			:company-ids="source === 'customer' ? (selection?.companyIds ?? emptyIds) : emptyIds"
			:companies="selection?.companies ?? emptyCompanies"
			:manual-recipients="source === 'manual' ? addresses : undefined"
			:disabled="campaignBusy || campaignLocked || !!review?.campaign"
			separate-campaign
			@busy="previewBusy = $event"
			@review="review = $event" />
	</n-card>
	<bulk-mail-campaign
		:review-id="readyReview?.id"
		:disabled="previewBusy"
		:existing-receipt="review?.campaign"
		@busy="campaignBusy = $event"
		@locked="campaignLocked = $event"
		@queued="saveReceipt" />
	<bulk-recipient-picker v-model:show="pickerOpen" :selection="selection" @confirm="choose" />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { BulkMailCampaignReceipt, BulkMailReview } from '@/api/modules/bulk-mail-preview'
import type { BatchCompany } from '@/types/customer-batches'
import BulkMailCampaign from '@/views/outreach/sourcing/BulkMailCampaign.vue'
import BulkMailPreview from '@/views/outreach/sourcing/BulkMailPreview.vue'
import BulkRecipientPicker from './BulkRecipientPicker.vue'

type CustomerSelection = {
	batchId: number
	batchName: string
	companyIds: number[]
	companies?: BatchCompany[]
}
const emit = defineEmits<{ busy: [value: boolean] }>()
const source = ref<'customer' | 'manual'>('customer')
const selection = ref<CustomerSelection | null>(null)
const addresses = ref('')
const pickerOpen = ref(false)
const previewBusy = ref(false)
const campaignBusy = ref(false)
const campaignLocked = ref(false)
const review = ref<BulkMailReview | null>(null)
const emptyIds: number[] = []
const emptyCompanies: BatchCompany[] = []
const locked = computed(() => previewBusy.value || campaignBusy.value || campaignLocked.value)
const selectedCustomers = computed(() => {
	const current = selection.value
	if (!current) return []
	const names = new Map(current.companies?.map(company => [company.id, company.name]))
	return current.companyIds.map(id => ({ id, name: names.get(id) || `公司 #${id}` }))
})
const readyReview = computed(() =>
	review.value?.snapshot.rows.some(row => row.status === 'eligible') ? review.value : null
)

watch(locked, value => emit('busy', value), { flush: 'sync' })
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

function saveReceipt(receipt: BulkMailCampaignReceipt) {
	if (review.value) review.value.campaign = receipt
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

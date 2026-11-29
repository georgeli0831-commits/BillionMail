<template>
	<n-card title="公司与渠道资料" size="small">
		<n-space vertical :size="12">
			<strong>{{ detail.company.name }}</strong
			><span class="break-all">{{ detail.company.domain || '未登记公司域名' }}</span>
			<n-space
				><n-tag>候选公司 #{{ detail.company.id }}</n-tag
				><n-tag>阶段：{{ statusLabel[detail.company.status] || '待核对' }}</n-tag
				><n-tag
					v-if="detail.company.domain_suppressed || detail.company.status === 'excluded'"
					type="error"
					>公司禁止联系</n-tag
				></n-space
			>
			<n-flex
				><n-button :disabled="busy" @click="companyOpen = true">查看原版公司详情</n-button
				><n-button :disabled="busy" @click="emit('edit')">编辑人工资料</n-button></n-flex
			>
			<n-divider />
			<n-tag>人工登记 · 平台未核验</n-tag>
			<div class="reference">
				账户参考：{{ detail.identity.account_ref }}<br />用户标识 / BSUID：{{
					detail.identity.user_id
				}}<br />电话：{{ detail.identity.phone || '未登记（允许为空）' }}<br />身份版本：v{{
					detail.identity.version
				}}
			</div>
			<p v-if="detail.identity.notes" class="reference">{{ detail.identity.notes }}</p>
			<n-alert type="info"
				>邮箱有效、公司入库、保留电话号码或点击 wa.me 均不代表 WhatsApp 营销同意。官方 24
				小时窗口：未接通，窗口未知。</n-alert
			>
			<n-divider>WhatsApp 渠道许可</n-divider>
			<n-tag :type="detail.identity.consent_status === 'opted_out' ? 'error' : 'default'">{{
				consentLabels[detail.identity.consent_status]
			}}</n-tag>
			<div class="reference">
				来源：{{ detail.identity.consent_source || '未登记' }}<br />发生时间：{{
					timeText(detail.identity.consent_at)
				}}<br />登记人：{{ detail.identity.consent_declared_by || '未登记' }}
			</div>
			<n-alert v-if="detail.identity.consent_status === 'opted_out'" type="warning"
				>该身份已退出。本期不支持恢复许可，仍可保留历史记录和待办。</n-alert
			>
			<n-form v-else label-placement="top" @submit.prevent>
				<n-form-item label="登记状态（许可由业主核对）"
					><n-select
						v-model:value="consent.status"
						:options="consentOptions"
						:disabled="busy"
						aria-label="WhatsApp 许可登记状态"
				/></n-form-item>
				<n-form-item label="实际许可 / 退出来源"
					><n-input
						v-model:value="consent.source"
						type="textarea"
						:maxlength="1000"
						:disabled="busy"
						placeholder="填写对方明确许可或退出的依据及来源"
						aria-label="WhatsApp 许可来源"
				/></n-form-item>
				<n-form-item label="发生时间（本机时区输入，保存为 UTC）"
					><n-date-picker
						v-model:value="consentTime"
						type="datetime"
						clearable
						:disabled="busy"
						aria-label="WhatsApp 许可发生时间"
				/></n-form-item>
				<n-popconfirm @positive-click="saveConsent"
					><template #trigger
						><n-button type="primary" :disabled="!canConsent" :loading="busy"
							>保存渠道许可</n-button
						></template
					>{{
						consent.status === 'opted_out'
							? '确认登记退出？本期不能恢复。'
							: '确认已核对许可来源与发生时间？此操作不会发送消息。'
					}}</n-popconfirm
				>
			</n-form>
			<n-divider>本渠道禁止联系</n-divider>
			<n-alert v-if="detail.identity.blocked" type="error"
				>已禁止联系：{{ detail.identity.block_reason }}。本期无解除入口。</n-alert
			>
			<template v-else
				><n-input
					v-model:value="reason"
					type="textarea"
					:maxlength="500"
					:disabled="busy"
					placeholder="填写禁止联系的理由"
					aria-label="WhatsApp 禁止联系理由" /><n-popconfirm @positive-click="block"
					><template #trigger
						><n-button type="error" :disabled="busy || !reason.trim()" :loading="busy"
							>加入本渠道禁联</n-button
						></template
					>确认阻止该 WhatsApp
					身份的外发草稿？本期不支持解除，历史记录和待办可继续保存。</n-popconfirm
				></template
			>
		</n-space>
	</n-card>
	<company-detail
		:id="detail.company.id"
		v-model:show="companyOpen"
		:strategies="[]"
		@changed="emit('refresh')" />
</template>
<script setup lang="ts">
import type { ConsentInput, WhatsAppDetail, WorkspaceWriter } from '@/types/whatsapp'
import { statusLabel, timeText } from '@/views/outreach/sourcing/state'
import CompanyDetail from '@/views/outreach/sourcing/CompanyDetail.vue'
import { consentLabels, secondsFromMillis } from './state'
const props = defineProps<{
	detail: WhatsAppDetail
	busy: boolean
	write: WorkspaceWriter
}>()
const emit = defineEmits<{ edit: []; refresh: [] }>()
const companyOpen = ref(false),
	reason = ref(''),
	consentTime = ref<number | null>(null)
const consent = ref<ConsentInput>({ status: 'unknown', source: '', at: 0 })
const consentOptions = computed(() =>
	Object.entries(consentLabels).map(([value, label]) => ({
		value,
		label,
		disabled: props.detail.identity.blocked && value === 'opted_in',
	}))
)
const canConsent = computed(
	() =>
		!props.busy &&
		props.detail.identity.consent_status !== 'opted_out' &&
		!!consent.value.source.trim() &&
		!!consentTime.value
)
watch(
	() => props.detail.identity.id,
	() => {
		reason.value = ''
		consent.value = { status: 'unknown', source: '', at: 0 }
		consentTime.value = null
		companyOpen.value = false
	}
)
async function saveConsent() {
	if (!canConsent.value) return
	if (
		await props.write({
			action: 'consent',
			consent: {
				status: consent.value.status,
				source: consent.value.source.trim(),
				at: secondsFromMillis(consentTime.value),
			},
		})
	) {
		consent.value.source = ''
		consentTime.value = null
	}
}
async function block() {
	if (
		!props.busy &&
		reason.value.trim() &&
		(await props.write({ action: 'block', reason: reason.value.trim() }))
	)
		reason.value = ''
}
</script>
<style scoped>
.reference {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
</style>

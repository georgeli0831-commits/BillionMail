<template>
	<n-drawer v-model:show="show" width="min(900px, 100vw)" :mask-closable="!saving">
		<n-drawer-content :title="detail?.company.name || '公司详情'" closable>
			<n-spin :show="loading">
				<n-alert v-if="failed" type="error" class="mb-16px" role="alert"
					>读取或操作失败。请刷新核对版本后重试；记录不会自动入库或发信。</n-alert
				>
				<n-flex class="mb-16px"
					><n-button :loading="loading" @click="load">刷新</n-button
					><n-button v-if="detail" :disabled="saving" @click="editing = true">修改公司信息</n-button
					><n-button v-if="detail && aiCenter.aiEnabled && !textOnlyWhatsAppLinks" :disabled="saving" @click="openAssessment"
						>客户研判</n-button
					><n-tag v-if="detail"
						>{{ statusLabel[detail.company.status] }} · v{{ detail.company.version }}</n-tag
					></n-flex
				>
				<template v-if="detail">
					<company-information :company="detail.company" :strategy="enteredStrategy" />
					<n-tabs type="line" animated>
						<n-tab-pane name="evidence" tab="事实与证据">
							<evidence-list :evidence="detail.evidence" :text-only-whats-app-links="textOnlyWhatsAppLinks" />
							<n-divider>补充证据</n-divider
							><evidence-form
								:company-id="id"
								:version="detail.company.version"
								:evidence="detail.evidence"
								@saved="changed" />
						</n-tab-pane>
						<n-tab-pane name="contacts" tab="联系人与验证">
							<n-empty
								v-if="!listedContacts.length"
								description="暂无有来源的邮箱；保留公司候选即可" />
							<p v-if="archivedContacts" class="mb-12px">
								另有 {{ archivedContacts }} 个重复联系人已在“客户资料审查”中归档，此处不显示；原记录未修改，可在审查页撤销。
							</p>
							<n-card
								v-for="contact in listedContacts"
								:key="contact.id"
								size="small"
								class="mb-12px"
								:title="contact.email">
								<n-space
									><n-tag :type="contact.verification_status === 'valid' ? 'success' : 'warning'">{{
										verificationLabel[contact.verification_status]
									}}</n-tag
									><n-tag v-if="contact.suppressed" type="error">禁止联系</n-tag></n-space
								>
								<p>
									{{
										[contact.name, contact.role].filter(Boolean).join(' · ') || '未提供姓名 / 角色'
									}}
								</p>
								<a
									v-if="safeSource(contact.email_source_url) && (!textOnlyWhatsAppLinks || sourceReferenceURL(contact.email_source_url))"
									:href="safeSource(contact.email_source_url)"
									target="_blank"
									rel="noopener noreferrer"
									>邮箱来源</a
								>
								<span v-else-if="textOnlyWhatsAppLinks && contact.email_source_url">来源地址（仅文本）：{{ contact.email_source_url }}</span>
								<p>
									验证来源：{{ contact.checker || '未提供' }} · {{ timeText(contact.checked_at) }}
								</p>
							</n-card>
							<n-divider>新增有来源的联系人</n-divider
							><contact-form :company-id="id" :version="detail.company.version" @saved="changed" />
						</n-tab-pane>
						<n-tab-pane name="review" tab="审核与入库">
							<n-alert type="info" class="mb-16px"
								>入库时会再次检查：采购企业身份、来源和有效性、禁止联系名单、联系人分组及原版退订状态。原版已退订联系人不会重新启用。确认只创建联系人和潜客记录，不发送邮件。</n-alert
							>
							<p>
								企业身份：{{
									roleOptions.find(item => item.value === detail?.company.entity_role)?.label
								}}；策略 v{{ detail.company.strategy_version }}；目标分组 #{{
									enteredStrategy?.config.group_id || '不可用'
								}}
							</p>
							<n-select
								v-model:value="contactID"
								:options="
									listedContacts.map(contact => ({
										label: `${contact.email} · ${verificationLabel[contact.verification_status]}${contact.suppressed ? ' · 禁止联系' : ''}`,
										value: contact.id,
										disabled:
											contact.verification_status !== 'valid' ||
											contact.suppressed ||
											!contact.email_source_url,
									}))
								"
								placeholder="选择已验证、有来源且未被禁止联系的邮箱"
								aria-label="确认入库联系人" />
							<n-checkbox v-model:checked="confirmed" class="my-16px"
								>我已核对企业身份、邮箱来源及入库分组</n-checkbox
							>
							<n-popconfirm @positive-click="approve"
								><template #trigger
									><n-button type="primary" :loading="saving" :disabled="!canApprove"
										>确认入库</n-button
									></template
								>确认将此联系人加入策略分组并建立潜客？不会发送邮件。</n-popconfirm
							>
							<n-divider>排除公司</n-divider
							><n-input
								v-model:value="reason"
								type="textarea"
								:maxlength="500"
								placeholder="填写排除理由，保留证据"
								aria-label="公司排除理由"
								class="mb-12px" /><n-popconfirm @positive-click="exclude"
								><template #trigger
									><n-button
										type="error"
										:loading="saving"
										:disabled="
											!reason.trim() ||
											detail.company.status === 'approved' ||
											detail.company.status === 'excluded'
										"
										>确认排除</n-button
									></template
								>保留资料并标记排除，不会删除。</n-popconfirm
							>
							<n-alert v-if="detail.company.exclusion_reason" type="warning" class="mt-16px"
								>排除理由：{{ detail.company.exclusion_reason }}</n-alert
							>
						</n-tab-pane>
						<n-tab-pane name="provenance" tab="导入来源"
							><import-provenance :batches="detail.import_batches || []"
						/></n-tab-pane>
						<n-tab-pane name="duplicates" tab="合并建议">
							<n-alert type="info" class="mb-16px"
								>同域名或同名称可能是母子公司、加盟店或不同法律实体。这里仅提示相似项，不会自动合并。</n-alert
							>
							<p v-if="detail.merge_suggestions_truncated">
								共 {{ detail.merge_suggestions_total }} 项建议，当前仅展示最近 100 项。
							</p>
							<n-empty v-if="!detail.merge_suggestions.length" description="暂无合并建议" />
							<n-card
								v-for="item in detail.merge_suggestions"
								:key="item.id"
								size="small"
								class="mb-12px"
								>候选 #{{ item.company_id === id ? item.other_id : item.company_id }} ·
								{{ mergeReason[item.reason] || '名称或域名相似' }} ·
								{{ mergeStatus[item.status] || '待核实' }}</n-card
							>
						</n-tab-pane>
					</n-tabs>
				</template>
			</n-spin>
		</n-drawer-content>
	</n-drawer>
	<company-editor
		v-model:show="editing"
		:initial="detail?.company || null"
		:strategies="strategies"
		@saved="changed" />
</template>
<script setup lang="ts">
import type { CompanyDetail, Strategy } from '@/types/sourcing'
import useAICenterStore from '@/store/modules/ai-center'
import { sourceReferenceURL } from '@/views/whatsapp/acquisition/filter-state'
import { getCompany, getStrategy, approveCompany, excludeCompany } from '@/api/modules/sourcing'
import {
	roleOptions,
	statusLabel,
	verificationLabel,
	safeSource,
	timeText,
	writeIntent,
	type Intent,
} from './state'
import CompanyEditor from './CompanyEditor.vue'
import EvidenceForm from './EvidenceForm.vue'
import EvidenceList from './EvidenceList.vue'
import CompanyInformation from './CompanyInformation.vue'
import ImportProvenance from './ImportProvenance.vue'
import ContactForm from './ContactForm.vue'
const aiCenter = useAICenterStore(),
	router = useRouter()
function openAssessment() {
	if (!detail.value || !aiCenter.aiEnabled) return
	show.value = false
	router.push({
		name: 'SourcingAssessment',
		query: { company_id: detail.value.company.id, strategy_id: detail.value.company.strategy_id },
	})
}
const props = defineProps<{ id: number; strategies: Strategy[]; textOnlyWhatsAppLinks?: boolean }>(),
	show = defineModel<boolean>('show', { default: false }),
	emit = defineEmits<{ changed: [] }>()
const detail = ref<CompanyDetail | null>(null),
	enteredStrategy = ref<Strategy | null>(null),
	loading = ref(false),
	failed = ref(false),
	saving = ref(false),
	editing = ref(false),
	contactID = ref<number | null>(null),
	confirmed = ref(false),
	reason = ref('')
let sequence = 0,
	intent: Intent | null = null
const mergeReason: Record<string, string> = {
	same_domain: '同域名',
	same_name_state: '同名称与州 / 省',
	same_normalized_name_and_state: '同名称与州 / 省',
}
const mergeStatus: Record<string, string> = {
	open: '待核实',
	merged: '已合并',
	kept_apart: '确认不同实体',
}
// Duplicates archived by the customer audit stay in the data but are not listed.
const listedContacts = computed(() => (detail.value?.contacts ?? []).filter(contact => !contact.audit_archived))
const archivedContacts = computed(() => (detail.value?.contacts.length ?? 0) - listedContacts.value.length)
const canApprove = computed(
	() =>
		detail.value &&
		detail.value.company.entity_role === 'buyer' &&
		!detail.value.company.domain_suppressed &&
		!['approved', 'excluded'].includes(detail.value.company.status) &&
		contactID.value &&
		confirmed.value &&
		enteredStrategy.value
)
watch([show, () => props.id], () => {
	if (show.value) {
		contactID.value = null
		confirmed.value = false
		reason.value = ''
		intent = null
		load()
	} else sequence++
})
async function load() {
	const current = ++sequence
	detail.value = null
	enteredStrategy.value = null
	loading.value = true
	failed.value = false
	try {
		const data = await getCompany(props.id)
		const strategy = await getStrategy(data.company.strategy_id, data.company.strategy_version)
		if (current === sequence) {
			detail.value = data
			enteredStrategy.value = strategy
		}
	} catch {
		if (current === sequence) {
			failed.value = true
			detail.value = null
			enteredStrategy.value = null
		}
	} finally {
		if (current === sequence) loading.value = false
	}
}
async function changed() {
	await load()
	emit('changed')
}
async function approve() {
	if (!detail.value || !canApprove.value || !contactID.value || saving.value) return
	const data = {
		id: props.id,
		version: detail.value.company.version,
		contact_id: contactID.value,
		confirm: true as const,
	}
	intent = writeIntent(intent, data)
	saving.value = true
	failed.value = false
	try {
		await approveCompany({ ...data, idempotency_key: intent.key })
		confirmed.value = false
		await changed()
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
async function exclude() {
	if (!detail.value || !reason.value.trim() || saving.value) return
	const data = { id: props.id, version: detail.value.company.version, reason: reason.value.trim() }
	intent = writeIntent(intent, data)
	saving.value = true
	failed.value = false
	try {
		await excludeCompany({ ...data, idempotency_key: intent.key })
		reason.value = ''
		await changed()
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

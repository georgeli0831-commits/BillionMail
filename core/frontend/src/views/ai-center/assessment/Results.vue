<template>
	<n-card title="公司研判结果" class="mb-16px">
		<n-alert type="info" class="mb-16px"
			>食品业务匹配、采购信号、证据可信度分别展示；未知不等于零分，没有自动合成的总分。证据可信度不代表邮箱已验证。新增邮箱一律为未验证，仍需人工核实和审批。</n-alert
		>
		<n-empty
			v-if="!companies.length"
			description="暂无已保存结果。任务进行中时请等待刷新；终止任务可重新读取已完成步骤。" />
		<n-card
			v-for="item in companies"
			:key="item.company_id"
			:title="item.name"
			class="mb-16px"
			size="small">
			<template #header-extra
				><n-button text type="primary" @click="open(item.company_id)"
					>查看证据与联系人</n-button
				></template
			>
			<n-space
				><n-tag :type="item.screening.excluded ? 'error' : 'info'">{{
					aiStatusLabel[item.status] || '待核实'
				}}</n-tag>
				<span
					>公司 #{{ item.company_id }} · 研究前 v{{ item.company_version }} → 结果 v{{
						item.result_version
					}}</span
				></n-space
			>
			<n-alert v-if="item.screening.excluded" type="warning" class="my-12px"
				>已排除：{{ item.screening.exclusion_reason || '请核实候选资料' }}</n-alert
			>
			<n-alert v-if="item.error_code" type="warning" class="my-12px">
				{{ assessmentGuidance(item.error_code) }}
				<router-link
					v-if="
						!textOnlyWhatsAppLinks &&
						!item.screening.excluded &&
						reviewCompany(item.company_id, reviewStrategy)
					"
					:to="reviewCompany(item.company_id, reviewStrategy)!"
					target="_blank"
					rel="noopener noreferrer"
					>单独核对这家公司（仅打开表单）</router-link
				>
			</n-alert>
			<output-diagnostic
				v-if="item.error_code === 'MODEL_OUTPUT_INVALID'"
				:reason="item.output_error_reason" />
			<output-warnings
				:warnings="item.output_warnings"
				:retained="item.status === 'partial' && item.error_code === 'MODEL_OUTPUT_PARTIAL'" />
			<p v-if="item.error_code === 'MODEL_NO_USABLE_FINDINGS'">
				本次模型回复没有可采纳的非未知结论；不代表公司不存在或已具备开发资格。
			</p>
			<p>
				尝试网页 {{ item.pages_used }}；来源与研究上下文未变化而跳过重复调用
				{{ item.unchanged_pages }} 页。
			</p>
			<n-alert v-if="item.details_truncated" type="warning" class="mb-12px"
				>结果为摘要，部分引文和链接已缩短；完整引文、链接及证据请查看公司详情。</n-alert
			>
			<n-alert v-if="item.status === 'filtered_out'" type="warning" class="mb-12px">{{
				item.pages_used === 0
					? '已知条件不匹配，已跳过网页研究，未消耗网页或模型额度。'
					: '研究过程中发现条件不匹配，已停止后续研究；此前尝试仍计入任务额度。'
			}}</n-alert>
			<filter-result
				:result="item.filter_result"
				:text-only-whats-app-links="textOnlyWhatsAppLinks" />
			<n-divider>三项独立研判维度</n-divider>
			<div class="score-grid">
				<score-card title="食品业务匹配" :score="item.screening.food_fit" />
				<score-card title="采购信号" :score="item.screening.purchase_signal" />
				<score-card title="证据可信度" :score="item.screening.evidence_confidence" />
			</div>
			<n-collapse class="mt-12px"
				><n-collapse-item
					:title="`本次发现与来源（${item.findings?.length || 0}）`"
					name="findings">
					<n-empty
						v-if="!item.findings?.length"
						description="本次没有新增可引用资料，既有证据见公司详情" />
					<n-card
						v-for="(finding, index) in item.findings"
						:key="`${finding.field}-${index}`"
						size="small"
						class="mb-12px">
						<n-space
							><strong>{{ findingLabel[finding.field] || finding.field }}</strong>
							<n-tag size="small" :type="finding.label === 'fact' ? 'success' : 'warning'">{{
								finding.label === 'fact'
									? '有来源事实'
									: finding.label === 'inference'
										? '推断 · 需复核'
										: '未知'
							}}</n-tag></n-space
						>
						<p>{{ finding.value || '未知' }}</p>
						<n-space
							v-if="textOnlyWhatsAppLinks && ['phone', 'whatsapp_url'].includes(finding.field)"
							><n-tag type="warning">未平台核验 · WhatsApp 许可未知</n-tag
							><n-button @click="copy(finding.value)">复制资料原值</n-button></n-space
						>
						<blockquote v-if="finding.quote" class="finding-quote">{{ finding.quote }}</blockquote>
						<a
							v-if="
								safeSource(finding.source_url) &&
								(!textOnlyWhatsAppLinks || sourceReferenceURL(finding.source_url))
							"
							:href="safeSource(finding.source_url)"
							target="_blank"
							rel="noopener noreferrer"
							>查看原文来源</a
						>
						<p
							v-if="
								textOnlyWhatsAppLinks &&
								finding.source_url &&
								!sourceReferenceURL(finding.source_url)
							"
							class="break-all">
							原始引用地址（仅文本）：{{ finding.source_url }}
						</p>
						<p>
							检索时间：{{ timeText(finding.retrieved_at) }} · 证据 #{{
								finding.evidence_id || '未写入'
							}}<span v-if="finding.basis_evidence_ids?.length">
								· 推断依据 {{ finding.basis_evidence_ids.map(id => `#${id}`).join('、') }}</span
							>
						</p>
					</n-card>
				</n-collapse-item></n-collapse
			>
		</n-card>
	</n-card>
	<p v-if="copyResult" role="status">{{ copyResult }}</p>
	<company-detail
		:id="selectedID"
		v-model:show="showDetail"
		:strategies="[]"
		:text-only-whats-app-links="textOnlyWhatsAppLinks"
		@changed="emit('changed')" />
</template>
<script setup lang="ts">
import type { AICompanyResult } from '@/types/sourcing-ai'
import CompanyDetail from '@/views/outreach/sourcing/CompanyDetail.vue'
import { safeSource, timeText } from '@/views/outreach/sourcing/state'
import { aiStatusLabel, findingLabel } from './state'
import ScoreCard from './ScoreCard.vue'
import { assessmentGuidance, reviewCompany } from './recovery'
import FilterResult from './FilterResult.vue'
import OutputDiagnostic from './OutputDiagnostic.vue'
import OutputWarnings from './OutputWarnings.vue'
import { sourceReferenceURL } from '@/views/whatsapp/acquisition/filter-state'
withDefaults(
	defineProps<{
		companies: AICompanyResult[]
		reviewStrategy: number
		textOnlyWhatsAppLinks?: boolean
	}>(),
	{
		textOnlyWhatsAppLinks: false,
	}
)
const copyResult = ref('')
async function copy(value: string) {
	try {
		await navigator.clipboard.writeText(value)
		copyResult.value = '已复制资料原值，未创建身份或取得许可。'
	} catch {
		copyResult.value = '复制失败，可手动选择纯文本复制。'
	}
}
const emit = defineEmits<{ changed: [] }>()
const selectedID = ref(0),
	showDetail = ref(false)
function open(id: number) {
	selectedID.value = id
	showDetail.value = true
}
</script>
<style scoped>
.score-grid {
	display: grid;
	grid-template-columns: repeat(3, minmax(0, 1fr));
	gap: 12px;
}
.finding-quote {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
	border-left: 3px solid var(--color-border-1);
	margin: 12px 0;
	padding-left: 12px;
}
@media (max-width: 800px) {
	.score-grid {
		grid-template-columns: 1fr;
	}
}
</style>

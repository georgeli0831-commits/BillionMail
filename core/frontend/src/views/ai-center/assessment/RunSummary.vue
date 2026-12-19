<template>
	<n-card title="任务进度与额度" class="mb-16px">
		<n-space class="mb-12px">
			<n-tag :type="run.status === 'success' ? 'success' : 'info'">{{
				aiStatusLabel[run.status] || '状态待核实'
			}}</n-tag>
			<n-tag>{{
				run.execution_mode === 'rules_only' ? '本地规则筛选 · 无模型调用' : 'AI 网页研究'
			}}</n-tag>
			<span>策略 #{{ run.strategy_id }} · v{{ run.strategy_version }}</span>
			<n-tag v-if="run.target_channel === 'whatsapp'">目标：WhatsApp 公开资料（未平台核验）</n-tag>
		</n-space>
		<p class="break-all">任务编号：{{ run.id }} · 版本 {{ run.version }}</p>
		<n-progress type="line" :percentage="percent" :show-indicator="false" />
		<p>
			已处理 {{ run.completed }} / {{ run.total }} 家 ·
			{{ polling ? '正在自动刷新' : '当前保存状态' }} · {{ timeText(run.updated_at) }}
		</p>
		<n-descriptions :column="2" bordered label-placement="top">
			<n-descriptions-item label="网页尝试"
				>{{ run.budget.pages }} / {{ run.budget.max_pages }}</n-descriptions-item
			>
			<n-descriptions-item label="HTTP 请求尝试（含 robots / 跳转）"
				>{{ run.budget.http_requests }} / {{ run.budget.max_http_requests }}</n-descriptions-item
			>
			<n-descriptions-item label="模型调用"
				>{{ run.budget.model_calls }} / {{ run.budget.max_model_calls }}</n-descriptions-item
			>
			<n-descriptions-item label="保守 token 预留"
				>{{ run.budget.reserved_tokens }} / {{ run.budget.max_tokens }}</n-descriptions-item
			>
			<n-descriptions-item label="供应商报告 token"
				>输入 {{ run.budget.reported_input_tokens }} / 输出
				{{ run.budget.reported_output_tokens }} / 合计
				{{ run.budget.reported_total_tokens }}</n-descriptions-item
			>
			<n-descriptions-item label="本次模型">{{
				run.execution_mode === 'rules_only'
					? '不使用模型'
					: `${run.supplier_name} · ${run.model_id}`
			}}</n-descriptions-item>
		</n-descriptions>
		<p>
			token
			预留按输入字节和输出上限保守计算；供应商报告量另列。这不是所有模型通用的计费保证，也不是美元费用上限。
		</p>
		<n-alert v-if="run.budget.usage_uncertain" type="warning" class="mb-12px"
			>模型用量未能完整确认，后续调用已停止。请核对供应商账单和任务结果。</n-alert
		>
		<n-alert v-if="run.error_code" type="warning" class="mb-12px">
			{{ assessmentGuidance(run.error_code) }}
			<router-link v-if="settings" :to="settings.to">{{ settings.label }}</router-link>
		</n-alert>
		<output-diagnostic
			v-if="run.error_code === 'MODEL_OUTPUT_INVALID'"
			:reason="run.output_error_reason" />
		<n-alert v-if="run.error_code === 'MODEL_OUTPUT_PARTIAL'" type="warning" class="mb-12px">
			部分模型条目被丢弃，合格结论已保留。请在公司结果查看字段与校验原因；任务未标为全部成功。
		</n-alert>
		<n-alert v-if="run.error_code === 'MODEL_NO_USABLE_FINDINGS'" type="warning" class="mb-12px">
			模型回复为空或没有可采纳的非未知结论，任务未标为业务成功。不会自动再次调用。
		</n-alert>
		<n-alert v-if="run.status === 'interrupted'" type="warning" class="mb-12px"
			>执行已中断，不会自动重跑或再次消耗额度。请查看已完成结果后决定是否新建任务。</n-alert
		>
		<n-popconfirm v-if="!terminalStatuses.has(run.status)" @positive-click="emit('cancel')">
			<template #trigger
				><n-button type="warning" :loading="busy" :disabled="busy || run.status === 'cancelling'"
					>取消任务</n-button
				></template
			>
			停止后续抓取及模型调用；已经完成并留有审计的证据会保留。
		</n-popconfirm>
		<n-collapse class="mt-16px"
			><n-collapse-item title="查看本次关键词与筛选参数快照" name="filters"
				><filter-snapshot :filters="run.filters" /></n-collapse-item
		></n-collapse>
	</n-card>
</template>
<script setup lang="ts">
import type { AIRun } from '@/types/sourcing-ai'
import { timeText } from '@/views/outreach/sourcing/state'
import { aiStatusLabel, terminalStatuses } from './state'
import FilterSnapshot from '../research/FilterSnapshot.vue'
import OutputDiagnostic from './OutputDiagnostic.vue'
import { assessmentGuidance, assessmentSettings } from './recovery'
const props = defineProps<{ run: AIRun; busy: boolean; polling: boolean }>()
const emit = defineEmits<{ cancel: [] }>()
const settings = computed(() => assessmentSettings(props.run.error_code))
const percent = computed(() =>
	props.run.total > 0 ? Math.min(100, Math.round((props.run.completed * 100) / props.run.total)) : 0
)
</script>

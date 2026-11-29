<template>
	<n-card title="关键词与参数的实际筛选结果" size="small" class="my-16px">
		<n-space>
			<n-tag
				:type="
					result.classification === 'matched'
						? 'success'
						: result.classification === 'excluded'
							? 'error'
							: 'warning'
				"
				>{{ labels[result.classification] || '待核实' }}</n-tag
			>
			<span>有来源证据完整度 {{ result.evidence_completeness }}%</span>
		</n-space>
		<p>
			按已录入资料逐项匹配。AI
			推断不会替换严格参数的记录值，三项研判评分也不能覆盖未匹配或未知的条件。
		</p>
		<n-alert v-if="result.classification === 'unknown'" type="warning" class="mb-12px"
			>资料不足或部分条件待核实；可继续在额度内补充证据，目前不能认定符合条件，也不会自动入库。</n-alert
		>
		<n-alert v-if="result.corpus_truncated" type="warning" class="mb-12px"
			>可搜索文本达到长度上限，未出现的词不能视为不存在；请查看对应条件和公司完整证据。</n-alert
		>
		<p>已执行：{{ result.applied.map(fieldLabel).join('、') || '无' }}</p>
		<n-alert v-if="result.unsupported.length" type="warning" class="mb-12px"
			>此来源不支持，未执行：{{ result.unsupported.map(fieldLabel).join('、') }}</n-alert
		>
		<n-collapse
			><n-collapse-item :title="`逐项条件与来源（${result.conditions.length}）`" name="conditions">
				<channel-conditions
					v-if="textOnlyWhatsAppLinks"
					:conditions="result.conditions" /><condition-evidence
					v-else
					:conditions="result.conditions" /> </n-collapse-item
		></n-collapse>
	</n-card>
</template>
<script setup lang="ts">
import type { AIFilterResult } from '@/types/sourcing-ai'
import ConditionEvidence from '../research/ConditionEvidence.vue'
import { fieldLabel } from '../research/state'
import ChannelConditions from '@/views/whatsapp/acquisition/Conditions.vue'
withDefaults(defineProps<{ result: AIFilterResult; textOnlyWhatsAppLinks?: boolean }>(), {
	textOnlyWhatsAppLinks: false,
})
const labels: Record<string, string> = {
	matched: '严格条件匹配 · 仍需审核',
	unknown: '待核实 · 尚未证实匹配',
	failed: '已知条件不匹配',
	excluded: '已排除 · 不应联系',
}
</script>

<template>
	<n-card v-for="(condition, index) in conditions" :key="index" size="small" class="mb-12px">
		<n-flex align="center"
			><strong>{{ fieldLabel(condition.field) }}</strong
			><n-tag
				size="small"
				:type="
					condition.status === 'matched'
						? 'success'
						: condition.status === 'failed'
							? 'default'
							: 'warning'
				"
				>{{ conditionLabels[condition.status] || '待核实' }}</n-tag
			></n-flex
		>
		<p v-if="condition.term">筛选词：{{ condition.term }}</p>
		<p>记录值：{{ condition.actual || '未知 / 未提供' }}</p>
		<p>{{ condition.reason || '来源尚未提供说明' }}</p>
		<p class="text-secondary">
			{{ evidenceLabels[condition.evidence_status] || '来源未知'
			}}<span v-if="condition.source_field"> · {{ fieldLabel(condition.source_field) }}</span>
		</p>
		<n-empty
			v-if="!condition.evidence.length"
			size="small"
			:description="
				condition.evidence_status === 'recorded'
					? '依据运行时保存的系统记录；具体引用与原值见联系方式及人工身份快照'
					: '暂无对应来源，保留为待核实信息'
			" />
		<div
			v-for="(source, sourceIndex) in condition.evidence"
			:key="sourceIndex"
			class="source-record">
			<a
				v-if="safeSource(source.source_url)"
				:href="safeSource(source.source_url)"
				target="_blank"
				rel="noopener noreferrer"
				>{{ source.source_url }}</a
			>
			<span v-if="source.import_batch_id"
				>导入批次 #{{ source.import_batch_id }} · 客户端声明行号 {{ source.import_row }}</span
			>
			<span v-if="source.id"> · 证据 #{{ source.id }}</span
			><span v-if="source.contact_id"> · 联系人 #{{ source.contact_id }}</span>
			<p>
				{{ source.retrieved_at ? `采集于 ${timeText(source.retrieved_at)}` : '采集时间未记录'
				}}<span v-if="source.recorded_at"> · 录入于 {{ timeText(source.recorded_at) }}</span>
			</p>
		</div>
	</n-card>
</template>
<script setup lang="ts">
import type { SearchCondition } from '@/types/sourcing-search'
import { safeSource, timeText } from '@/views/outreach/sourcing/state'
import { conditionLabels, evidenceLabels, fieldLabel } from './state'
defineProps<{ conditions: SearchCondition[] }>()
</script>
<style scoped>
.source-record {
	padding: 8px 0;
	border-top: 1px solid #ddd;
	overflow-wrap: anywhere;
}
.source-record p {
	margin: 4px 0 0;
}
</style>

<template>
	<n-empty v-if="!evidence.length" description="暂无证据，信息仍待核实" />
	<n-card
		v-for="item in evidence"
		:key="item.id"
		size="small"
		class="mb-12px"
		:title="`#${item.id} ${item.field}`">
		<n-tag
			size="small"
			:type="item.label === 'fact' ? 'success' : item.label === 'inference' ? 'warning' : 'default'"
			>{{ { fact: '事实', inference: '推断', unknown: '未知' }[item.label] }}</n-tag
		>
		<p class="break-words">{{ item.value || '未找到' }}</p>
		<blockquote class="break-words whitespace-pre-wrap">
			{{ item.excerpt || '未提供摘录' }}
		</blockquote>
		<a
			v-if="safeSource(item.source_url) && (!textOnlyWhatsAppLinks || sourceReferenceURL(item.source_url))"
			:href="safeSource(item.source_url)"
			target="_blank"
			rel="noopener noreferrer"
			>查看来源网页</a
		>
		<span v-else-if="textOnlyWhatsAppLinks && item.source_url">原始来源地址（仅文本）：{{ item.source_url }}</span>
		<span v-else-if="item.import_batch_id"
			>导入批次 #{{ item.import_batch_id }} · 客户端声明行号 {{ item.import_row }}</span
		><span v-else>来源待补齐</span>
		<p class="text-secondary">
			采集于 {{ timeText(item.retrieved_at)
			}}<span v-if="item.basis_evidence_ids.length">
				· 推断依据 {{ item.basis_evidence_ids.map(id => `#${id}`).join('、') }}</span
			>
		</p>
	</n-card>
</template>
<script setup lang="ts">
import type { Evidence } from '@/types/sourcing'
import { safeSource, timeText } from './state'
import { sourceReferenceURL } from '@/views/whatsapp/acquisition/filter-state'
defineProps<{ evidence: Evidence[]; textOnlyWhatsAppLinks?: boolean }>()
</script>

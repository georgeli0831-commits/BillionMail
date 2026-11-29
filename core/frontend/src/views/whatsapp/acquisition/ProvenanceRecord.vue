<template>
	<div class="provenance-record">
		<p><strong>原始记录值</strong>：{{ source.raw_value || '未提供' }}</p>
		<a
			v-if="sourceReferenceURL(source.source_url)"
			:href="sourceReferenceURL(source.source_url)"
			target="_blank"
			rel="noopener noreferrer"
			>{{ source.source_url }}</a
		>
		<span v-else-if="source.source_url"
			>来源记录地址：{{ source.source_url }}（不打开聊天链接）</span
		>
		<p v-if="source.quote" class="quote">原始引文：{{ source.quote }}</p>
		<p>
			{{ source.import_batch_id ? '文件声明采集时间' : '来源记录采集时间' }}：{{
				timeText(source.retrieved_at)
			}}
			· 录入：{{ timeText(source.created_at)
			}}<span v-if="source.evidence_id"> · 证据 #{{ source.evidence_id }}</span>
		</p>
		<p v-if="source.import_batch_id">
			导入批次 #{{ source.import_batch_id }} · 客户端声明行号 {{ source.import_row }} ·
			{{ source.import_source_name || '来源名称未记录'
			}}<span v-if="source.import_source_kind">（{{ source.import_source_kind }}）</span>
		</p>
		<p v-if="source.import_file_name">来源文件：{{ source.import_file_name }}</p>
		<p v-if="source.import_payload_sha256" class="text-secondary">
			规范行载荷 SHA-256：{{ source.import_payload_sha256 }}
		</p>
	</div>
</template>
<script setup lang="ts">
import type { ChannelProvenance } from '@/types/whatsapp-acquisition'
import { timeText } from '@/views/outreach/sourcing/state'
import { sourceReferenceURL } from './filter-state'
defineProps<{ source: ChannelProvenance }>()
</script>
<style scoped>
.provenance-record {
	padding: 10px 0;
	border-top: 1px solid var(--color-border-1);
	overflow-wrap: anywhere;
}
.quote {
	white-space: pre-wrap;
}
</style>

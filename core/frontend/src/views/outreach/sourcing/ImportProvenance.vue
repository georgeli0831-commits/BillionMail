<template>
	<n-empty v-if="!batches.length" description="此公司没有文件或 MCP 行导入批次" />
	<n-card
		v-for="batch in batches"
		:key="batch.id"
		size="small"
		class="mb-16px"
		:title="batch.batch_name || `批次 #${batch.id} · ${batch.source_name}`">
		<n-descriptions label-placement="top" :column="2" bordered>
			<n-descriptions-item label="进入方式">{{
				batch.source === 'browser_file' ? '浏览器本地文件解析' : 'MCP 规范行'
			}}</n-descriptions-item>
			<n-descriptions-item label="原始来源说明">{{ batch.source_name }}</n-descriptions-item>
			<n-descriptions-item label="数据类别">{{
				sourceNames[batch.source_kind] || batch.source_kind
			}}</n-descriptions-item>
			<n-descriptions-item label="源文件名（客户端声明）">{{
				batch.file_name || 'MCP 不接收原文件'
			}}</n-descriptions-item>
			<n-descriptions-item label="批次行数">{{ batch.row_count }}</n-descriptions-item>
			<n-descriptions-item label="采集时间">{{ timeText(batch.retrieved_at) }}</n-descriptions-item>
			<n-descriptions-item label="写入时间">{{ timeText(batch.created_at) }}</n-descriptions-item>
			<n-descriptions-item label="使用权利说明">{{ batch.terms_note }}</n-descriptions-item>
			<n-descriptions-item label="权利声明来源">{{
				batch.source === 'mcp_rows'
					? 'Agent 声明，不代表业主已确认数据权利'
					: '管理界面操作者声明，不代表系统已独立核验授权'
			}}</n-descriptions-item>
		</n-descriptions>
		<p class="break-all">
			客户端声明的文件 SHA256：{{ batch.client_declared_sha256 || '不适用（MCP 规范行）' }}
		</p>
		<p class="break-all">服务器规范数据 SHA256：{{ batch.canonical_payload_sha256 }}</p>
		<details>
			<summary>查看当时列映射</summary>
			<p v-for="(index, field) in batch.column_mapping" :key="field">
				{{ importFields.find(item => item.value === field)?.label || field }} ← 第
				{{ index + 1 }} 列：{{ batch.columns[index] }}
			</p>
		</details>
		<p class="text-secondary">
			原文件未上传。文件哈希和证据行号是客户端声明，服务器校验的是收到的规范行数据。
		</p>
	</n-card>
</template>
<script setup lang="ts">
import type { ImportBatch } from '@/types/sourcing'
import { importFields } from './import-fields'
import { timeText } from './state'
defineProps<{ batches: ImportBatch[] }>()
const sourceNames: Record<string, string> = {
	customs: '海关数据',
	open_data: '公开数据',
	trade_show: '展会名单',
	directory: '企业目录',
	vendor: '授权供应商',
	manual: '业主名单',
}
</script>

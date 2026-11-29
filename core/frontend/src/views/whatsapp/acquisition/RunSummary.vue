<template>
	<n-card title="WhatsApp 获客筛选运行记录" class="mb-16px">
		<n-descriptions :column="2" bordered label-placement="top">
			<n-descriptions-item label="运行编号"
				><span class="break-all">{{ run.id }}</span></n-descriptions-item
			>
			<n-descriptions-item label="来源"
				>已导入候选池与有引用的联系方式（运行时快照）</n-descriptions-item
			>
			<n-descriptions-item label="策略版本"
				>{{ run.strategy_name }} · v{{ run.strategy_version }}</n-descriptions-item
			>
			<n-descriptions-item label="状态"
				>{{ run.status === 'completed' ? '本地筛选快照已完成' : '运行状态待核对' }} · v{{
					run.version
				}}</n-descriptions-item
			>
			<n-descriptions-item label="运行时间">{{ timeText(run.created_at) }}</n-descriptions-item>
			<n-descriptions-item label="扫描上限">{{ run.scan_cap }} 家</n-descriptions-item>
		</n-descriptions>
		<n-grid :cols="'1 500:3 1000:5'" responsive="self" :x-gap="12" class="my-16px"
			><n-grid-item v-for="item in counts" :key="item.key"
				><n-statistic :label="item.label" :value="run.counts[item.key]" /></n-grid-item
		></n-grid>
		<n-alert v-if="run.source_truncated" type="warning" class="mb-12px"
			>扫描或快照达到上限，未覆盖资料不等于未匹配；未扫描部分的数量不能当作零。请缩小范围后重新筛选。</n-alert
		>
		<p v-if="run.counts.omitted" class="text-secondary">
			已扫描结果另有 {{ run.counts.omitted }} 条因快照限制未收录。
		</p>
		<n-alert v-if="run.filters_overridden" type="info" class="mb-12px"
			>本次使用临时参数，没有修改保存的策略版本。</n-alert
		>
		<p><strong>已执行条件</strong></p>
		<n-space
			><n-tag v-for="field in run.applied" :key="field" size="small" type="success">{{
				acquisitionFieldLabel(field)
			}}</n-tag
			><span v-if="!run.applied.length">无可执行条件</span></n-space
		>
		<n-alert v-if="run.unsupported.length" type="warning" class="my-12px"
			><p v-for="field in run.unsupported" :key="field">
				{{ acquisitionFieldLabel(field) }}：此来源不支持，未筛选
			</p></n-alert
		>
		<p class="text-secondary">
			未知单列，不视为失败或零值。普通电话、有引用的链接和人工身份不等于平台核验或营销同意；本次筛选不会自动建身份或发送。
		</p>
		<p>
			本次用量：本地行 {{ run.budget_used.local_rows }}；公网请求
			{{ run.budget_used.search_queries }}；网页 {{ run.budget_used.web_pages }}；模型调用
			{{ run.budget_used.model_calls }}；token {{ run.budget_used.tokens }}。
		</p>
		<input-snapshot
			:input="{
				strategy_id: run.strategy_id,
				strategy_version: run.strategy_version,
				filters: run.filters,
				channel_filters: run.channel_filters,
			}" />
	</n-card>
</template>
<script setup lang="ts">
import type { AcquisitionRun } from '@/types/whatsapp-acquisition'
import { timeText } from '@/views/outreach/sourcing/state'
import { acquisitionFieldLabel } from './filter-state'
import InputSnapshot from './InputSnapshot.vue'
defineProps<{ run: AcquisitionRun }>()
const counts = [
	{ key: 'scanned', label: '已扫描' },
	{ key: 'matched', label: '符合条件' },
	{ key: 'unknown', label: '待核实' },
	{ key: 'failed', label: '未匹配' },
	{ key: 'excluded', label: '已排除' },
] as const
</script>

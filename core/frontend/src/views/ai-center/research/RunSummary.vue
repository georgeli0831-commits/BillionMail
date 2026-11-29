<template>
	<n-card title="搜索记录与筛选执行情况" class="mb-16px">
		<n-alert v-if="run.filters_overridden" type="info" class="mb-16px">
			本次使用临时筛选条件。原策略未修改，需要复用时请在开发策略中保存为新版本。
		</n-alert>
		<n-alert v-if="run.source_truncated" type="warning" class="mb-16px"
			>{{
				run.truncation_reason === 'snapshot_bytes'
					? '搜索快照达到大小限制，本次未覆盖全部来源。'
					: `本次达到策略扫描上限 ${run.scan_cap} 家，本次未覆盖全部来源。`
			}}
			未扫描的记录不计为“不匹配”。</n-alert
		>
		<n-descriptions :column="2" label-placement="top" bordered>
			<n-descriptions-item label="记录编号"
				><span class="break-all">{{ run.id }}</span></n-descriptions-item
			>
			<n-descriptions-item label="执行状态">{{
				run.status === 'completed' ? '已生成本地搜索快照' : '状态待核实'
			}}</n-descriptions-item>
			<n-descriptions-item label="策略与版本"
				>{{ run.strategy_name }} · v{{ run.strategy_version }}</n-descriptions-item
			>
			<n-descriptions-item label="搜索来源">{{
				run.source === 'imported_pool' ? '已导入候选池' : '来源待核实'
			}}</n-descriptions-item>
			<n-descriptions-item label="运行时间">{{ timeText(run.created_at) }}</n-descriptions-item>
			<n-descriptions-item label="本次扫描上限">{{ run.scan_cap }} 家</n-descriptions-item>
		</n-descriptions>
		<n-grid :cols="5" :x-gap="12" class="my-16px">
			<n-grid-item v-for="item in counts" :key="item.key"
				><n-statistic :label="item.label" :value="run.counts[item.key]"
			/></n-grid-item>
		</n-grid>
		<p v-if="run.counts.omitted" class="text-secondary">
			另有 {{ run.counts.omitted }} 条结果因快照大小限制未收录，请缩小搜索范围。
		</p>
		<n-space vertical>
			<strong>已执行的条件</strong
			><n-space
				><n-tag v-for="field in run.applied" :key="field" size="small" type="success">{{
					fieldLabel(field)
				}}</n-tag
				><span v-if="!run.applied.length">未指定可执行筛选条件</span></n-space
			>
			<n-alert v-if="run.unsupported.length" type="warning"
				><p v-for="field in run.unsupported" :key="field">
					{{ fieldLabel(field) }}：此来源不支持，未筛选
				</p></n-alert
			>
		</n-space>
		<p class="text-secondary">
			“至少包含一项”按或关系匹配，因此命中公司仍可能有个别可选词未匹配。未知信息单列，不按无效或零值处理。结果是搜索时快照，详情显示当前资料。
		</p>
		<n-collapse
			><n-collapse-item title="查看运行限额使用及完整筛选快照" name="details">
				<n-descriptions :column="2" label-placement="top" bordered>
					<n-descriptions-item label="本地扫描行数">{{
						run.budget_used.local_rows
					}}</n-descriptions-item>
					<n-descriptions-item label="本地读取批次">{{ run.pages_used }}</n-descriptions-item>
					<n-descriptions-item label="外部搜索请求 / 网页数"
						>{{ run.budget_used.search_queries }} /
						{{ run.budget_used.web_pages }}</n-descriptions-item
					>
					<n-descriptions-item label="AI 调用 / token"
						>{{ run.budget_used.model_calls }} / {{ run.budget_used.tokens }}</n-descriptions-item
					>
				</n-descriptions>
				<p>
					按次数、页面与 token 限额管理；本地筛选不调用外部搜索或 AI，不显示未经确认的美元费用上限。
				</p>
				<filter-snapshot :filters="run.filters" /> </n-collapse-item
		></n-collapse>
	</n-card>
</template>
<script setup lang="ts">
import type { SearchRun } from '@/types/sourcing-search'
import { timeText } from '@/views/outreach/sourcing/state'
import { fieldLabel } from './state'
import FilterSnapshot from './FilterSnapshot.vue'
defineProps<{ run: SearchRun }>()
const counts = [
	{ key: 'scanned', label: '已扫描' },
	{ key: 'matched', label: '符合条件' },
	{ key: 'unknown', label: '待核实' },
	{ key: 'failed', label: '未匹配' },
	{ key: 'excluded', label: '已排除' },
] as const
</script>

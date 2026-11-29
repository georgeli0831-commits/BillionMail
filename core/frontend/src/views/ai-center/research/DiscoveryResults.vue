<template>
	<n-card title="外部发现结果（待人工核实）" class="mb-16px">
		<n-descriptions :column="2" label-placement="top" bordered>
			<n-descriptions-item label="记录编号">{{ run.id }}</n-descriptions-item>
			<n-descriptions-item label="状态">{{
				statusLabel[run.status] || '待核实'
			}}</n-descriptions-item>
			<n-descriptions-item label="本次冻结的策略版本"
				>#{{ run.input.strategy_id }} · v{{ run.input.strategy_version }}</n-descriptions-item
			>
			<n-descriptions-item label="本次请求上限 / 策略每次请求上限"
				>1 / {{ run.max_queries }}</n-descriptions-item
			>
			<n-descriptions-item label="已预留 / 已发起请求"
				>{{ run.requests_reserved }} / {{ run.requests_used }}</n-descriptions-item
			>
			<n-descriptions-item label="时间">{{ timeText(run.created_at) }}</n-descriptions-item>
		</n-descriptions>
		<p class="text-secondary">
			这里显示此搜索记录的策略与参数，上方修改不会改变历史记录。策略限额不是跨任务或全账号的累计额度。
		</p>
		<n-alert v-if="run.charge_uncertain" type="warning" class="my-16px"
			>本次请求的计费结果不确定。系统不会自动重发；请在供应商后台核对用量。</n-alert
		>
		<n-alert v-if="run.error_code" type="error" class="my-16px"
			>{{ run.error_code }}：未能完成本次搜索。请核对服务配置、配额或权限。</n-alert
		>
		<p>
			本次搜索语句：{{ run.input.query }}；国家参数：{{
				run.provider_query.country || '提供方默认 US（地区提示，非公司国家筛选）'
			}}。每条摘要来自搜索服务，尚未直接抓取企业官网。
		</p>
		<n-space class="my-16px"
			><n-tag v-for="field in run.applied" :key="field" type="success" size="small"
				>已应用：{{ fieldLabel(field) }}</n-tag
			></n-space
		>
		<n-alert v-if="run.unsupported.length" type="warning" class="mb-16px">
			未执行：{{
				run.unsupported.map(fieldLabel).join('、')
			}}。可以录入候选后，再按资料和引用证据筛选。
		</n-alert>
		<n-collapse class="mb-16px"
			><n-collapse-item title="查看本次完整筛选快照" name="snapshot"
				><filter-snapshot :filters="run.input.filters" /></n-collapse-item
		></n-collapse>
		<n-alert v-if="run.query_altered || run.skipped_results" type="info" class="mb-16px"
			>供应商调整了查询或有结果被安全过滤。跳过
			{{ run.skipped_results }} 条；此页不代表全部互联网结果。</n-alert
		>
		<n-empty
			v-if="run.status === 'completed' && !run.results.length"
			description="本页没有可展示的 HTTPS 结果，可调整查询语句。" />
		<n-list v-if="run.results.length" bordered>
			<n-list-item v-for="item in run.results" :key="item.url">
				<a
					v-if="!textOnlyWhatsAppLinks || sourceReferenceURL(item.url)"
					:href="item.url"
					target="_blank"
					rel="noopener noreferrer"
					>{{ item.title || item.url }}</a
				>
				<strong v-else>{{ item.title || 'WhatsApp 链接资料（仅文本）' }}</strong>
				<p class="break-all text-secondary">{{ item.url }}</p>
				<n-button
					v-if="textOnlyWhatsAppLinks && !sourceReferenceURL(item.url)"
					@click="copy(item.url)"
					>复制原值（不打开聊天）</n-button
				>
				<p>{{ item.description || '没有摘要' }}</p>
			</n-list-item>
		</n-list>
		<p v-if="copyResult" role="status">{{ copyResult }}</p>
		<n-flex justify="space-between" align="center" class="mt-16px">
			<router-link to="/outreach/companies">核实公司及官网后，录入候选公司 →</router-link>
			<n-button
				:disabled="busy || run.next_offset === null || !run.more_results_available"
				@click="nextPage"
				>再查询下一页（另用 1 次额度）</n-button
			>
		</n-flex>
		<p class="text-secondary">
			不会自动保存为联系人、推断邮箱、批准开发或发邮件。公司录入后可在 AI
			研究中核查网页、客户类型和采购信号。
		</p>
	</n-card>
</template>
<script setup lang="ts">
import type { DiscoveryRun } from '@/types/sourcing-search'
import { timeText } from '@/views/outreach/sourcing/state'
import { fieldLabel } from './state'
import FilterSnapshot from './FilterSnapshot.vue'
import { sourceReferenceURL } from '@/views/whatsapp/acquisition/filter-state'
const props = withDefaults(
	defineProps<{ run: DiscoveryRun; busy: boolean; textOnlyWhatsAppLinks?: boolean }>(),
	{ textOnlyWhatsAppLinks: false }
)
const copyResult = ref('')
async function copy(value: string) {
	try {
		await navigator.clipboard.writeText(value)
		copyResult.value = '已复制原值，不代表已取得联系许可。'
	} catch {
		copyResult.value = '复制失败，请手动选择纯文本复制。'
	}
}
const emit = defineEmits<{ next: [offset: number] }>()
const statusLabel: Record<string, string> = {
	queued: '已排队',
	running: '搜索中',
	completed: '已完成',
	failed: '失败',
	interrupted: '中断',
}
function nextPage() {
	if (props.run.next_offset !== null && !props.busy) emit('next', props.run.next_offset)
}
</script>

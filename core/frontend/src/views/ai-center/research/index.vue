<template>
	<n-flex class="mb-16px" align="center">
		<n-button secondary type="primary" @click="discovery?.focusPreview()"
			>临时搜客（不保存）</n-button
		>
		<span class="text-secondary"
			>可直接输入公网关键词，无需选择策略。填好后点击「单次临时测试」才会消耗搜索额度。</span
		>
	</n-flex>
	<n-alert type="info" class="mb-16px"
		>从已导入的海关或其他候选资料中，按关键词和客户参数查找公司。本地搜索不访问公网、不调用
		AI，也不批准入库或发送邮件。公司类型和邮箱仍须核实。</n-alert
	>
	<n-card title="关键词与客户筛选" class="mb-16px">
		<div :inert="busy">
			<n-form label-placement="top">
				<div class="research-grid">
					<n-form-item label="开发策略（选择时读取完整版本）"
						><strategy-select v-model="selectedStrategy" label="搜索开发策略" :disabled="busy"
					/></n-form-item>
					<n-form-item label="每页结果数（符合条件 + 待核实）"
						><n-input-number
							v-model:value="perPage"
							:min="1"
							:max="MAX_RESULTS_PER_PAGE"
							aria-label="每页搜索结果数"
					/></n-form-item>
				</div>
			</n-form>
			<n-alert v-if="selectedStrategy" type="info" class="mb-16px"
				>{{ selectedStrategy.name }} · v{{ selectedStrategy.version }}；每次最多扫描
				{{ selectedStrategy.config.max_companies }} 家。外部服务限额：搜索请求
				{{ selectedStrategy.config.max_queries }}、网页 {{ selectedStrategy.config.max_pages }}、AI
				调用 {{ selectedStrategy.config.max_model_calls }}、token
				{{ selectedStrategy.config.max_tokens }}。本地筛选不使用外部额度。</n-alert
			>
			<p>
				本页修改仅用于本次搜索快照，不会覆盖策略。需要复用时，请到<router-link
					to="/outreach/strategies"
					>开发策略</router-link
				>保存为新版本。
			</p>
			<n-collapse :default-expanded-names="['filters']"
				><n-collapse-item title="关键词与筛选参数" name="filters"
					><filters-editor v-model="filters" /></n-collapse-item
			></n-collapse>
		</div>
		<n-flex class="mt-16px" align="center"
			><n-button
				type="primary"
				:loading="busy"
				:disabled="busy || !selectedStrategy || !perPage"
				@click="search"
				>搜索导入候选池</n-button
			><n-button v-if="busy" @click="stopWaiting">停止等待</n-button
			><span class="text-secondary"
				>按次数与 token 限额管理，不显示未经确认的美元上限。</span
			></n-flex
		>
	</n-card>
	<n-alert v-if="error" type="error" class="mb-16px" role="alert">{{ error }}</n-alert>
	<n-alert v-if="stopped" type="warning" class="mb-16px"
		>已停止本页等待，未撤销服务端已提交的搜索。相同条件重试会使用同一操作编号取回结果；不会重复创建搜索记录。</n-alert
	>
	<n-alert v-if="busy && result" type="info" class="mb-16px"
		>正在读取新结果，下面仍显示已保存的搜索快照。</n-alert
	>
	<n-alert v-if="changed" type="warning" class="mb-16px"
		>候选资料已修改。下方保留搜索时快照，可重新搜索查看当前情况。</n-alert
	>
	<n-card title="读取已有搜索记录" class="mb-16px">
		<n-flex :wrap="false"
			><n-input
				v-model:value="runID"
				:maxlength="128"
				:disabled="busy"
				placeholder="填写搜索记录编号"
				aria-label="搜索记录编号"
				@keyup.enter="loadExisting(runID)" /><n-button
				:disabled="busy || !runID.trim()"
				@click="loadExisting(runID)"
				>读取记录</n-button
			></n-flex
		>
	</n-card>
	<template v-if="result">
		<run-summary :run="result.run" />
		<n-flex justify="space-between" align="center" class="mb-16px"
			><span
				>已保存结果共 {{ result.total }} 条（符合条件 + 待核实）；本页
				{{ result.hits.length + result.unknowns.length }} 条。</span
			><n-space
				><n-button :disabled="busy || pageIndex === 0" @click="navigate('previous')"
					>上一页</n-button
				><span>第 {{ pageIndex + 1 }} / {{ Math.max(1, result.run.result_pages) }} 页</span
				><n-button :disabled="busy || !result.next_cursor" @click="navigate('next')"
					>下一页</n-button
				></n-space
			></n-flex
		>
		<search-results :items="result.hits" title="符合条件的候选公司" @changed="changed = true" />
		<search-results
			:items="result.unknowns"
			title="待核实：信息未知或证据不足"
			unknown
			@changed="changed = true" />
	</template>
	<external-discovery ref="discovery" :strategy="selectedStrategy" :filters="filters" />
</template>
<script setup lang="ts">
import type { Strategy } from '@/types/sourcing'
import StrategySelect from '@/views/outreach/sourcing/StrategySelect.vue'
import FiltersEditor from '@/views/outreach/sourcing/FiltersEditor.vue'
import { defaultFilters } from '@/views/outreach/sourcing/state'
import { copyFilters, MAX_RESULTS_PER_PAGE } from './state'
import { useSearchRun } from './use-run'
import RunSummary from './RunSummary.vue'
import SearchResults from './SearchResults.vue'
import ExternalDiscovery from './ExternalDiscovery.vue'
const discovery = ref<InstanceType<typeof ExternalDiscovery>>()
const selectedStrategy = ref<Strategy | null>(null),
	filters = ref(defaultFilters()),
	perPage = ref<number | null>(20),
	runID = ref(''),
	changed = ref(false)
const { result, busy, error, stopped, pageIndex, start, navigate, loadExisting, stopWaiting } =
	useSearchRun()
const route = useRoute()
watch(
	() => route.query.run_id,
	id => {
		if (typeof id === 'string' && /^[a-f0-9]{32}$/.test(id)) loadExisting(id)
	},
	{ immediate: true }
)
watch(selectedStrategy, strategy => {
	if (strategy) filters.value = copyFilters(strategy.config.filters)
})
watch(
	() => result.value?.run.id,
	id => {
		if (id) {
			runID.value = id
			changed.value = false
		}
	}
)
async function search() {
	if (!selectedStrategy.value || perPage.value === null) return
	await start(selectedStrategy.value, filters.value, perPage.value)
}
</script>
<style scoped>
.research-grid {
	display: grid;
	grid-template-columns: minmax(240px, 1fr) minmax(200px, 280px);
	gap: 20px;
}
@media (max-width: 650px) {
	.research-grid {
		grid-template-columns: 1fr;
		gap: 0;
	}
}
</style>

<template>
	<div class="acquisition-view">
		<n-alert type="info" class="mb-16px"
			>先按关键词、客户类型和渠道资料筛选已有候选，再选择公司让 AI 补充公开资料。普通电话、WhatsApp
			链接和人工身份分别保留来源；不会自动取得许可、建立账号或发送消息。</n-alert
		>
		<search-form
			v-model:strategy="strategy"
			v-model:filters="filters"
			v-model:channel="channel"
			v-model:limit="limit"
			:busy="state.busy"
			@search="search"
			@stop="session.stop()" />
		<n-alert v-if="validationError || state.error" type="error" class="mb-16px" role="alert">{{
			validationError || state.error
		}}</n-alert>
		<n-alert v-if="state.stopped" type="warning" class="mb-16px"
			>已停止本页等待，没有撤销服务端操作。相同条件重试沿用原操作编号，不会自动重新创建运行。</n-alert
		>
		<n-alert v-if="changed" type="warning" class="mb-16px"
			>公司当前资料已改变，下面保留筛选时快照。需要使用新资料时请重新筛选。</n-alert
		>
		<n-card title="读取已有获客筛选记录" class="mb-16px"
			><n-flex :wrap="false"
				><n-input
					v-model:value="runID"
					:maxlength="32"
					:disabled="state.busy"
					aria-label="WhatsApp 获客运行编号"
					placeholder="32 位运行编号"
					@keyup.enter="session.load(runID)" /><n-button
					:disabled="state.busy || !runID.trim()"
					@click="session.load(runID)"
					>读取记录</n-button
				></n-flex
			></n-card
		>
		<template v-if="state.page">
			<n-alert v-if="state.busy" type="info" class="mb-16px"
				>正在读取结果，旧运行快照继续显示；下面的数字不是新查询的结果。</n-alert
			>
			<run-summary :run="state.page.run" />
			<n-flex justify="space-between" align="center" class="mb-16px"
				><span
					>快照共 {{ state.page.total }} 条匹配 / 未知记录，本页
					{{ state.page.hits.length + state.page.unknowns.length }} 条。</span
				><n-space
					><n-button
						:disabled="state.busy || state.pageIndex === 0"
						@click="session.navigate('previous')"
						>上一页</n-button
					><span
						>第 {{ state.pageIndex + 1 }} / {{ Math.max(1, state.page.run.result_pages) }} 页</span
					><n-button
						:disabled="state.busy || !state.page.next_cursor"
						@click="session.navigate('next')"
						>下一页</n-button
					></n-space
				></n-flex
			>
			<results
				:items="state.page.hits"
				:busy="state.busy"
				@research="research"
				@transfer="emit('transfer', $event)"
				@changed="changed = true" />
			<results
				:items="state.page.unknowns"
				:busy="state.busy"
				unknown
				@research="research"
				@transfer="emit('transfer', $event)"
				@changed="changed = true" />
		</template>
		<research-host
			:entry="researchEntry"
			:company-name="researchName"
			:busy="state.busy"
			@close="researchEntry = null"
			><template v-if="$slots.assessment" #assessment="{ entry }"
				><slot name="assessment" :entry="entry" /></template
		></research-host>
		<n-collapse
			><n-collapse-item title="从公网发现新公司（复用外部搜索配置及存储权利）" name="discovery"
				><n-alert type="info" class="mb-16px"
					>公网搜索逐页请求、单独消耗供应商额度；不是 WhatsApp
					群搜索。结果不会直接入库或生成联系许可，需先核实公司及来源。</n-alert
				><external-discovery
					:strategy="strategy"
					:filters="filters"
					text-only-whats-app-links /></n-collapse-item
		></n-collapse>
	</div>
</template>
<script setup lang="ts">
import type { Strategy } from '@/types/sourcing'
import type {
	AcquisitionHit,
	AcquisitionSelection,
	AssessmentSlot,
	ChannelTransferSelection,
} from '@/types/whatsapp-acquisition'
import { defaultFilters } from '@/views/outreach/sourcing/state'
import { copyFilters } from '@/views/ai-center/research/state'
import ExternalDiscovery from '@/views/ai-center/research/ExternalDiscovery.vue'
import { acquisitionSnapshot, defaultChannelFilters } from './filter-state'
import { useAcquisition } from './use-acquisition'
import SearchForm from './SearchForm.vue'
import RunSummary from './RunSummary.vue'
import Results from './Results.vue'
import ResearchHost from './ResearchHost.vue'
const emit = defineEmits<{ transfer: [selection: ChannelTransferSelection] }>()
defineSlots<{ assessment: AssessmentSlot }>()
const strategy = ref<Strategy | null>(null),
	filters = ref(defaultFilters()),
	channel = ref(defaultChannelFilters()),
	limit = ref<number | null>(20)
const runID = ref(''),
	validationError = ref(''),
	changed = ref(false)
const researchEntry = shallowRef<AcquisitionSelection | null>(null),
	researchName = ref('')
const { state, session } = useAcquisition()
watch(strategy, value => {
	if (value) filters.value = copyFilters(value.config.filters)
})
watch(
	() => state.value.page?.run.id,
	id => {
		if (id) {
			runID.value = id
			changed.value = false
			researchEntry.value = null
		}
	}
)
async function search() {
	if (!strategy.value || !limit.value || state.value.busy) return
	validationError.value = ''
	try {
		await session.start(
			acquisitionSnapshot(strategy.value, filters.value, channel.value, limit.value)
		)
	} catch {
		validationError.value = '请核对有效策略版本、每页 1–50 条及渠道参数。'
	}
}
function research(hit: AcquisitionHit) {
	const run = state.value.page?.run
	if (!run || state.value.busy || hit.domain_suppressed || hit.company_status === 'excluded') return
	researchName.value = hit.name
	researchEntry.value = {
		company_id: hit.company_id,
		company_version: hit.company_version,
		strategy_id: run.strategy_id,
		strategy_version: run.strategy_version,
		target_channel: 'whatsapp',
	}
}
defineExpose({ refresh: search })
</script>
<style scoped>
.acquisition-view {
	min-width: 0;
}
.acquisition-view :deep(.n-button:not(.n-button--text-type)),
.acquisition-view :deep(.n-base-selection),
.acquisition-view :deep(.n-input:not(.n-input--textarea)) {
	min-height: 44px;
}
</style>

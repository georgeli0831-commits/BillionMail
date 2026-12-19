<template>
	<n-alert v-if="entryError" type="error" class="mb-16px" role="alert">{{ entryError }}</n-alert>
	<n-alert v-if="entryLoading" type="info" class="mb-16px"
		>正在核对候选公司与策略，不会自动启动研究。</n-alert
	>
	<n-alert v-if="entryNotice" type="warning" class="mb-16px">{{ entryNotice }}</n-alert>
	<n-card
		:title="targetChannel === 'whatsapp' ? 'AI 补充 WhatsApp 公开资料' : '客户研判'"
		class="mb-16px">
		<p>
			选择导入池中的公司，用已有证据做规则筛选，或让 AI
			从公开网页补充缺失资料并列出依据。此页不会自动批准客户或发送邮件。
		</p>
		<n-alert v-if="targetChannel === 'whatsapp'" type="info" class="mb-16px"
			>本次目标为 WhatsApp 公开资料补充。号码与链接均保持未平台核验 /
			许可未知，不自动创建人工身份，不发送消息。</n-alert
		>
		<n-form label-placement="top">
			<n-form-item label="开发策略与版本"
				><versioned-strategy v-model="strategy" :disabled="state.busy || entryLoading"
			/></n-form-item>
			<n-form-item label="研判方式"
				><n-radio-group v-model:value="mode" :disabled="state.busy || entryLoading"
					><n-space>
						<n-radio value="screen">本地规则筛选（不调用 AI）</n-radio
						><n-radio value="research">AI 网页研究与研判</n-radio>
					</n-space></n-radio-group
				></n-form-item
			>
			<model-status
				v-model="model"
				:mode="mode"
				:disabled="state.busy || entryLoading"
				class="mb-16px"
				@status="metadata = $event" />
			<n-alert v-if="strategy" type="info" class="mb-16px"
				>{{ strategy.name }} · v{{ strategy.version }}；本次最多
				{{ Math.min(50, strategy.config.max_companies) }} 家。策略限额：网页
				{{ strategy.config.max_pages }}、模型调用 {{ strategy.config.max_model_calls }}、token
				{{ strategy.config.max_tokens }}。</n-alert
			>
			<n-alert
				v-if="mode === 'research' && strategy && !strategy.config.allowed_sources.includes('web')"
				type="warning"
				class="mb-16px"
				>此策略未允许网页来源，请在开发策略中保存允许 web 的新版本后使用 AI 研究。</n-alert
			>
			<n-alert v-if="mode === 'research'" type="info" class="mb-16px"
				>AI
				研究会访问公开网页并调用已配置的模型，消耗相应额度。只补缺失项，保留引文和来源；推断需要复核，公开邮箱仍为未验证。</n-alert
			>
			<n-form-item v-if="strategy" label="选择本策略公司（支持翻页）"
				><company-picker
					v-model="companies"
					:strategy-id="strategy.id"
					:max="strategy.config.max_companies"
					:disabled="state.busy || entryLoading"
			/></n-form-item>
			<source-inputs
				v-if="mode === 'research' && companies.length"
				v-model="urls"
				:companies="companies"
				:disabled="state.busy || entryLoading"
				class="mb-16px" />
			<n-collapse
				><n-collapse-item title="关键词与筛选参数" name="filters"
					><p>
						本次参数会实际用于逐项筛选，并保存到任务快照，不会修改已保存策略。条件按已录入资料判断；AI
						推断不会替换严格参数记录值。已知不匹配会停止研究，未知仍可在额度内补充证据，但不能自动认定为客户。
					</p>
					<filters-editor v-model="filters" /></n-collapse-item
			></n-collapse>
		</n-form>
		<n-alert v-if="validationError" type="error" class="my-12px" role="alert">{{
			validationError
		}}</n-alert>
		<n-flex class="mt-16px" align="center"
			><n-button type="primary" :loading="state.busy" :disabled="!canStart" @click="submit">{{
				mode === 'research' ? '启动 AI 网页研究' : '启动本地规则筛选'
			}}</n-button>
			<span class="text-secondary"
				>按请求数、页面数及保守 token 预留管理，没有未经确认的美元费用上限。</span
			>
		</n-flex>
	</n-card>
	<n-alert v-if="state.error" type="error" class="mb-16px" role="alert">{{ state.error }}</n-alert>
	<n-alert v-if="changed" type="warning" class="mb-16px"
		>公司资料已被修改，以下保留任务快照；如需使用当前资料，请建立新任务。</n-alert
	>
	<n-card title="读取已有研判任务" class="mb-16px">
		<n-flex :wrap="false"
			><n-input
				v-model:value="runID"
				:maxlength="32"
				:disabled="state.busy || entryLoading"
				placeholder="32 位任务编号"
				aria-label="研判任务编号"
				@keyup.enter="load(runID)" />
			<n-button :disabled="state.busy || entryLoading || !validRunID" @click="load(runID)"
				>读取 / 刷新任务</n-button
			></n-flex
		>
		<p class="text-secondary">
			离开页面会停止本页刷新，不会取消后台任务；可用任务编号重新读取。取消请用任务卡片中的按钮。
		</p>
	</n-card>
	<run-summary
		v-if="state.run"
		:run="state.run"
		:busy="state.busy"
		:polling="state.polling"
		@cancel="cancel" />
	<n-alert
		v-if="state.run && (state.run.target_channel || 'email') !== targetChannel"
		type="warning"
		class="mb-16px"
		>当前读取的历史任务目标与此表单不同，请按任务保存结果核对；读取不会启动新任务。</n-alert
	>
	<n-flex v-if="mailReviewRunId" class="mb-16px">
		<n-button @click="openMailReviewBatch">查看本次研判的群发预检名单</n-button>
	</n-flex>
	<results
		v-if="state.result"
		:companies="state.result.companies"
		:review-strategy="
			state.result.run.mode === 'research' &&
			terminalStatuses.has(state.result.run.status) &&
			!state.result.run.budget.usage_uncertain
				? state.result.run.strategy_id
				: 0
		"
		:text-only-whats-app-links="protectWhatsAppLinks"
		@changed="changed = true" />
</template>
<script setup lang="ts">
import type { Strategy, Company } from '@/types/sourcing'
import type {
	AIMode,
	AIStatus,
	AIModelChoice,
	AITargetChannel,
	AIPreselection,
} from '@/types/sourcing-ai'
import FiltersEditor from '@/views/outreach/sourcing/FiltersEditor.vue'
import { defaultFilters } from '@/views/outreach/sourcing/state'
import { assessmentSnapshot, copyFilters, terminalStatuses } from './state'
import { useAssessmentRun } from './use-run'
import { getCompany, getStrategy } from '@/api/modules/sourcing'
import { resolveAssessmentEntry, resolveAssessmentPreselection } from './entry'
import VersionedStrategy from './VersionedStrategy.vue'
import CompanyPicker from './CompanyPicker.vue'
import ModelStatus from './ModelStatus.vue'
import SourceInputs from './SourceInputs.vue'
import RunSummary from './RunSummary.vue'
import Results from './Results.vue'
const props = withDefaults(
	defineProps<{ targetChannel?: AITargetChannel; preselection?: AIPreselection }>(),
	{ targetChannel: 'email' }
)
const strategy = ref<Strategy | null>(null),
	mode = ref<AIMode>('screen'),
	companies = ref<Company[]>([]),
	filters = ref(defaultFilters()),
	urls = ref<Record<number, string>>({}),
	model = ref<AIModelChoice | null>(null),
	metadata = ref<AIStatus | null>(null),
	runID = ref(''),
	validationError = ref(''),
	changed = ref(false)
const { state, start, load, cancel } = useAssessmentRun()
const protectWhatsAppLinks = computed(
	() =>
		props.targetChannel === 'whatsapp' ||
		state.value.run?.target_channel === 'whatsapp' ||
		state.value.result?.run.target_channel === 'whatsapp'
)
const router = useRouter()
const mailReviewRunId = computed(() => {
	const result = state.value.result
	if (!result || protectWhatsAppLinks.value || !terminalStatuses.has(result.run.status)) return ''
	return result.companies.length > 0 ? result.run.id : ''
})

function openMailReviewBatch() {
	if (!mailReviewRunId.value) return
	void router.push({
		name: 'OutreachBatches',
		query: { origin_kind: 'ai', origin_id: mailReviewRunId.value },
	})
}

const route = useRoute(),
	entryLoading = ref(false),
	entryError = ref(''),
	entryNotice = ref('')
watch(
	() => route.query.run_id,
	id => {
		if (typeof id === 'string' && /^[a-f0-9]{32}$/.test(id)) {
			runID.value = id
			load(id)
		}
	},
	{ immediate: true }
)
let entryGeneration = 0
watch(
	() => ({
		preselection: props.preselection,
		companyID: route.query.company_id,
		strategyID: route.query.strategy_id,
	}),
	async ({ preselection, companyID, strategyID }) => {
		const ticket = ++entryGeneration
		if (!preselection && companyID === undefined) {
			entryLoading.value = false
			entryError.value = ''
			return
		}
		entryLoading.value = true
		entryError.value = ''
		entryNotice.value = ''
		strategy.value = null
		companies.value = []
		urls.value = {}
		try {
			const api = {
				company: getCompany,
				strategy: getStrategy,
			}
			const entry = preselection
				? await resolveAssessmentPreselection(preselection, api)
				: await resolveAssessmentEntry(companyID, strategyID, api)
			if (ticket !== entryGeneration) return
			if ('companyChanged' in entry && entry.companyChanged)
				entryNotice.value = '公司资料已较筛选快照变化。表单已读取当前资料，请在启动前重新核对来源。'
			strategy.value = entry.strategy
			await nextTick()
			if (ticket !== entryGeneration) return
			companies.value = [entry.company]
			mode.value = 'research'
		} catch {
			if (ticket === entryGeneration)
				entryError.value = '入口参数或候选公司读取失败，请手动选择已核实的策略与公司。'
		} finally {
			if (ticket === entryGeneration) entryLoading.value = false
		}
	},
	{ immediate: true }
)
onUnmounted(() => {
	entryGeneration++
})
const validRunID = computed(() => /^[a-f0-9]{32}$/.test(runID.value.trim()))
const canStart = computed(
	() =>
		!state.value.busy &&
		!entryLoading.value &&
		!entryError.value &&
		(!state.value.run || terminalStatuses.has(state.value.run.status)) &&
		!!strategy.value &&
		companies.value.length > 0 &&
		(mode.value === 'screen' ||
			(!!metadata.value?.research_enabled &&
				!!model.value?.configured &&
				strategy.value.config.allowed_sources.includes('web') &&
				strategy.value.config.max_model_calls > 0 &&
				strategy.value.config.max_tokens >= 1024))
)
watch(strategy, value => {
	if (!entryLoading.value) {
		entryError.value = ''
		entryNotice.value = ''
	}
	companies.value = []
	urls.value = {}
	validationError.value = ''
	if (value) filters.value = copyFilters(value.config.filters)
})
watch(
	() => state.value.run?.id,
	id => {
		if (id) {
			runID.value = id
			changed.value = false
		}
	}
)
async function submit() {
	if (!strategy.value || !canStart.value) return
	validationError.value = ''
	try {
		const input = assessmentSnapshot(
			strategy.value,
			filters.value,
			companies.value.map(item => item.id),
			mode.value,
			model.value,
			urls.value,
			props.targetChannel
		)
		await start(input)
	} catch {
		validationError.value =
			'请核对公司数量、模型和网页地址；每家最多 3 个不同的 HTTPS 来源，不含登录信息或片段。'
	}
}
</script>

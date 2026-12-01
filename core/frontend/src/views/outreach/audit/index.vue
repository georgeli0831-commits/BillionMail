<template>
	<div>
		<n-alert type="info" class="mb-16px">{{ overview?.scope_note || '正在读取审查范围…' }}</n-alert>
		<n-alert v-if="failed" type="error" class="mb-16px">{{ failed }}</n-alert>

		<n-card title="数据范围（实时总量）" size="small" class="mb-16px">
			<n-space>
				<n-tag v-for="item in overview?.kinds || []" :key="item.kind" :type="item.available ? 'default' : 'warning'">
					{{ kindLabels[item.kind] }}：{{ item.available ? item.total : '未启用' }}
					<template v-if="item.archived">（已归档 {{ item.archived }}）</template>
				</n-tag>
			</n-space>
		</n-card>

		<n-card title="新建审查" size="small" class="mb-16px">
			<n-space vertical>
				<n-radio-group v-model:value="mode">
					<n-radio value="full">全量（所有类型，不加筛选）</n-radio>
					<n-radio value="filtered">按批次 / 筛选范围</n-radio>
				</n-radio-group>
				<n-checkbox-group v-if="mode === 'filtered'" v-model:value="kinds">
					<n-space>
						<n-checkbox v-for="(label, kind) in kindLabels" :key="kind" :value="kind" :label="label" />
					</n-space>
				</n-checkbox-group>
				<n-space v-if="mode === 'filtered'">
					<n-input-number v-model:value="strategyId" :min="1" clearable placeholder="策略 ID" style="width: 140px" />
					<n-input-number v-model:value="importBatchId" :min="1" clearable placeholder="导入批次 ID" style="width: 160px" />
					<n-select v-model:value="companyStatus" :options="companyStatuses" clearable placeholder="公司状态" style="width: 140px" />
					<n-input-number v-model:value="groupId" :min="1" clearable placeholder="联系人分组 ID" style="width: 160px" />
					<n-button :disabled="!strategyId" :loading="loadingStrategy" @click="copyStrategyFilters">带入该策略的 D4 筛选条件</n-button>
				</n-space>
				<template v-if="mode === 'filtered'">
					<n-text strong>沿用 D4 筛选条件（按公司已记录字段比较，与策略搜索同一套规则）</n-text>
					<div class="audit-d4-grid">
						<n-form-item v-for="(label, key) in recordedFieldLabels" :key="key" :label="label" :show-feedback="false">
							<n-select
								v-if="key === 'company_types'"
								v-model:value="recorded.company_types"
								multiple
								clearable
								:options="companyTypeOptions.filter(item => FILTER_COMPANY_TYPES.includes(item.value))"
							/>
							<n-dynamic-tags v-else v-model:value="recorded[key]" :max="20" />
						</n-form-item>
					</div>
					<n-text depth="3">
						国家、州、行业、规模忽略大小写；标准企业类型与自定义企业类型（手动值）任一符合即可；采购产品按整词短语匹配。公司没有记录某个字段时不算符合，不会纳入，结果里会注明数量。这些条件只作用于候选公司及其线索、公司联系人、WhatsApp 身份；邮件联系人没有所属公司，会被跳过。
					</n-text>
					<n-alert type="warning" :show-icon="false">
						未支持、不会沿用的 D4 条件：{{ unsupportedD4Labels.join('、') }}。它们需要读取证据或联系人，本审查不按它们筛选。
						<template v-if="strategySkipped.length"><br />刚带入的策略设置了以下未支持条件，已忽略：{{ strategySkipped.join('、') }}。</template>
					</n-alert>
				</template>
				<n-text depth="3">筛选条件不适用的类型会被跳过并在结果里注明，不会扩大范围。</n-text>
				<n-space>
					<n-button type="primary" :loading="running" :disabled="!canStart" @click="start">开始审查</n-button>
					<n-button v-if="running && run" @click="cancel">取消</n-button>
				</n-space>
			</n-space>
		</n-card>

		<n-card v-if="run" size="small" class="mb-16px" :title="'审查 #' + run.id + ' · ' + runStateLabels[run.state] + (run.full ? ' · 全量' : ' · 筛选')">
			<n-progress type="line" :percentage="progressPercent(run)" :status="run.state === 'completed' ? 'success' : 'default'" />
			<n-space class="mt-8px">
				<n-tag>快照总量 {{ run.total }}</n-tag>
				<n-tag>已处理 {{ run.processed }}</n-tag>
				<n-tag v-if="run.skipped_archived">跳过已归档 {{ run.skipped_archived }}</n-tag>
				<n-tag v-if="run.drifted" type="warning">快照后已变化 {{ run.drifted }}</n-tag>
				<n-tag :type="run.quality ? 'warning' : 'default'">数据质量问题 {{ run.quality }}</n-tag>
				<n-tag type="success">确定重复 {{ run.duplicates }}</n-tag>
				<n-tag type="warning">冲突 {{ run.conflicts }}</n-tag>
				<n-tag type="info">待审 {{ run.reviews }}</n-tag>
				<n-tag :type="run.failures ? 'error' : 'default'">失败 {{ run.failures }}</n-tag>
				<n-tag>AI 调用 {{ run.ai_calls }}（失败 {{ run.ai_failures }}）· token {{ run.ai_input_tokens }}/{{ run.ai_output_tokens }}</n-tag>
			</n-space>
			<n-alert v-if="run.error === 'snapshot_drift'" type="warning" class="mt-8px">
				有 {{ run.drifted }} 条快照内记录在读取前被删除或已不在筛选范围内，未计入结果；如需覆盖它们，请新建审查。
			</n-alert>
			<n-text v-if="recordedUnknown" depth="3" class="mt-8px" tag="div">
				{{ recordedUnknown }} 家公司因未记录所选 D4 字段而未纳入本次审查。
			</n-text>
			<n-space v-if="skippedKinds.length" class="mt-8px">
				<n-text depth="3">已跳过：{{ skippedKinds.join('、') }}</n-text>
			</n-space>
			<n-space v-if="run.state === 'completed'" class="mt-12px" align="center">
				<n-button type="primary" :loading="cleaning" :disabled="!run.duplicates" @click="autoClean">自动清理确定重复</n-button>
				<n-select v-model:value="modelKey" :options="modelOptions" placeholder="选择已保存并启用的模型" style="width: 260px" @update:value="rememberModel" />
				<router-link to="/settings/ai-model">模型设置</router-link>
				<n-button :loading="suggesting" :disabled="!modelKey || run.ai_budget?.paused" @click="suggest()">AI 建议（每次最多 10 条，不自动重试）</n-button>
			</n-space>
			<n-alert v-if="overview && !modelOptions.length" type="warning" class="mt-8px">
				还没有已保存并启用的 AI 模型，AI 建议暂不可用；确定重复的自动清理和人工处理不受影响。请到<router-link to="/settings/ai-model">模型设置</router-link>添加并启用模型后刷新本页。
			</n-alert>
			<n-space v-if="run.ai_budget" class="mt-8px" align="center">
				<n-text :type="run.ai_budget.paused ? 'warning' : 'default'">{{ budgetText(run.ai_budget) }}{{ run.ai_budget.paused ? ' · 已暂停：预算不够下一次调用' : '' }}</n-text>
				<n-input-number v-model:value="budgetCalls" :min="0" :max="1000" size="small" style="width: 130px" placeholder="调用上限" />
				<n-input-number v-model:value="budgetTokens" :min="0" :max="5000000" :step="10000" size="small" style="width: 160px" placeholder="token 上限" />
				<n-button size="small" :loading="budgetSaving" @click="saveBudget">保存预算并继续</n-button>
			</n-space>
		</n-card>

		<n-card v-if="run" size="small" title="审查结果">
			<n-space class="mb-12px">
				<n-select v-model:value="filterClass" :options="classOptions" clearable placeholder="类别" style="width: 200px" @update:value="loadFindings(1)" />
				<n-select v-model:value="filterStatus" :options="statusOptions" clearable placeholder="状态" style="width: 180px" @update:value="loadFindings(1)" />
				<n-button @click="loadFindings(page)">刷新</n-button>
			</n-space>
			<n-empty v-if="!findings.length" description="暂无结果" />
			<n-collapse v-else>
				<n-collapse-item v-for="f in findings" :key="f.id" :name="f.id">
					<template #header>
						<n-space align="center">
							<n-tag size="small" :type="f.class === 'exact' ? 'success' : f.class === 'conflict' || f.class === 'quality' ? 'warning' : 'info'">{{ classLabels[f.class] }}</n-tag>
							<span>{{ kindLabels[f.kind] }} · {{ f.members.length }} 条{{ f.truncated ? '（仅显示前 50）' : '' }}</span>
							<n-tag size="small">{{ statusLabels[f.status] }}</n-tag>
							<n-tag v-if="f.ai_status === 'suggested'" size="small" type="info">AI：{{ f.ai_suggestion.decision }}</n-tag>
							<n-tag v-if="f.ai_status === 'failed'" size="small" type="error">AI 失败</n-tag>
						</n-space>
					</template>
					<n-text depth="3">{{ f.reasons.map(reasonLabel).join('；') }}</n-text>
					<n-table size="small" class="mt-8px">
						<thead>
							<tr>
								<th v-if="allowedDecisions(f).includes('archive')">保留</th>
								<th>ID</th>
								<th v-for="field in fieldsOf(f)" :key="field">{{ field }}</th>
								<th v-if="f.kind === 'company'">导入来源</th>
							</tr>
						</thead>
						<tbody>
							<tr v-for="m in f.members" :key="m.id" :class="{ cited: cited(f, m.id) }">
								<td v-if="allowedDecisions(f).includes('archive')">
									<n-radio :checked="canonical[f.id] === m.id" @update:checked="canonical[f.id] = m.id" />
								</td>
								<td>{{ m.id }}</td>
								<td v-for="field in fieldsOf(f)" :key="field">{{ fieldText(m.summary[field]) }}</td>
								<td v-if="f.kind === 'company'">
									<div v-for="src in f.sources?.[m.id] || []" :key="src.batch_id">{{ sourceText(src) }}</div>
									<n-text v-if="!f.sources?.[m.id]?.length" depth="3">无导入来源</n-text>
								</td>
							</tr>
						</tbody>
					</n-table>
					<template v-for="m in f.members" :key="'ev' + m.id">
						<div v-if="evidenceLines(m.summary).length" class="mt-8px">
							<n-text depth="3">{{ evidenceHeading(m.summary) }}</n-text>
							<div v-for="line in evidenceLines(m.summary)" :key="line">{{ line }}</div>
						</div>
					</template>
					<div v-if="f.ai_status === 'suggested'" class="mt-8px">
						<n-text strong>AI 建议（仅供参考，不会自动执行）：{{ f.ai_suggestion.decision }} · 置信度 {{ f.ai_suggestion.confidence }}</n-text>
						<ul>
							<li v-for="(r, i) in f.ai_suggestion.reasons || []" :key="i">
								{{ r.text }}
								<n-text depth="3">（证据：{{ r.evidence.map(e => '#' + e.member_id + '.' + e.field).join('，') }}）</n-text>
							</li>
						</ul>
					</div>
					<n-text v-if="f.ai_status === 'failed'" type="error">AI 失败：{{ f.ai_suggestion.error }}（可手动重试）</n-text>
					<n-space class="mt-8px">
						<n-button v-if="allowedDecisions(f).includes('archive')" size="small" type="primary" @click="decide(f, 'archive')">归档其余副本</n-button>
						<n-button v-if="allowedDecisions(f).includes('link')" size="small" @click="decide(f, 'link')">标记同一实体</n-button>
						<n-button v-if="allowedDecisions(f).includes('dismiss')" size="small" @click="decide(f, 'dismiss')">不是重复</n-button>
						<n-button v-if="f.ai_status === 'failed' && modelKey" size="small" @click="suggest([f.id])">重试 AI</n-button>
						<n-button v-if="f.action_id && f.status !== 'open'" size="small" type="warning" @click="undo(f)">撤销</n-button>
					</n-space>
				</n-collapse-item>
			</n-collapse>
			<n-pagination v-if="total > size" v-model:page="page" class="mt-12px" :page-size="size" :item-count="total" @update:page="loadFindings" />
		</n-card>

		<n-card v-if="overview?.runs.length" size="small" title="最近审查" class="mt-16px">
			<n-space>
				<n-button v-for="r in overview.runs" :key="r.id" size="small" :type="run?.id === r.id ? 'primary' : 'default'" @click="open(r)">
					#{{ r.id }} {{ runStateLabels[r.state] }} · {{ r.processed }}/{{ r.total }}
				</n-button>
			</n-space>
		</n-card>
	</div>
</template>

<script lang="ts" setup>
import { useMessage } from 'naive-ui'
import {
	autoCleanAudit,
	cancelAuditRun,
	createAuditRun,
	decideAuditFinding,
	getAuditOverview,
	getAuditRun,
	listAuditFindings,
	stepAuditRun,
	suggestAudit,
	setAuditAIBudget,
	undoAuditAction,
	type AuditFinding,
	type AuditKind,
	type AuditOverview,
	type AuditRecordedFilters,
	type AuditRun,
} from '@/api/modules/customer-audit'
import {
	allowedDecisions,
	classLabels,
	fieldText,
	evidenceHeading,
	evidenceLines,
	kindLabels,
	newKey,
	progressPercent,
	reasonLabel,
	sourceText,
	budgetText,
	defaultModelKey,
	runStateLabels,
	statusLabels,
	recordedFieldLabels,
	recordedFromStrategy,
	recordedPayload,
	unsupportedD4Labels,
} from './labels'
import { getStrategy } from '@/api/modules/sourcing'
import { FILTER_COMPANY_TYPES } from '@/types/sourcing-schema'
import { companyTypeOptions } from '../sourcing/state'

const message = useMessage()
const overview = ref<AuditOverview | null>(null)
const failed = ref('')
const mode = ref<'full' | 'filtered'>('full')
const kinds = ref<AuditKind[]>(Object.keys(kindLabels) as AuditKind[])
const strategyId = ref<number | null>(null)
const importBatchId = ref<number | null>(null)
const companyStatus = ref<string | null>(null)
const groupId = ref<number | null>(null)
const recorded = reactive<Required<AuditRecordedFilters>>({
	countries: [],
	states: [],
	company_types: [],
	company_type_labels: [],
	industries: [],
	size_bands: [],
	products: [],
	hs_codes: [],
})
const strategySkipped = ref<string[]>([])
const loadingStrategy = ref(false)
const copyStrategyFilters = async () => {
	if (!strategyId.value) return
	loadingStrategy.value = true
	try {
		const strategy = await getStrategy(strategyId.value)
		const copied = recordedFromStrategy(strategy.config.filters)
		for (const key of Object.keys(recorded) as (keyof AuditRecordedFilters)[]) recorded[key] = copied.recorded[key] || []
		strategySkipped.value = copied.skipped
		message.success('已带入策略的 D4 条件')
	} catch (e: any) {
		message.error(e?.message || '读取策略失败')
	} finally {
		loadingStrategy.value = false
	}
}
const run = ref<AuditRun | null>(null)
const running = ref(false)
const cleaning = ref(false)
const suggesting = ref(false)
const modelKey = ref<string | null>(null)
const findings = ref<AuditFinding[]>([])
const total = ref(0)
const page = ref(1)
const size = 20
const filterClass = ref<string | null>(null)
const filterStatus = ref<string | null>('open')
const canonical = reactive<Record<number, number>>({})
let stopping = false

const companyStatuses = ['candidate', 'review', 'excluded', 'approved'].map(v => ({ label: v, value: v }))
const classOptions = Object.entries(classLabels).map(([value, label]) => ({ value, label }))
const statusOptions = Object.entries(statusLabels).map(([value, label]) => ({ value, label }))
const modelOptions = computed(() =>
	(overview.value?.models || []).map(m => ({ label: m.title || m.supplier + '/' + m.model, value: m.supplier + '\n' + m.model }))
)
// Default to the viewer's last choice if it is still enabled, otherwise the
// first enabled model; the server re-checks the model on every call.
const modelStorageKey = 'okwhip.customerAudit.model'
const rememberModel = (value: string | null) => {
	try {
		if (value) localStorage.setItem(modelStorageKey, value)
	} catch {
		/* storage unavailable: the default still applies */
	}
}
watch(
	modelOptions,
	options => {
		if (modelKey.value && options.some(o => o.value === modelKey.value)) return
		let saved: string | null = null
		try {
			saved = localStorage.getItem(modelStorageKey)
		} catch {
			saved = null
		}
		modelKey.value = defaultModelKey(options.map(o => o.value), saved)
	},
	{ immediate: true }
)
const canStart = computed(() => !running.value && (mode.value === 'full' || kinds.value.length > 0))
const recordedUnknown = computed(() =>
	Math.max(0, ...Object.values(run.value?.snapshot || {}).map(item => item.recorded_unknown || 0))
)
const skippedKinds = computed(() =>
	Object.entries(run.value?.snapshot || {})
		.filter(([, s]) => !s.applicable)
		.map(([k, s]) => kindLabels[k as AuditKind] + (s.skipped_reason === 'filter_not_applicable' ? '（筛选不适用）' : '（未启用）'))
)

const fail = (err: unknown) => {
	failed.value = err instanceof Error ? err.message : String(err || '操作失败')
}

const refresh = async () => {
	try {
		overview.value = await getAuditOverview()
		failed.value = ''
	} catch (err) {
		fail(err)
	}
}

const loadFindings = async (p = 1) => {
	if (!run.value) return
	page.value = p
	try {
		const res = await listAuditFindings({ run_id: run.value.id, class: filterClass.value || undefined, status: filterStatus.value || undefined, page: p, size })
		findings.value = res.list
		total.value = res.total
		for (const f of res.list) if (!canonical[f.id] && f.members.length) canonical[f.id] = f.members[0].id
	} catch (err) {
		fail(err)
	}
}

// Drives the cursor one batch at a time until the run is final.
const drive = async () => {
	running.value = true
	stopping = false
	try {
		while (run.value && (run.value.state === 'scanning' || run.value.state === 'pairing') && !stopping) {
			run.value = await stepAuditRun(run.value.id)
		}
	} catch (err) {
		fail(err)
	} finally {
		running.value = false
		await loadFindings(1)
		await refresh()
	}
}

const start = async () => {
	const scope =
		mode.value === 'full'
			? { kinds: Object.keys(kindLabels) as AuditKind[] }
			: {
					kinds: (Object.keys(kindLabels) as AuditKind[]).filter(k => kinds.value.includes(k)),
					strategy_id: strategyId.value || undefined,
					import_batch_id: importBatchId.value || undefined,
					company_status: companyStatus.value || undefined,
					group_id: groupId.value || undefined,
					...recordedPayload(recorded),
			  }
	try {
		run.value = await createAuditRun(scope, newKey('run'))
		await drive()
	} catch (err) {
		fail(err)
	}
}

const cancel = async () => {
	if (!run.value) return
	stopping = true
	try {
		run.value = await cancelAuditRun(run.value.id)
	} catch (err) {
		fail(err)
	}
}

const open = async (r: AuditRun) => {
	run.value = r
	if (r.state === 'scanning' || r.state === 'pairing') await drive()
	else await loadFindings(1)
}

const autoClean = async () => {
	if (!run.value) return
	cleaning.value = true
	let applied = 0
	let archived = 0
	let remaining = 0
	try {
		for (;;) {
			const res = await autoCleanAudit(run.value.id)
			applied += res.applied
			archived += res.archived
			remaining = res.remaining
			if (res.done || res.applied + res.stale + res.refused + res.failed === 0) break
		}
		const left = remaining ? `，仍有 ${remaining} 组未处理，请查看结果` : ''
		message.success(`已清理 ${applied} 组，逻辑归档 ${archived} 条（可撤销）${left}`)
	} catch (err) {
		fail(err)
	} finally {
		cleaning.value = false
		await loadFindings(page.value)
		await refresh()
	}
}

const budgetCalls = ref<number | null>(null)
const budgetTokens = ref<number | null>(null)
const budgetSaving = ref(false)
watch(
	() => run.value?.ai_budget,
	b => {
		budgetCalls.value = b ? b.calls : null
		budgetTokens.value = b ? b.tokens : null
	},
	{ immediate: true }
)
const saveBudget = async () => {
	if (!run.value || budgetCalls.value === null || budgetTokens.value === null) return
	budgetSaving.value = true
	try {
		await setAuditAIBudget(run.value.id, budgetCalls.value, budgetTokens.value)
		message.success('预算已保存，暂停已解除')
		run.value = await getAuditRun(run.value.id)
	} catch (err) {
		fail(err)
	} finally {
		budgetSaving.value = false
	}
}

const suggest = async (ids?: number[]) => {
	if (!run.value || !modelKey.value) return
	const [supplier, model] = modelKey.value.split('\n')
	suggesting.value = true
	try {
		const res = await suggestAudit({ run_id: run.value.id, supplier, model, limit: 10, finding_ids: ids })
		const paused = res.paused ? '；整任务预算不够下一次调用，已暂停，可提高预算后继续' : ''
		message.info(`AI 建议 ${res.suggested} 条，失败 ${res.failed} 条，剩余 ${res.remaining} 条未分析${paused}`)
		run.value = await getAuditRun(run.value.id)
	} catch (err) {
		fail(err)
	} finally {
		suggesting.value = false
		await loadFindings(page.value)
	}
}

const decide = async (f: AuditFinding, decision: 'archive' | 'link' | 'dismiss') => {
	const keep = canonical[f.id] || f.members[0].id
	try {
		await decideAuditFinding({
			finding_id: f.id,
			finding_version: f.version,
			decision,
			canonical_id: decision === 'dismiss' ? 0 : keep,
			archive_ids: decision === 'archive' ? f.members.map(m => m.id).filter(id => id !== keep) : [],
			idempotency_key: newKey('decide'),
		})
		message.success('已处理，可撤销')
	} catch (err) {
		fail(err)
	} finally {
		await loadFindings(page.value)
	}
}

const undo = async (f: AuditFinding) => {
	try {
		const res = await undoAuditAction(f.action_id, newKey('undo'))
		message.success(res.later_changed?.length ? `已撤销；${res.later_changed.length} 条记录之后被修改过，修改保持不变` : '已撤销')
	} catch (err) {
		fail(err)
	} finally {
		await loadFindings(page.value)
		await refresh()
	}
}

const fieldsOf = (f: AuditFinding) => {
	const fields = new Set<string>()
	for (const m of f.members)
		for (const k of Object.keys(m.summary))
			if (k !== 'id' && !k.startsWith('classification_evidence')) fields.add(k)
	return [...fields]
}

const cited = (f: AuditFinding, id: number) =>
	(f.ai_suggestion.reasons || []).some(r => r.evidence.some(e => e.member_id === id))

onMounted(refresh)
onBeforeUnmount(() => {
	stopping = true
})
</script>

<style scoped>
.audit-d4-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
	gap: 8px 16px;
}
.cited td {
	background: var(--color-fill-2, rgba(32, 128, 240, 0.06));
}
</style>

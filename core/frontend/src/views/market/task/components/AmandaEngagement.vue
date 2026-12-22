<template>
	<n-button type="primary" secondary :disabled="disabled" @click="show()">谁打开 / 谁点击</n-button>
	<n-button :disabled="disabled" @click="show(true)">退信明细</n-button>
	<n-modal
		v-model:show="open"
		preset="card"
		title="发送记录 · 退信与互动"
		:style="{ width: 'min(900px, calc(100vw - 16px))' }">
		<section class="engagement" aria-label="Amanda 邮件互动">
			<div class="line">
				<span>按邮件核对退信，互动人数按邮箱去重。时间为北京时间。</span>
				<n-button :loading="busy" @click="load">刷新记录</n-button>
			</div>
			<p v-if="error" role="alert">暂时查不到互动记录，请刷新重试。</p>
			<p v-else-if="busy && !report" role="status">正在读取发送记录…</p>
			<template v-if="report">
				<p v-if="!report.enabled">当前未启用追踪，仍可查看历史记录和回复。</p>
				<p v-else-if="!report.rows.some(row => row.tracked)">
					使用图文模板时，在审核前勾选「记录打开和点击」。以前的邮件无法补记。
				</p>
				<p v-if="report.truncated">仅显示最近 1,000 封，下方统计和筛选也仅限这些邮件。</p>
				<p v-if="!report.rows.length">还没有已发送的邮件。</p>
				<nav v-else class="switcher" aria-label="查看互动">
					<button
						v-for="(label, key) in views"
						:key="key"
						type="button"
						:aria-pressed="view === key"
						@click="view = key">
						{{ label }}
					</button>
				</nav>
				<section
					v-if="report.rows.length && view === 'compare'"
					class="compare"
					aria-label="A/B 对比">
					<p v-if="!campaign">暂时没有 A/B 邮件记录。用不同版本发送后，可以在这里比较表现。</p>
					<template v-else>
						<label
							>选择活动
							<select v-model="campaignId" aria-label="选择 A/B 活动">
								<option v-for="item in campaigns" :key="item.id" :value="item.id">
									{{ date(item.time) }} · #{{ item.id.slice(-6) }} ·
									{{ item.versions[0].subject || '未记录标题' }}
								</option>
							</select>
						</label>
						<p class="muted">
							每版按邮箱去重。样本少时，一两次点击就可能改变排名，请结合实际回复判断。打开信号率按已跟踪人数、点击率按有可跟踪链接的人数、回复率按已受理人数计算。受理无法确认送达，图片加载也可能来自自动预取。
						</p>
						<p v-if="campaign.versions.length < 2">当前只有一个版本有记录，暂时无法比较。</p>
						<div class="variants">
							<section v-for="version in campaign.versions" :key="version.version" class="variant">
								<div class="line">
									<strong>{{ version.version }} 版</strong>
									<span>已受理 {{ version.size }} 人</span>
								</div>
								<p dir="auto">
									标题示例 · <bdi>{{ version.subject || '未记录标题' }}</bdi>
								</p>
								<div v-for="(label, key) in metrics" :key="key" class="line metric">
									<span>{{ label }}</span>
									<span v-if="version[key].denominator">
										<strong>{{ version[key].percent }}</strong> · {{ version[key].n }}/{{
											version[key].denominator
										}}
										人
									</span>
									<span v-else>未跟踪</span>
								</div>
								<n-button
									block
									secondary
									type="primary"
									@click="inspectVersion(campaign.id, version.version)">
									查看 {{ version.version }} 版客户
								</n-button>
							</section>
						</div>
					</template>
				</section>
				<template v-else-if="report.rows.length">
					<p v-if="versionScope" class="muted">
						仅看活动 #{{ versionScope.id.slice(-6) }} · {{ versionScope.version }} 版
					</p>
					<div class="tools">
						<n-input
							v-model:value="query"
							clearable
							placeholder="搜邮箱、公司、标题或链接"
							:input-props="{ 'aria-label': '搜索互动记录' }" />
						<select v-model="review" aria-label="按发送名单筛选">
							<option :value="0">全部名单</option>
							<option v-for="id in reviews" :key="id" :value="id">名单 #{{ id }}</option>
						</select>
						<select v-model="day" aria-label="按受理日期筛选">
							<option value="">全部日期</option>
							<option v-for="value in days" :key="value" :value="value">{{ value }}</option>
						</select>
					</div>
					<section v-if="view === 'messages'" class="delivery" aria-label="投递情况">
						<p>
							已受理 {{ delivery.accepted }} 封，其中退信 {{ delivery.bounced }} 封，未见退信
							{{ delivery.unknown }} 封。
						</p>
						<p class="muted">受理或未见退信都不能确认送达。阿里限制、策略拒收不代表邮箱无效。</p>
						<div class="reasons" role="group" aria-label="按退信原因筛选">
							<button
								v-for="item in reasons"
								:key="item.key"
								type="button"
								:aria-pressed="bounce === item.key"
								@click="pickReason(item.key)">
								{{ item.label }} {{ item.count }} 封
							</button>
						</div>
					</section>
					<div v-if="view === 'messages'" class="filters" role="group" aria-label="按互动情况筛选">
						<button
							v-for="item in summary"
							:key="item.key"
							type="button"
							:aria-pressed="item.key === filter"
							@click="filter = item.key">
							<span>{{ item.label }}</span>
							<strong>{{ item.count }}</strong>
						</button>
					</div>
					<div v-else class="filters" role="group" aria-label="按客户互动分组">
						<button
							v-for="item in segmentCounts"
							:key="item.key"
							type="button"
							:aria-pressed="item.key === segment"
							@click="segment = item.key">
							<span>{{ item.label }}</span>
							<strong>{{ item.count }}</strong>
						</button>
					</div>
					<p v-if="view === 'groups'" class="muted">
						按所选范围内每个邮箱最近一封邮件分组，退信请在逐封记录中查看，条件可重叠。打开仅代表图片加载，重点跟进只看点击或回复。勾选后点「客户分组」保存名单，不会发信。
					</p>
					<p v-else-if="filter === 'priority'" class="muted">
						只看有点击或回复的邮件，已排除停止跟进的客户。
					</p>
					<p v-if="view === 'messages'" class="muted">
						加载图片会记为打开。自动预取可能误记，屏蔽图片可能漏记。点击也无法确认本人操作。
					</p>
					<div class="line">
						<strong v-if="view === 'messages'" role="status"
							>{{ bounce ? reasonName + ' · ' : '' }}{{ filters[filter] }} · {{ total }} 人 ·
							{{ filtered.length }} 封</strong
						>
						<strong v-else role="status">{{ segments[segment] }} · {{ filtered.length }} 人</strong>
						<n-button
							v-if="
								review ||
								day ||
								query ||
								versionScope ||
								(view === 'messages' && (filter !== 'all' || bounce))
							"
							text
							type="primary"
							@click="resetFilters"
							>清空筛选</n-button
						>
					</div>
					<div v-if="view === 'groups' && selectable.length" class="line selection">
						<n-checkbox
							:checked="allChecked"
							:indeterminate="selected.length > 0 && !allChecked"
							:disabled="busy"
							@update:checked="selectAll"
							>全选 {{ selectable.length }} 人 · 已选 {{ selected.length }}</n-checkbox
						>
						<GroupManager :disabled="busy || disabled || !selected.length" :recipients="selected" />
					</div>
					<p v-if="!filtered.length">没有符合条件的邮件。</p>
					<article v-for="row in filtered.slice(0, limit)" :key="row.reference">
						<div class="line">
							<n-checkbox
								v-if="view === 'groups' && !row.suppressed"
								:disabled="busy"
								:checked="checked.has(row.recipient)"
								@update:checked="toggle(row.recipient)">
								<strong dir="auto">{{ row.recipient }}</strong>
							</n-checkbox>
							<strong v-else dir="auto">{{ row.recipient }}</strong>
							<span v-if="row.company" dir="auto">{{ row.company }}</span>
						</div>
						<p dir="auto">{{ row.subject || '未记录标题' }}</p>
						<div class="muted">
							受理于 {{ date(row.sent_at)
							}}<span v-if="row.review_id"> · 名单 #{{ row.review_id }}</span>
							<span v-if="row.channel">
								· {{ row.channel === 'directmail' ? 'DirectMail' : 'Amanda' }}</span
							>
							<span v-if="row.variant"> · {{ row.variant }} 版</span>
						</div>
						<div v-if="row.bounce_reason" class="bounced">
							<strong>已退信 · {{ bounceLabel(row) }}</strong>
							<span v-if="row.bounced_at"> · 登记于 {{ date(row.bounced_at) }}</span>
						</div>
						<div v-else class="muted">未见退信</div>
						<div class="signals">
							<span v-if="row.suppressed">停止跟进</span>
							<strong v-if="row.replied"
								>{{ row.replies ? '已回复 ' + row.replies + ' 封' : '已回复'
								}}<span v-if="row.replied_at"> · 最近 {{ date(row.replied_at) }}</span></strong
							>
							<span v-else>暂无回复</span>
							<template v-if="row.tracked">
								<span v-if="row.opens"
									>打开信号 {{ row.opens }} 次<span v-if="row.last_open">
										· 最近 {{ date(row.last_open) }}</span
									></span
								>
								<span v-else>暂无打开信号</span>
								<strong v-if="clicks(row)">点击 {{ clicks(row) }} 次</strong>
								<span v-else>{{ row.links.length ? '暂无点击' : '无可跟踪链接' }}</span>
							</template>
							<span v-else>未跟踪打开和点击</span>
							<span v-if="row.automated" class="muted">自动请求 {{ row.automated }} 次</span>
						</div>
						<template v-if="row.tracked">
							<details v-for="(link, index) in row.links" :key="index">
								<summary>
									<bdi>{{ link.label || '链接 ' + (index + 1) }}</bdi> ·
									{{ link.clicks }} 次点击<span v-if="link.last_click">
										· 最近 {{ date(link.last_click) }}</span
									>
								</summary>
								<div class="muted" dir="ltr">{{ link.url }}</div>
							</details>
						</template>
					</article>
					<n-button v-if="filtered.length > limit" block @click="limit += pageSize"
						>显示更多</n-button
					>
				</template>
			</template>
		</section>
	</n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import GroupManager from '@/views/mail-groups/GroupManager.vue'
import { beijing } from '../amanda-schedule'
import {
	bounceLabels,
	bounceLabel,
	deliverySummary,
	campaignReports,
	clicks,
	filters,
	inSegment,
	latestCustomers,
	matches,
	people,
	readEngagement,
	searchRows,
	segments,
	type EngagementReport,
	type Filter,
	type Segment,
} from '../amanda-engagement'

const props = defineProps<{ disabled: boolean }>()
const user = useUserStore()
const open = ref(false)
const busy = ref(false)
const error = ref(false)
const report = shallowRef<EngagementReport>()
const query = ref('')
const review = ref(0)
const filter = ref<Filter>('all')
const views = { messages: '逐封记录', groups: '动态分组', compare: 'A/B 对比' }
const metrics = { opens: '打开信号率', clicks: '点击率', replies: '回复率' }
const view = ref<keyof typeof views>('messages')
const segment = ref<Segment>('priority')
const campaignId = ref('')
const versionScope = ref<{ id: string; version: string }>()
const campaigns = computed(() => campaignReports(report.value?.rows ?? []))
const campaign = computed(() => campaigns.value.find(c => c.id === campaignId.value))
function inspectVersion(id: string, version: string) {
	resetFilters()
	versionScope.value = { id, version }
	view.value = 'messages'
}
const pageSize = 20
const limit = ref(pageSize)

const format = new Intl.DateTimeFormat('zh-CN', {
	timeZone: beijing,
	year: 'numeric',
	month: '2-digit',
	day: '2-digit',
	hour: '2-digit',
	minute: '2-digit',
	hourCycle: 'h23',
})
const date = (unix: number) => format.format(unix * 1000)
const scoped = computed(() => {
	const scope = versionScope.value
	const rows = report.value?.rows ?? []
	return scope
		? rows.filter(row => row.campaign_id === scope.id && row.variant === scope.version)
		: rows
})
const reviews = computed(() =>
	[...new Set(scoped.value.map(row => row.review_id).filter(Boolean))].sort((a, b) => b - a)
)
const day = ref('')
const dateKey = (unix: number) => new Date((unix + 8 * 3600) * 1000).toISOString().slice(0, 10)
const days = computed(() =>
	[...new Set(scoped.value.map(row => dateKey(row.sent_at)))].sort().reverse()
)
const dated = computed(() =>
	day.value ? scoped.value.filter(row => dateKey(row.sent_at) === day.value) : scoped.value
)
const addressed = computed(() => searchRows(dated.value, query.value, review.value))
const delivery = computed(() => deliverySummary(addressed.value))
type Reason = keyof typeof bounceLabels | '' | 'all_bounced' | 'no_bounce'
const bounce = ref<Reason>('')
const reasons = computed(() => {
	const { accepted, bounced, unknown } = delivery.value
	const reasonCounts = (Object.keys(bounceLabels) as (keyof typeof bounceLabels)[])
		.map(key => ({
			key,
			label: bounceLabels[key],
			count: addressed.value.filter(row => row.bounce_reason === key).length,
		}))
		.filter(item => item.count || bounce.value === item.key)
	return [
		{ key: '' as const, label: '全部', count: accepted },
		{ key: 'all_bounced' as const, label: '已退信', count: bounced },
		{ key: 'no_bounce' as const, label: '未见退信', count: unknown },
		...reasonCounts,
	]
})
const reasonName = computed(() => reasons.value.find(item => item.key === bounce.value)?.label)
function pickReason(key: Reason) {
	bounce.value = key
	filter.value = 'all'
}
const searched = computed(() =>
	addressed.value.filter(row => {
		if (!bounce.value) return true
		if (bounce.value === 'all_bounced') return !!row.bounce_reason
		if (bounce.value === 'no_bounce') return !row.bounce_reason
		return row.bounce_reason === bounce.value
	})
)
const summary = computed(() => people(searched.value))
const customers = computed(() => {
	const rows = review.value
		? dated.value.filter(row => row.review_id === review.value)
		: dated.value
	return searchRows(latestCustomers(rows), query.value, 0)
})
const segmentCounts = computed(() =>
	(Object.keys(segments) as Segment[]).map(key => ({
		key,
		label: segments[key],
		count: customers.value.filter(row => inSegment(row, key)).length,
	}))
)
const filtered = computed(() =>
	view.value === 'groups'
		? customers.value.filter(row => inSegment(row, segment.value))
		: searched.value.filter(row => matches(row, filter.value))
)
const total = computed(() => summary.value.find(item => item.key === filter.value)?.count ?? 0)
const checked = ref(new Set<string>())
const selectable = computed(() =>
	view.value === 'groups'
		? filtered.value.filter(row => !row.suppressed).map(row => row.recipient)
		: []
)
const selected = computed(() => selectable.value.filter(email => checked.value.has(email)))
const allChecked = computed(
	() => !!selected.value.length && selected.value.length === selectable.value.length
)
function selectAll(value: boolean) {
	if (!busy.value && !props.disabled) checked.value = new Set(value ? selectable.value : [])
}
function toggle(email: string) {
	if (busy.value || props.disabled || !selectable.value.includes(email)) return
	if (!checked.value.delete(email)) checked.value.add(email)
}
watch(
	filtered,
	() => {
		limit.value = pageSize
		checked.value.clear()
	},
	{ flush: 'sync' }
)

function resetFilters() {
	bounce.value = ''
	day.value = ''
	query.value = ''
	review.value = 0
	filter.value = 'all'
	versionScope.value = undefined
	limit.value = pageSize
}
let task: AbortController | undefined
function show(onlyBounces = false) {
	if (open.value || props.disabled || !user.isLogin || !user.login.token) return
	bounce.value = onlyBounces ? 'all_bounced' : ''
	open.value = true
	void load()
}
async function load() {
	if (busy.value || !open.value || props.disabled || !user.isLogin || !user.login.token) return
	busy.value = true
	error.value = false
	const controller = new AbortController()
	task = controller
	const timer = window.setTimeout(() => controller.abort(), 20000)
	try {
		const result = await requestHealth('amanda_engagement', {}, user.login.token, controller.signal)
		controller.signal.throwIfAborted()
		report.value = readEngagement(result)
		if (!campaign.value) campaignId.value = campaigns.value[0]?.id ?? ''
		if (!reviews.value.includes(review.value)) review.value = 0
		if (!days.value.includes(day.value)) day.value = ''
	} catch {
		if (task === controller) {
			error.value = true
			report.value = undefined
		}
	} finally {
		window.clearTimeout(timer)
		if (task === controller) {
			task = undefined
			busy.value = false
		}
	}
}
function clear() {
	task?.abort()
	task = undefined
	report.value = undefined
	view.value = 'messages'
	segment.value = 'priority'
	campaignId.value = ''
	busy.value = false
	error.value = false
	resetFilters()
	open.value = false
}
watch(
	open,
	value => {
		if (!value) clear()
	},
	{ flush: 'sync' }
)
watch(() => [user.login.token, user.isLogin], clear, { flush: 'sync' })
onBeforeUnmount(clear)
defineExpose({ show })
</script>

<style scoped>
.engagement {
	max-height: 72vh;
	max-height: 72dvh;
	overflow-y: auto;
	overflow-wrap: anywhere;
	line-height: 1.6;
}
.line,
.signals {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 4px 12px;
	flex-wrap: wrap;
}
.switcher,
.tools,
.filters {
	display: grid;
	gap: 8px;
	margin: 12px 0;
}
.tools {
	grid-template-columns: minmax(0, 1fr) 125px 142px;
}
.delivery {
	border-block: 1px solid var(--color-border-1);
	padding-block: 8px 12px;
}
.reasons {
	display: flex;
	gap: 6px;
	flex-wrap: wrap;
}
.bounced {
	color: var(--color-warning-active-1, #995019);
	margin-top: 5px;
}
.reasons button {
	min-height: 40px;
}
.reasons button[aria-pressed='true'] {
	color: white;
	background: #136243;
	border-color: #136243;
}
select,
.reasons button,
.switcher button,
.filters button {
	min-width: 0;
	color: inherit;
	background: var(--color-bg-2, #f6f9fb);
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	padding: 6px;
	cursor: pointer;
}
.switcher {
	grid-template-columns: repeat(3, minmax(0, 1fr));
}
.switcher button {
	min-height: 40px;
}
.selection {
	margin: 10px 0;
}
.compare select {
	display: block;
	width: 100%;
}
.variants {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(min(310px, 100%), 1fr));
	gap: 12px;
	margin-top: 12px;
}
.variant {
	display: flex;
	flex-direction: column;
	padding: 14px;
	border: 1px solid var(--color-border-1);
	border-radius: 8px;
}
.variant p {
	flex: 1;
	margin: 8px 0 14px;
}
.metric {
	font-variant-numeric: tabular-nums;
	padding: 10px 0;
	border-top: 1px solid var(--color-border-1);
}
.filters {
	grid-template-columns: repeat(4, minmax(0, 1fr));
}
.filters button {
	display: flex;
	align-items: center;
	gap: 6px;
	flex-wrap: wrap;
	justify-content: center;
	min-height: 44px;
}
.switcher button[aria-pressed='true'],
.filters button[aria-pressed='true'] {
	background: #136243;
	color: white;
	border-color: #136243;
}
.filters strong {
	font-size: 17px;
}
article {
	border-top: 1px solid var(--color-border-1);
	padding: 14px 0;
	margin-top: 6px;
}
p {
	margin: 6px 0;
}
.muted {
	font-size: 13px;
	color: var(--color-text-2);
}
.signals {
	justify-content: flex-start;
	margin-block: 6px;
}
.signals strong {
	color: var(--color-primary-hover-1);
}
summary {
	cursor: pointer;
	padding-block: 7px;
}
@media (max-width: 640px) {
	.tools {
		grid-template-columns: minmax(0, 1fr);
	}
	.filters {
		grid-template-columns: repeat(2, minmax(0, 1fr));
	}
	.filters button {
		font-size: 13px;
	}
	select {
		min-height: 40px;
	}
	select,
	.tools :deep(input) {
		font-size: 16px;
	}
}
</style>

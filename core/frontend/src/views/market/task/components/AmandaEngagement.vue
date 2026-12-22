<template>
	<n-button type="primary" secondary :disabled="disabled" @click="show">谁打开 / 谁点击</n-button>
	<n-modal
		v-model:show="open"
		preset="card"
		title="谁打开 / 谁点击"
		:style="{ width: 'min(900px, calc(100vw - 16px))' }">
		<section class="engagement" aria-label="Amanda 邮件互动">
			<div class="line">
				<span>按邮箱去重，时间为北京时间</span>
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
				<template v-else>
					<div class="tools">
						<n-input
							v-model:value="query"
							clearable
							placeholder="搜邮箱、公司、标题或链接名"
							:input-props="{ 'aria-label': '搜索互动记录' }" />
						<select v-model="review" aria-label="按发送名单筛选">
							<option :value="0">全部名单</option>
							<option v-for="id in reviews" :key="id" :value="id">名单 #{{ id }}</option>
						</select>
					</div>
					<div class="filters" role="group" aria-label="按互动情况筛选">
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
					<p v-if="filter === 'priority'" class="muted">
						只看有点击或回复的邮件，已排除停止跟进的客户。
					</p>
					<p class="muted">
						加载图片会记为打开。自动预取可能误记，屏蔽图片可能漏记。点击也无法确认本人操作。
					</p>
					<div class="line">
						<strong role="status"
							>{{ filters[filter] }} · {{ total }} 人 · {{ filtered.length }} 封</strong
						>
						<n-button
							v-if="review || query || filter !== 'all'"
							text
							type="primary"
							@click="resetFilters"
							>清空筛选</n-button
						>
					</div>
					<p v-if="!filtered.length">没有符合条件的邮件。</p>
					<article v-for="row in filtered.slice(0, limit)" :key="row.reference">
						<div class="line">
							<strong dir="auto">{{ row.recipient }}</strong>
							<span v-if="row.company" dir="auto">{{ row.company }}</span>
						</div>
						<p dir="auto">{{ row.subject || '未记录标题' }}</p>
						<div class="muted">
							发送于 {{ date(row.sent_at)
							}}<span v-if="row.review_id"> · 名单 #{{ row.review_id }}</span>
						</div>
						<div class="signals">
							<span v-if="row.suppressed">停止跟进</span>
							<strong v-if="row.replied">已回复</strong>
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
import { beijing } from '../amanda-schedule'
import {
	clicks,
	filters,
	matches,
	people,
	readEngagement,
	searchRows,
	type EngagementReport,
	type Filter,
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
const reviews = computed(() =>
	[...new Set(report.value?.rows.map(row => row.review_id).filter(Boolean))].sort((a, b) => b - a)
)
const searched = computed(() => searchRows(report.value?.rows ?? [], query.value, review.value))
const summary = computed(() => people(searched.value))
const filtered = computed(() => searched.value.filter(row => matches(row, filter.value)))
const total = computed(() => summary.value.find(item => item.key === filter.value)?.count ?? 0)
watch([query, review, filter], () => {
	limit.value = pageSize
})

function resetFilters() {
	query.value = ''
	review.value = 0
	filter.value = 'all'
	limit.value = pageSize
}
let task: AbortController | undefined
function show() {
	if (open.value || props.disabled || !user.isLogin || !user.login.token) return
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
		if (!reviews.value.includes(review.value)) review.value = 0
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
.tools,
.filters {
	display: grid;
	gap: 8px;
	margin: 12px 0;
}
.tools {
	grid-template-columns: minmax(0, 1fr) 140px;
}
select,
.filters button {
	min-width: 0;
	color: inherit;
	background: var(--color-bg-2, #f6f9fb);
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	padding: 6px;
	cursor: pointer;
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

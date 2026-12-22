<template>
	<main class="reply-workspace" :class="{ expanded: showTools }">
		<header class="reply-head">
			<div class="mail-heading">
				<div class="heading-line">
					<h1>邮件回复</h1>
					<button
						class="mobile-more"
						type="button"
						:aria-expanded="showTools"
						@click="showTools = !showTools">
						{{ showTools ? '收起' : '邮箱与同步' }}
					</button>
				</div>
				<p class="identity">
					<strong>{{ displayName }}</strong> · <bdi>{{ mailbox }}</bdi>
				</p>
			</div>
			<div class="actions">
				<span v-if="list"
					>今日剩余 <strong>{{ list.remaining }}</strong> / {{ list.daily_limit }} 封</span
				>
				<GroupManager
					ref="groupManager"
					:recipients="groupRecipients"
					:disabled="locked && stage !== 'updatingGroups'"
					@changed="groupsChanged" />
				<n-button :loading="stage === 'loading'" :disabled="locked" @click="load(false)"
					>刷新记录</n-button
				>
				<n-button
					type="primary"
					:loading="stage === 'syncing'"
					:disabled="locked"
					@click="load(true)">
					立即同步
				</n-button>
			</div>
		</header>
		<ReplySettings :disabled="locked" @loaded="settings => (preferences = settings)" />
		<p class="sync-state" role="status">
			<template v-if="inbox">
				<strong>{{ inbox.unread ? inbox.unread + ' 封未读' : '暂无未读邮件' }}</strong>
				· {{ inbox.auto_sync ? '自动同步已开启' : '自动同步未开启' }}
				<span class="sync-time">
					· {{ inbox.last_sync ? '上次同步 ' + format(inbox.last_sync) : '尚未同步' }}</span
				>
				<span v-if="inbox.catching_up"> · 正在补查历史记录</span>
				<span v-if="inbox.sync_error" class="warning"> · 同步失败，请稍后重试</span>
			</template>
			<template v-else>暂时无法获取自动同步状态</template>
		</p>
		<p class="note">
			<span v-if="inbox?.unmatched_count"
				>累计 {{ inbox.unmatched_count }} 封未匹配或自动通知。</span
			>
			<span v-else>只显示与 Amanda 已发邮件匹配的来信。</span>
			<a href="https://qiye.aliyun.com/" target="_blank" rel="noopener noreferrer">打开阿里邮箱</a>
			查看完整原文和附件。
		</p>
		<nav class="mail-tabs" aria-label="会话范围">
			<button
				v-for="tab in tabs"
				:key="tab.id"
				type="button"
				:disabled="locked"
				:aria-pressed="view === tab.id"
				@click="switchView(tab.id)">
				{{ tab.name }}
			</button>
		</nav>
		<form class="lookup" @submit.prevent="searchAll">
			<input
				v-model="lookup"
				type="search"
				:disabled="locked"
				maxlength="120"
				placeholder="按公司名或邮箱跨页查找"
				aria-label="按公司名或邮箱跨页查找" />
			<n-button attr-type="submit" :disabled="locked">查找</n-button>
			<n-button v-if="query || groupId" :disabled="locked" @click="clearFilters">清除筛选</n-button>
			<small v-if="view === 'feedback'">含退信、策略拒收、退订和投诉，显示最近一次反馈。</small>
			<small v-else-if="view === 'due' || view === 'plans'"
				>按北京时间提醒，含逾期事项。只提醒，不会自动发信。</small
			>
		</form>
		<QuickGroups
			ref="quickGroups"
			:disabled="locked"
			:active-id="groupId"
			:selected-count="groupRecipients.length"
			@loaded="groups = $event"
			@choose="chooseQuickGroup"
			@edit="id => groupManager?.openGroup(id)"
			@manage="groupManager?.open()" />
		<p v-if="refreshProblem" role="alert" class="warning">{{ refreshProblem }}</p>
		<p v-if="notice" role="status" class="notice">{{ notice }}</p>
		<p v-if="groupProblem" role="alert">{{ groupProblem }}</p>
		<n-alert v-if="problem" type="warning" role="alert" class="mb-12px">{{ problem }}</n-alert>
		<div v-if="list?.threads.length" class="reply-grid">
			<aside ref="customerList" class="panel" aria-label="客户会话" tabindex="-1">
				<div class="search">
					<div class="list-heading">
						<h2>
							客户会话 · {{ search.trim() ? filtered.length : (list.total ?? filtered.length) }}
						</h2>
						<button
							v-if="firstUnread"
							type="button"
							:disabled="locked"
							@click="choose(firstUnread.id)">
							查看未读
						</button>
					</div>
					<div v-if="pageNo || Number(list.total) > 100" class="pager">
						<n-button size="small" :disabled="locked || !pageNo" @click="changePage(pageNo - 1)"
							>上一页</n-button
						>
						<small
							>{{ pageNo + 1 }} /
							{{ Math.max(pageNo + 1, Math.ceil(Number(list.total) / 100)) }}</small
						>
						<n-button
							size="small"
							:disabled="locked || (pageNo + 1) * 100 >= Number(list.total)"
							@click="changePage(pageNo + 1)"
							>下一页</n-button
						>
					</div>
					<select
						class="group-filter"
						aria-label="按客户分组筛选会话"
						:value="groupId"
						:disabled="locked"
						@change="refreshGroups(Number(($event.target as HTMLSelectElement).value))">
						<option :value="0">全部客户分组</option>
						<option v-for="group in groups" :key="group.id" :value="group.id">
							{{ group.name }}（{{ group.count }} 人）
						</option>
					</select>
					<n-input
						v-model:value="search"
						:disabled="locked"
						clearable
						aria-label="搜索客户邮箱或主题"
						placeholder="本页筛选邮箱、公司或主题" />
				</div>
				<div class="group-selection" role="group" aria-label="选择分组客户">
					<label title="只勾选当前筛选结果中的客户">
						<input
							type="checkbox"
							:checked="allChecked"
							:indeterminate="!!groupRecipients.length && !allChecked"
							:disabled="locked || !visibleCustomers.size"
							@change="toggleAllCustomers" />
						全选
					</label>
					<button
						v-if="groupRecipients.length"
						type="button"
						class="clear-selection"
						:disabled="locked"
						@click="checkedCustomers.clear()">
						清空
					</button>
					<button
						type="button"
						class="batch-group"
						:disabled="locked || !groupRecipients.length"
						@click="groupManager?.open()">
						批量分组（{{ groupRecipients.length }}）
					</button>
				</div>
				<ul class="thread-list">
					<li v-for="row in filtered" :key="row.id" :class="{ viewing: row.id === selectedId }">
						<label class="row-check">
							<input
								type="checkbox"
								:aria-label="'勾选客户 ' + row.recipient"
								:checked="checkedCustomers.has(row.recipient.toLowerCase())"
								:disabled="locked"
								@change="toggleCustomer(row.recipient)" />
						</label>
						<button
							class="open-thread"
							type="button"
							:aria-pressed="row.id === selectedId"
							:disabled="locked"
							@click="choose(row.id)">
							<strong class="thread-customer">
								<bdi>{{ row.recipient }}</bdi>
							</strong>
							<small v-if="row.company">{{ row.company }}</small>
							<span>{{ row.subject || '无主题' }}</span>
							<small>
								{{ format(row.updated_at) }} · {{ row.messages.length
								}}{{ row.has_more ? '+' : '' }} 条
								{{ row.unread === 0 && latestIncoming(row) ? ' · 已读' : '' }}
								{{ drafts.has(row.id) ? ' · 草稿' : suggestion(row) ? ' · AI 草稿' : '' }}
							</small>
							<small v-if="row.followup?.status === 'open'" class="plan-tag"
								>{{ row.followup.paused ? '跟进已暂停' : row.followup.date + ' 补件' }} ·
								{{ row.followup.note }}</small
							>
							<small v-if="row.feedback" class="warning">{{
								bounceLabel(row) || feedbackName(row.feedback)
							}}</small>
						</button>
						<div class="row-actions">
							<span v-if="row.unread" class="unread">{{ row.unread }} 未读</span>
							<button
								type="button"
								class="row-group"
								:title="'单独分组 ' + row.recipient"
								:disabled="locked"
								@click="groupOne(row.recipient)">
								分组
							</button>
						</div>
					</li>
				</ul>
				<p v-if="!filtered.length && !busy && !groupProblem" class="empty">
					本页没有匹配的会话。可用上方查找框跨页查邮箱或公司。
				</p>
			</aside>
			<section
				v-if="active"
				ref="threadPanel"
				class="panel thread"
				aria-label="邮件往来"
				tabindex="-1">
				<div class="thread-head">
					<div class="thread-tools">
						<button class="return-list" type="button" :disabled="locked" @click="backToList">
							‹ 返回列表
						</button>
						<button
							v-if="!active.has_more && active.messages[0]?.direction === 'out'"
							type="button"
							@click="locateMessage(true)">
							看原信
						</button>
						<button v-if="active.messages.length > 1" type="button" @click="locateMessage(false)">
							最新消息
						</button>
						<button
							v-if="!reason && !prepared"
							class="write"
							type="button"
							:disabled="locked"
							@click="writeReply">
							{{ supplement ? '写补件' : '写回复' }}
						</button>
					</div>
					<h2>
						<bdi>{{ active.subject || '无主题' }}</bdi>
					</h2>
					<p>
						收件人 · <bdi>{{ active.recipient }}</bdi>
					</p>
					<n-button
						v-if="active.unread && latestIncoming(active)"
						size="small"
						:loading="reading"
						:disabled="locked"
						@click="markRead()">
						标为已读（{{ active.unread }}）
					</n-button>
					<small v-else-if="active.unread === 0 && latestIncoming(active)">已读</small>
					<p v-if="active.company">{{ active.company }}</p>
					<p v-if="active.feedback" class="warning">
						最近反馈 · {{ bounceLabel(active) || feedbackName(active.feedback) }}
						{{ active.feedback_at ? format(active.feedback_at) : '' }}
					</p>
					<div v-if="active.followup || active.can_plan" class="plan">
						<template v-if="active.followup">
							<strong
								>{{
									active.followup.status === 'open'
										? '待补资料'
										: active.followup.status === 'closed'
											? '已结束提醒'
											: '补件已提交'
								}}
								· {{ active.followup.date }}</strong
							>
							<p>原始请求 · {{ active.followup.request }}</p>
							<p>待补事项 · {{ active.followup.note }}</p>
							<p v-if="active.followup.paused" class="warning">{{ active.followup.paused }}</p>
						</template>
						<div v-if="!editingPlan" class="actions">
							<n-button
								v-if="active.can_plan"
								size="small"
								type="primary"
								ghost
								:disabled="locked"
								@click="openPlan"
								>{{ active.followup?.status === 'open' ? '修改提醒' : '登记原信补件' }}</n-button
							>
							<n-button
								v-if="active.followup?.status === 'open'"
								size="small"
								:disabled="locked"
								@click="savePlan(true)"
								>结束提醒</n-button
							>
						</div>
						<form v-else class="plan-form" @submit.prevent="savePlan(false)">
							<label
								>客户原始请求<n-input
									v-model:value="plan.request"
									:disabled="locked"
									maxlength="500"
									placeholder="例如，客户在展会上要求补充产品规格"
							/></label>
							<label
								>待补事项<n-input
									v-model:value="plan.note"
									:disabled="locked"
									maxlength="500"
									placeholder="例如，补充规格和装箱资料"
							/></label>
							<label
								>提醒日期（北京时间）<input
									v-model="plan.date"
									type="date"
									:min="list.today"
									:disabled="locked"
									required
							/></label>
							<div class="actions">
								<n-button
									type="primary"
									attr-type="submit"
									:disabled="locked || !plan.request.trim() || !plan.note.trim() || !plan.date"
									>保存提醒</n-button
								>
								<n-button :disabled="locked" @click="editingPlan = false">取消</n-button
								><small>仅内部可见，保存不会发信。</small>
							</div>
						</form>
					</div>
					<n-button v-if="active.has_more" :disabled="locked" size="small" @click="older"
						>加载更早记录</n-button
					>
				</div>
				<ol ref="history" class="history" tabindex="0" aria-label="往来记录">
					<li
						v-for="message in displayedMessages"
						:key="active.id + '-' + message.id"
						:class="message.direction">
						<small>
							{{ message.direction === 'in' ? '客户来信' : 'Amanda' }}
							· {{ format(message.at) }}
							<span v-if="message.direction === 'out'">{{ deliveryState(message.state) }}</span>
						</small>
						<pre dir="auto">{{ message.message || '暂无可显示的正文。' }}</pre>
						<details v-if="message.quote" class="quoted">
							<summary>引用的原文</summary>
							<pre dir="auto">{{ message.quote }}</pre>
						</details>
					</li>
				</ol>
				<div ref="composePanel" class="compose" tabindex="-1">
					<n-alert v-if="reason" type="warning" role="status">{{ reason }}</n-alert>
					<template v-else-if="!prepared">
						<h2>{{ supplement ? '基于原信补充资料' : '回复客户' }}</h2>
						<amanda-writer
							:key="active.id + '-' + latestIncoming(active)"
							reply
							:disabled="locked || !!pendingInsert"
							:replace="!!draft"
							@apply="value => applyText(value.body)" />
						<select
							v-if="preferences?.presets.length"
							class="group-filter"
							aria-label="插入预设语句"
							:disabled="locked"
							@change="selectPreset($event)">
							<option value="">插入预设语句…</option>
							<option v-for="(p, index) in preferences.presets" :key="index" :value="index">
								{{ p.name }}
							</option>
						</select>
						<div v-if="pendingInsert" class="insert" role="group" aria-label="确认替换草稿">
							<p>如何使用「{{ pendingInsert.name }}」？</p>
							<pre>{{ pendingInsert.body }}</pre>
							<div class="actions">
								<n-button size="small" @click="pendingInsert = undefined">保留现有内容</n-button>
								<n-button size="small" type="primary" :disabled="locked" @click="replaceDraft(true)"
									>追加到末尾</n-button
								>
								<n-button size="small" :disabled="locked" @click="replaceDraft()"
									>确认替换</n-button
								>
							</div>
						</div>
						<div class="actions draft-note">
							<small>{{ draftHint }}</small>
							<n-button
								v-if="canUndo"
								:disabled="locked || !!pendingInsert"
								size="small"
								@click="undoText"
								>撤销插入</n-button
							>
							<n-button
								v-if="showSuggestion"
								:disabled="locked"
								size="small"
								@click="discardSuggestion">
								放弃 AI 草稿
							</n-button>
						</div>
						<textarea
							v-model="draft"
							class="reply-body"
							aria-label="回复正文"
							placeholder="写下回复，签名和退订信息会自动附上。"
							:disabled="locked"
							rows="5"
							maxlength="32000" />
						<div class="actions">
							<small>{{
								bytes > 32000
									? '正文超过 32,000 字节，请缩短。'
									: '切换客户会保留草稿。离开本页后清除。'
							}}</small>
							<n-button
								type="primary"
								:loading="stage === 'preview'"
								:disabled="!canPreview"
								@click="preview">
								{{ supplement ? '预览补件' : '预览回复' }}
							</n-button>
						</div>
					</template>
					<template v-else>
						<h2>{{ supplement ? '确认本次补件' : '确认本次回复' }}</h2>
						<p>发件人 · {{ displayName }} &lt;{{ prepared.sender }}&gt;</p>
						<p>
							收件人 · <bdi>{{ prepared.recipient }}</bdi>
						</p>
						<p>
							主题 · <bdi>{{ prepared.subject }}</bdi>
						</p>
						<pre dir="auto">{{ prepared.body }}</pre>
						<pre class="signature">{{ prepared.footer }}</pre>
						<p v-if="needsRefresh && !busy" role="alert" class="warning">
							邮件记录有更新。请返回修改，核对最新往来后重新预览。
						</p>
						<div class="actions">
							<n-button :disabled="busy" @click="edit">返回修改</n-button>
							<n-button
								type="primary"
								:loading="stage === 'sending'"
								:disabled="busy || needsRefresh"
								@click="send">
								{{ supplement ? '确认发送 1 封补件' : '确认发送 1 封回复' }}
							</n-button>
						</div>
					</template>
				</div>
			</section>
			<p v-else class="panel empty">选择客户查看往来邮件。</p>
		</div>
		<section v-else-if="list" class="panel empty">
			<h2>
				{{
					query || groupId
						? '没有匹配的会话'
						: view === 'due'
							? '今日暂无待跟进事项'
							: view === 'plans'
								? '暂无待办'
								: view === 'feedback'
									? '暂无退信、拒收、退订或投诉记录'
									: view === 'waiting'
										? '暂无仅发未回的邮件'
										: view === 'all'
											? '暂无邮件往来'
											: '暂无客户回复'
				}}
			</h2>
			<n-button v-if="pageNo" :disabled="locked" @click="changePage(0)">返回首页</n-button>
			<template v-else-if="query || groupId">
				<p v-if="query">
					公司名只查「客户开发」已关联的邮箱。仅在表格里填过公司名，请改用邮箱查找。
				</p>
				<template v-if="view !== 'all' || groupId">
					<p>可在所有分组中继续查找，包含仅发未回的邮件。</p>
					<n-button :disabled="locked" @click="expandSearch">查全部往来</n-button>
				</template>
			</template>
			<p v-else-if="!view">
				可以点击「立即同步」检查 Amanda 的新回复。刷新记录只会读取已保存的会话。
			</p>
		</section>
		<p v-else-if="busy" role="status">正在读取会话…</p>
	</main>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { useGlobalStore, useUserStore } from '@/store'
import GroupManager from '@/views/mail-groups/GroupManager.vue'
import QuickGroups from '@/views/mail-groups/QuickGroups.vue'
import AmandaWriter from '../market/task/components/AmandaWriter.vue'
import { readGroups, type GroupInfo } from '@/views/mail-groups/groups'
import { NoAccess, requestHealth, ReviewRefused } from '@/views/overview/mail-health'
import {
	bounceLabel,
	displayName,
	dispositions,
	mailbox,
	matchesReceipt,
} from '../market/task/amanda'
import { inbox, refreshInbox } from './inbox'
import ReplySettings from './ReplySettings.vue'
import type { Preferences } from './preferences'
import {
	latestIncoming,
	splitQuotedReply,
	readThreads,
	replyHold,
	validPreview,
	type MailThread,
	type ThreadList,
	type ReplyPreview,
} from './thread'

const user = useUserStore()
const layout = useGlobalStore()
const list = shallowRef<ThreadList>()
const preferences = shallowRef<Preferences>()
const pendingInsert = shallowRef<Preferences['presets'][number]>()
const stage = ref<
	'idle' | 'loading' | 'syncing' | 'groups' | 'updatingGroups' | 'preview' | 'sending' | 'reading'
>('idle')
const reading = computed(() => stage.value === 'reading')
const busy = computed(() => stage.value !== 'idle')
const locked = computed(() => busy.value || !!prepared.value)
const search = ref('')
const tabs = [
	{ id: '', name: '客户来信' },
	{ id: 'due', name: '今日待跟进' },
	{ id: 'plans', name: '全部待办' },
	{ id: 'waiting', name: '仅发未回' },
	{ id: 'feedback', name: '退信与退订' },
	{ id: 'all', name: '全部往来' },
]
const view = ref('')
const lookup = ref('')
const query = ref('')
const pageNo = ref(0)
const editingPlan = ref(false)
const plan = ref({ request: '', note: '', date: '', version: 0 })
function threadInput(sync: boolean) {
	return {
		sync,
		...(view.value ? { view: view.value } : {}),
		...(pageNo.value ? { page: pageNo.value } : {}),
		...(query.value ? { query: query.value } : {}),
		...(groupId.value ? { group_id: groupId.value } : {}),
	}
}
function feedbackName(key: string) {
	const labels: Record<string, string> = {
		hard_bounce: '永久退信',
		soft_bounce: '临时退信',
		policy_rejection: '策略拒收',
		complaint: '投诉',
		unsubscribe: '退订',
	}
	return labels[key] ?? '请核查反馈'
}
function switchView(next: string) {
	if (locked.value) return
	view.value = next
	return changePage(0)
}
function changePage(index: number) {
	if (locked.value) return
	pageNo.value = index
	checkedCustomers.value.clear()
	search.value = ''
	return load(false)
}
function searchAll() {
	if (locked.value) return
	query.value = lookup.value.trim()
	return changePage(0)
}
function expandSearch() {
	if (locked.value) return
	groupId.value = 0
	view.value = 'all'
	return searchAll()
}
function clearFilters() {
	if (locked.value) return
	groupId.value = 0
	lookup.value = ''
	return searchAll()
}
const groups = shallowRef<GroupInfo[]>([])
const groupId = ref(0)
const members = shallowRef(new Set<string>())
const groupProblem = ref('')
const selectedId = ref('')
const prepared = shallowRef<ReplyPreview>()
const notice = ref('')
const problem = ref('')
const history = ref<HTMLOListElement>()
const threadPanel = ref<HTMLElement>()
const customerList = ref<HTMLElement>()
const composePanel = ref<HTMLElement>()
const showTools = ref(false)
const drafts = ref(new Map<string, string>())
const dismissed = ref(new Map<string, string>())
const needsRefresh = ref(false)
const refreshProblem = ref('')
const unresolved = ref(new Set<string>())
const filtered = computed(() => {
	const query = search.value.trim().toLowerCase()
	return (list.value?.threads ?? []).filter(
		t =>
			(!groupId.value || members.value.has(t.recipient.toLowerCase())) &&
			(!query ||
				t.recipient.toLowerCase().includes(query) ||
				t.company?.toLowerCase().includes(query) ||
				t.subject.toLowerCase().includes(query))
	)
})
const active = computed(() => filtered.value.find(t => t.id === selectedId.value))
const firstUnread = computed(() => filtered.value.find(t => t.unread && latestIncoming(t)))
const displayedMessages = computed(() =>
	(active.value?.messages ?? []).map(m => ({
		...m,
		...(m.direction === 'in' ? splitQuotedReply(m.body) : { message: m.body, quote: '' }),
	}))
)
const supplement = computed(
	() =>
		!!active.value &&
		!latestIncoming(active.value) &&
		active.value.followup?.status === 'open' &&
		!!active.value.can_plan
)
watch(
	() => active.value?.id,
	() => {
		editingPlan.value = false
	},
	{ flush: 'sync' }
)
function openPlan() {
	if (locked.value || !active.value?.can_plan) return
	const p = active.value.followup
	plan.value = {
		request: p?.request ?? '',
		note: p?.note ?? '',
		date: p?.date && p.date >= (list.value?.today ?? '') ? p.date : (list.value?.today ?? ''),
		version: p?.version ?? 0,
	}
	editingPlan.value = true
}
async function savePlan(close: boolean) {
	const t = active.value
	if (locked.value || !t || (!close && !editingPlan.value)) return
	const version = ++revision
	stage.value = 'loading'
	problem.value = ''
	try {
		const input = close
			? { action: 'close', version: t.followup?.version }
			: { action: 'save', ...plan.value }
		const ok = await request('amanda_followup', { thread_id: t.id, ...input })
		if (version !== revision) return
		if (ok !== true) throw new Error()
		editingPlan.value = false
		notice.value = close ? '已结束提醒。' : '补件提醒已保存，到期后请人工核对。未发送邮件。'
		stage.value = 'idle'
		await load(false, true)
	} catch (error) {
		if (version === revision) problem.value = failure(error, '未能保存，请刷新后核对最新记录。')
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
async function older() {
	const t = active.value
	if (locked.value || !t?.has_more || !t.before) return
	const version = ++revision
	stage.value = 'loading'
	try {
		const previous = readThreads(
			await request('amanda_threads', { history: t.id, before: t.before })
		).threads[0]
		if (version !== revision || active.value !== t || !list.value) return
		if (!previous || previous.id !== t.id || previous.recipient !== t.recipient) throw new Error()
		const ids = new Set(t.messages.map(m => m.id))
		const messages = [...previous.messages.filter(m => !ids.has(m.id)), ...t.messages].sort(
			(a, b) => a.at - b.at || a.id.length - b.id.length || a.id.localeCompare(b.id)
		)
		list.value = {
			...list.value,
			threads: list.value.threads.map(row =>
				row.id !== t.id
					? row
					: { ...row, messages, has_more: previous.has_more, before: previous.before }
			),
		}
		await nextTick()
		if (history.value) history.value.scrollTop = 0
	} catch {
		if (version === revision) problem.value = '无法读取更早记录，请刷新重试。'
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
// Opening a conversation marks it read. Grouping works only on explicit
// email selections and must never depend on the currently displayed thread.
const groupManager = ref<InstanceType<typeof GroupManager>>()
const quickGroups = ref<InstanceType<typeof QuickGroups>>()
function groupsChanged() {
	void quickGroups.value?.refresh()
	void refreshGroups()
}
function chooseQuickGroup(id: number) {
	if (locked.value) return
	if (id && groupRecipients.value.length) return groupManager.value?.openGroup(id)
	return refreshGroups(id)
}
const checkedCustomers = ref(new Set<string>())
const visibleCustomers = computed(() => {
	const byEmail = new Map<string, string>()
	for (const row of filtered.value) {
		const key = row.recipient.toLowerCase()
		if (!byEmail.has(key)) byEmail.set(key, row.recipient)
	}
	return byEmail
})
const groupRecipients = computed(() =>
	Array.from(visibleCustomers.value)
		.filter(([key]) => checkedCustomers.value.has(key))
		.map(([, recipient]) => recipient)
)
const allChecked = computed(
	() =>
		visibleCustomers.value.size > 0 && groupRecipients.value.length === visibleCustomers.value.size
)
watch(
	visibleCustomers,
	visible => {
		for (const email of checkedCustomers.value) {
			if (!visible.has(email)) checkedCustomers.value.delete(email)
		}
	},
	{ flush: 'sync' }
)
function toggleCustomer(email: string) {
	const key = email.toLowerCase()
	if (locked.value || !visibleCustomers.value.has(key)) return
	if (!checkedCustomers.value.delete(key)) checkedCustomers.value.add(key)
}
function toggleAllCustomers() {
	if (locked.value) return
	checkedCustomers.value = allChecked.value
		? new Set<string>()
		: new Set(visibleCustomers.value.keys())
}
function groupOne(email: string) {
	if (!locked.value && visibleCustomers.value.has(email.toLowerCase()))
		return groupManager.value?.openFor(email)
}
function suggestion(row: MailThread) {
	if (
		row.draft_state !== 'ready' ||
		!row.draft?.trim() ||
		!row.can_reply ||
		row.block_reason ||
		!inbox.value?.ai_enabled ||
		dismissed.value.get(row.id) === latestIncoming(row)
	)
		return ''
	return row.draft
}
const showSuggestion = computed(
	() => !!active.value && !drafts.value.has(active.value.id) && !!suggestion(active.value)
)
const draftHint = computed(() => {
	const row = active.value
	if (!row) return ''
	if (!inbox.value?.ai_enabled) return '可以手写或插入预设，预览不会发信。'
	if (showSuggestion.value) return 'AI 根据邮件往来拟写，请核对内容后再预览。'
	if (drafts.value.has(row.id)) return '已保留你的编辑。AI 不会覆盖当前内容。'
	if (dismissed.value.get(row.id) === latestIncoming(row)) return '已放弃本次建议，可自行撰写。'
	if (row.draft_state === 'disabled') return 'AI 回复未启用'
	if (row.draft_state === 'pending') return 'AI 正在拟写。你也可以直接输入，现有内容会保留。'
	if (row.draft_state === 'failed') return 'AI 草稿生成失败，请手动回复。'
	return '手动回复需要预览并确认。'
})
function discardSuggestion() {
	if (locked.value || !active.value || !showSuggestion.value) return
	dismissed.value.set(active.value.id, latestIncoming(active.value))
}
const draft = computed({
	get: () => (active.value ? (drafts.value.get(selectedId.value) ?? suggestion(active.value)) : ''),
	set: (value: string) => {
		if (busy.value || !active.value) return
		prepared.value = undefined
		if (value) drafts.value.set(selectedId.value, value)
		else {
			drafts.value.delete(selectedId.value)
			dismissed.value.set(active.value.id, latestIncoming(active.value))
		}
	},
})
const body = computed(() => draft.value.replace(/\r\n?/g, '\n').trim())
watch(
	[active, preferences, draft],
	() => {
		pendingInsert.value = undefined
	},
	{ flush: 'sync' }
)
function selectPreset(event: Event) {
	const select = event.target as HTMLSelectElement
	const key = select.value
	select.value = ''
	if (!key || !active.value || locked.value || reason.value) return
	const value = preferences.value?.presets[Number(key)]
	if (!value) return
	if (draft.value) pendingInsert.value = value
	else applyText(value.body)
}
const undo = shallowRef<{ id: string; before: string; after: string }>()
const canUndo = computed(
	() => !!undo.value && undo.value.id === active.value?.id && draft.value === undo.value.after
)
function applyText(value: string) {
	const id = active.value?.id
	if (locked.value || !id || reason.value || draft.value === value) return
	const before = draft.value
	draft.value = value
	undo.value = { id, before, after: value }
}
watch(
	[draft, () => active.value?.id],
	() => {
		undo.value = undefined
	},
	{ flush: 'sync' }
)
function undoText() {
	if (!undo.value || !canUndo.value || locked.value || pendingInsert.value) return
	draft.value = undo.value.before
	undo.value = undefined
}
function replaceDraft(append = false) {
	if (!pendingInsert.value || locked.value || !active.value || reason.value) return
	const prefix = append && draft.value.trim() ? draft.value.trimEnd() + '\n\n' : ''
	applyText(prefix + pendingInsert.value.body)
	pendingInsert.value = undefined
}
const bytes = computed(() => new TextEncoder().encode(body.value).length)
const reason = computed(() => {
	if (!active.value || !list.value) return '请先选择会话。'
	if (unresolved.value.has(active.value.id))
		return '上一次提交结果待核实，请检查已发送记录，避免重复发送。'
	return replyHold(active.value, list.value)
})
const canPreview = computed(
	() =>
		!locked.value &&
		!editingPlan.value &&
		!pendingInsert.value &&
		!needsRefresh.value &&
		!reason.value &&
		!!body.value &&
		bytes.value <= 32000
)
const date = new Intl.DateTimeFormat('zh-CN', {
	month: '2-digit',
	day: '2-digit',
	hour: '2-digit',
	minute: '2-digit',
	hour12: false,
})
const format = (seconds: number) => date.format(seconds * 1000)
function deliveryState(state: string) {
	return Object.hasOwn(dispositions, state) ? dispositions[state as keyof typeof dispositions] : ''
}
function showPanel(el?: HTMLElement) {
	el?.focus({ preventScroll: true })
	el?.scrollIntoView({ block: 'start' })
}
function backToList() {
	if (locked.value) return
	showPanel(customerList.value)
	customerList.value?.querySelector('.viewing .open-thread')?.scrollIntoView({ block: 'nearest' })
}
function positionHistory(first: boolean) {
	const el = history.value
	const row = first ? el?.firstElementChild : el?.lastElementChild
	if (!el || !row) return
	if (first || row.clientHeight > el.clientHeight)
		el.scrollTop += row.getBoundingClientRect().top - el.getBoundingClientRect().top - 12
	else el.scrollTop = el.scrollHeight
}
function locateMessage(first: boolean) {
	positionHistory(first)
	showPanel(history.value)
}
function writeReply() {
	if (locked.value || reason.value) return
	const input = composePanel.value?.querySelector('textarea')
	input?.focus({ preventScroll: true })
	input?.scrollIntoView({ block: 'center' })
}
function choose(id: string) {
	if (locked.value || !filtered.value.some(t => t.id === id)) return
	selectedId.value = id
	problem.value = ''
	if (window.matchMedia?.('(max-width: 960px)').matches)
		void nextTick(() => {
			if (active.value?.id === id) showPanel(threadPanel.value)
		})
	return markRead()
}
async function markRead() {
	const row = active.value
	if (!row?.unread || locked.value) return
	const through = latestIncoming(row)
	if (!through) return
	const version = ++revision
	stage.value = 'reading'
	problem.value = ''
	try {
		await nextTick()
		if (version !== revision || active.value !== row) return
		const ok = await refreshInbox({ thread_id: row.id, through_id: through })
		if (version !== revision) return
		if (ok) needsRefresh.value = true
		else problem.value = '未能标记已读，请点击「标为已读」重试。'
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
watch(
	() => [active.value?.id, active.value?.messages.at(-1)?.id].join(':'),
	async () => {
		await nextTick()
		positionHistory(false)
	}
)
let revision = 0
let controller: AbortController | undefined
let lastRevision = inbox.value?.revision
watch(
	inbox,
	(status, previous) => {
		if (!status) return
		if (previous && previous.sync_error !== status.sync_error) needsRefresh.value = true
		if (status.revision !== lastRevision && (lastRevision || list.value)) needsRefresh.value = true
		lastRevision = status.revision
	},
	{ flush: 'sync' }
)

// Never replace a prepared reply, change a destination under an active draft,
// or toggle the editor's disabled state while a background refresh is running.
watch([needsRefresh, locked, inbox], async ([changed, blocked], _, cleanup) => {
	if (!changed || blocked || !user.isLogin || !user.login.token) return
	const version = revision
	const task = new AbortController()
	const timer = window.setTimeout(() => task.abort(), 20000)
	let cancelled = false
	cleanup(() => {
		cancelled = true
		task.abort()
		window.clearTimeout(timer)
	})
	try {
		const next = readThreads(
			await requestHealth('amanda_threads', threadInput(false), user.login.token, task.signal)
		)
		if (cancelled || version !== revision || locked.value) return
		task.signal.throwIfAborted()
		acceptThreads(next)
	} catch {
		if (!cancelled && version === revision)
			refreshProblem.value = '更新邮件记录失败，请刷新记录后重新核对。'
	} finally {
		window.clearTimeout(timer)
	}
})
function acceptThreads(next: ThreadList) {
	for (const row of next.threads) {
		const previous = list.value?.threads.find(item => item.id === row.id)
		if (previous && previous.recipient !== row.recipient) throw new Error('Thread identity changed')
	}
	list.value = next
	if (!next.threads.some(t => t.id === selectedId.value))
		selectedId.value = drafts.value.has(selectedId.value) ? '' : (filtered.value[0]?.id ?? '')
	needsRefresh.value = false
	refreshProblem.value = ''
}
type Action =
	| 'amanda_followup'
	| 'amanda_threads'
	| 'amanda_groups'
	| 'amanda_reply_preview'
	| 'amanda_reply_dispatch'
async function request(action: Action, input: object) {
	if (!user.isLogin || !user.login.token) throw new NoAccess()
	const task = new AbortController()
	controller = task
	const timer = window.setTimeout(() => task.abort(), 60000)
	try {
		const data = await requestHealth(action, input, user.login.token, task.signal)
		task.signal.throwIfAborted()
		return data
	} finally {
		window.clearTimeout(timer)
		if (controller === task) controller = undefined
	}
}
function failure(error: unknown, fallback: string) {
	if (error instanceof NoAccess) return '请用负责人账号登录后查看邮件回复。'
	if (error instanceof ReviewRefused && error.message) return error.message
	return fallback
}
async function readFilter(version: number, reloadList: boolean) {
	groupProblem.value = ''
	try {
		if (reloadList) {
			const data = readGroups(await request('amanda_groups', { action: 'list' }))
			if (version !== revision) return
			if (data.group_id !== 0) throw new Error('Unexpected group')
			groups.value = data.groups
			if (groupId.value && !groups.value.some(g => g.id === groupId.value)) {
				groupId.value = 0
				groupProblem.value = '该分组已删除，已恢复显示全部客户。'
			}
		}
		const id = groupId.value
		if (!id) {
			members.value = new Set()
			return
		}
		const data = readGroups(await request('amanda_groups', { action: 'members', group_id: id }))
		if (version !== revision) return
		if (data.group_id !== id) throw new Error('Unexpected group')
		groups.value = data.groups
		members.value = new Set(data.recipients.map(address => address.toLowerCase()))
	} catch (error) {
		if (version !== revision) return
		members.value = new Set()
		groupProblem.value = failure(error, '无法读取客户分组，请刷新记录后重试。')
	}
}
async function refreshGroups(id?: number) {
	// Keep the manager open after edits. A second edit supersedes only the
	// previous read of the filter, never another request or a reply preview.
	if (id === undefined && stage.value === 'updatingGroups') controller?.abort()
	else if (locked.value || (id !== undefined && id !== 0 && !groups.value.some(g => g.id === id)))
		return
	const version = ++revision
	stage.value = id === undefined ? 'updatingGroups' : 'groups'
	if (id !== undefined) {
		groupId.value = id
		members.value = new Set()
	}
	try {
		await readFilter(version, id === undefined)
		if (version === revision && list.value?.total !== undefined) {
			pageNo.value = 0
			const next = readThreads(await request('amanda_threads', threadInput(false)))
			if (version === revision) acceptThreads(next)
		}
	} catch {
		if (version === revision) groupProblem.value = '无法更新分组会话，请刷新记录。'
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
async function load(sync: boolean, afterSend = false) {
	if (locked.value) return
	const version = ++revision
	stage.value = sync ? 'syncing' : 'loading'
	const atStart = lastRevision
	problem.value = ''
	if (!afterSend) notice.value = ''
	try {
		const next = readThreads(await request('amanda_threads', threadInput(sync)))
		if (version !== revision) return
		await readFilter(version, true)
		if (version !== revision) return
		if (list.value) void quickGroups.value?.refresh()
		acceptThreads(next)
		if (atStart && lastRevision !== atStart) needsRefresh.value = true
		if (sync || afterSend) void refreshInbox()
		if (sync)
			notice.value =
				'已检查 ' + next.scanned + ' 封来信，新增 ' + next.synced + ' 封匹配的客户回复。'
	} catch (error) {
		if (version !== revision) return
		list.value = undefined
		problem.value = failure(
			error,
			sync ? '同步未完成，请刷新后台记录核对。' : '暂时无法读取邮件回复，请刷新记录。'
		)
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
function edit() {
	if (busy.value) return
	if (needsRefresh.value && prepared.value)
		drafts.value.set(prepared.value.thread_id, prepared.value.body)
	prepared.value = undefined
	void nextTick(() => showPanel(composePanel.value))
}
async function preview() {
	const thread = active.value
	if (!thread || !canPreview.value) return
	const version = ++revision
	const input = {
		thread_id: thread.id,
		body: body.value,
		...(supplement.value ? { followup_version: thread.followup?.version } : {}),
	}
	stage.value = 'preview'
	problem.value = ''
	notice.value = ''
	try {
		const value = await request('amanda_reply_preview', input)
		if (version !== revision || active.value !== thread || body.value !== input.body) return
		if (!validPreview(value, thread, input.body, Date.now() / 1000))
			throw new Error('Preview changed')
		prepared.value = value
		await nextTick()
		if (prepared.value === value) showPanel(composePanel.value)
	} catch (error) {
		if (version === revision)
			problem.value = failure(error, '预览失败，请刷新记录后重新核对收件人和正文。')
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
async function send() {
	const thread = active.value
	const reviewed = prepared.value
	if (!thread || !reviewed || busy.value || reason.value || needsRefresh.value) return
	if (!validPreview(reviewed, thread, body.value, Date.now() / 1000)) {
		edit()
		problem.value = '预览已过期或内容有变，请重新预览。'
		return
	}
	const version = ++revision
	stage.value = 'sending'
	problem.value = ''
	notice.value = ''
	try {
		const receipt = await request('amanda_reply_dispatch', {
			thread_id: thread.id,
			body: reviewed.body,
			...(supplement.value ? { followup_version: thread.followup?.version } : {}),
			fingerprint: reviewed.fingerprint,
			confirmed: true,
		})
		if (version !== revision) return
		if (!matchesReceipt(receipt, thread.recipient)) throw new Error('Receipt mismatch')
		if (receipt.state === 'unknown' || receipt.state === 'sending') unresolved.value.add(thread.id)
		notice.value =
			dispositions[receipt.state as keyof typeof dispositions] + ' · ' + thread.recipient
	} catch (error) {
		if (version !== revision) return
		unresolved.value.add(thread.id)
		notice.value = failure(error, '未能核实本封回执，请核对已发送记录。系统不会重发。')
	}
	if (version !== revision) return
	drafts.value.delete(thread.id)
	dismissed.value.set(thread.id, latestIncoming(thread))
	prepared.value = undefined
	stage.value = 'idle'
	await load(false, true)
}
function clearSession() {
	revision++
	controller?.abort()
	stage.value = 'idle'
	list.value = undefined
	prepared.value = undefined
	selectedId.value = ''
	checkedCustomers.value.clear()
	notice.value = ''
	problem.value = ''
	search.value = ''
	lookup.value = query.value = view.value = ''
	pageNo.value = 0
	editingPlan.value = false
	plan.value = { request: '', note: '', date: '', version: 0 }
	groups.value = []
	groupId.value = 0
	members.value = new Set()
	groupProblem.value = ''
	drafts.value.clear()
	undo.value = undefined
	preferences.value = undefined
	pendingInsert.value = undefined
	dismissed.value.clear()
	lastRevision = undefined
	needsRefresh.value = false
	refreshProblem.value = ''
	unresolved.value.clear()
}
watch(
	() => [user.isLogin, user.login.token],
	() => {
		clearSession()
		if (user.isLogin) void load(false)
	},
	{ flush: 'sync' }
)
// Reply drafts stay in memory only. Warn before leaving instead of persisting
// customer correspondence in browser storage on a shared device.
function protectDraft(event: BeforeUnloadEvent) {
	if (!drafts.value.size && stage.value !== 'sending') return
	event.preventDefault()
	event.returnValue = ''
}
onMounted(() => {
	window.addEventListener('beforeunload', protectDraft)
	if (window.matchMedia('(max-width: 640px)').matches && !layout.isCollapse) layout.setCollapse()
	void load(false)
})
onBeforeRouteLeave(() => {
	if (stage.value === 'sending') return false
	return !drafts.value.size || window.confirm('还有未发送的回复，离开本页将清除草稿。确定离开吗？')
})
onUnmounted(() => {
	window.removeEventListener?.('beforeunload', protectDraft)
	clearSession()
})
</script>

<style scoped>
.mail-tabs,
.lookup,
.pager {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 8px;
	margin-bottom: 12px;
}
.pager {
	justify-content: space-between;
}
.mail-tabs {
	border-bottom: 1px solid var(--color-border-1);
}
.mail-tabs button {
	padding: 8px 10px;
	border: 0;
	border-bottom: 2px solid transparent;
	background: none;
	cursor: pointer;
	color: inherit;
	font: inherit;
}
.mail-tabs button[aria-pressed='true'] {
	color: var(--color-primary-hover-1);
	border-bottom-color: currentColor;
	font-weight: 600;
}
.lookup input,
.plan input[type='date'] {
	padding: 7px 10px;
	min-width: 0;
	border: 1px solid var(--color-border-1);
	background: var(--color-bg-1);
	color: inherit;
	border-radius: 4px;
}
.lookup input {
	flex: 1 1 200px;
	max-width: 330px;
}
.plan {
	margin: 10px 0;
	padding: 12px;
	border-left: 3px solid var(--color-primary-1);
	background: var(--color-bg-2);
}
.plan-form,
.plan-form label {
	display: grid;
	gap: 8px;
	min-width: 0;
	grid-template-columns: minmax(0, 1fr);
}
.plan-form {
	margin-top: 8px;
}
.plan .actions {
	margin-top: 6px;
}
.plan-tag {
	color: var(--color-primary-hover-1);
	white-space: normal;
}

:global(body:has(.reply-workspace)) {
	min-width: 0;
}
.reply-workspace {
	padding: 22px;
	line-height: 1.55;
	font-size: 14px;
	overflow-wrap: anywhere;
}
h1,
h2 {
	margin: 0;
	font-weight: 600;
}
h1 {
	font-size: 22px;
}
h2 {
	font-size: 16px;
}
.reply-head,
.actions {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	gap: 12px;
}
.reply-head,
.compose .actions {
	justify-content: space-between;
}
.identity,
.note,
small,
.thread-head p,
.thread-list span,
.empty p {
	color: var(--color-text-2);
}
.note,
.notice {
	margin: 12px 0;
}
.note a {
	color: var(--color-primary-hover-1);
	text-decoration: underline;
	text-underline-offset: 3px;
	white-space: nowrap;
}
.empty p {
	margin: 8px auto;
}
.notice {
	color: var(--color-primary-hover-1);
}
.sync-state {
	margin-top: 14px;
}
.warning {
	color: #be2439;
}
.thread-customer {
	display: flex;
	align-items: flex-start;
	justify-content: space-between;
	gap: 6px;
}
.thread-list .unread {
	flex: none;
	background: #c62439;
	border-radius: 12px;
	font-size: 12px;
	color: white;
	padding: 1px 7px;
}
.draft-note small {
	flex: 1 1 192px;
}
.insert {
	background: var(--color-bg-2);
	padding: 12px;
	border-radius: 6px;
}
.insert pre {
	margin: 8px 0;
}
.reply-grid {
	display: grid;
	grid-template-columns: minmax(290px, 30%) minmax(0, 1fr);
	gap: 16px;
	align-items: start;
}
.panel {
	min-width: 0;
	border: 1px solid var(--color-border-1);
	border-radius: 10px;
	background: var(--color-bg-1);
}
.empty {
	text-align: center;
	padding: 38px 14px;
}
.thread-head,
.search,
.compose {
	padding: 16px;
}
.thread-head,
.search {
	border-bottom: 1px solid var(--color-border-1);
}
.list-heading,
.heading-line,
.thread-tools {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	justify-content: space-between;
	gap: 4px;
}
.list-heading {
	margin-bottom: 8px;
}
.mobile-more,
.return-list {
	display: none;
}
.thread-tools {
	justify-content: flex-start;
	margin-bottom: 8px;
}
.thread-tools button,
.list-heading button,
.mobile-more,
.quoted summary {
	background: none;
	border: 0;
	color: var(--color-primary-hover-1);
	cursor: pointer;
	padding: 4px 6px;
	font: inherit;
	font-size: 13px;
	min-height: 32px;
}
.thread-tools button:hover,
.list-heading button:hover,
.mobile-more:hover {
	background: var(--color-primary-2);
	border-radius: 4px;
}
.thread-tools .write {
	background: var(--color-primary-2);
	border-radius: 4px;
	margin-left: auto;
	padding-inline: 12px;
	font-weight: 600;
}
.thread-tools button:disabled,
.list-heading button:disabled {
	color: var(--color-text-3);
	cursor: default;
}
.thread,
.reply-grid aside,
.history,
.compose {
	scroll-margin-top: 56px;
}
.quoted {
	margin-top: 6px;
}
.quoted pre {
	color: var(--color-text-2);
	border-left: 2px solid var(--color-border-1);
	border-radius: 0;
}
.quoted summary {
	width: fit-content;
}
.group-filter {
	width: 100%;
	min-width: 0;
	height: 34px;
	padding: 0 8px;
	margin-bottom: 10px;
	color: inherit;
	background: var(--color-bg-1);
	border: 1px solid var(--color-border-1);
	border-radius: 4px;
	text-overflow: ellipsis;
}
.thread-list,
.history {
	list-style: none;
	overflow: auto;
}
.thread-list {
	max-height: 62vh;
}
.group-selection {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 4px;
	padding: 6px 10px 6px 0;
	border-bottom: 1px solid var(--color-border-1);
	font-size: 13px;
}
.group-selection label,
.row-check {
	display: flex;
	align-items: center;
	cursor: pointer;
	min-height: 36px;
}
.group-selection input,
.row-check input {
	width: 17px;
	height: 17px;
	margin: 0 8px 0 13px;
	cursor: pointer;
	accent-color: var(--color-primary-1);
}
.group-selection button,
.row-group {
	color: var(--color-primary-hover-1);
	background: var(--color-bg-1);
	border: 1px solid currentColor;
	border-radius: 5px;
	min-height: 32px;
	cursor: pointer;
	white-space: nowrap;
	padding: 4px 10px;
	font-size: 13px;
}
.group-selection .clear-selection {
	color: var(--color-text-2);
	border: 0;
	padding-inline: 6px;
}
.group-selection .batch-group {
	margin-left: auto;
}
.group-selection button:disabled,
.thread-list .row-group:disabled {
	cursor: default;
	color: var(--color-text-3);
	border-color: var(--color-border-1);
}
.group-selection button:enabled:hover,
.row-group:enabled:hover {
	background: var(--color-primary-2);
}
.thread-list li {
	display: grid;
	grid-template-columns: 40px minmax(0, 1fr) auto;
	align-items: stretch;
	border-bottom: 1px solid var(--color-border-1);
}
.thread-list li:hover {
	background: var(--color-bg-2);
}
.thread-list li.viewing {
	background: var(--color-primary-2);
	box-shadow: inset 3px 0 var(--color-primary-1);
}
.row-actions {
	grid-area: 1 / 3;
	display: flex;
	flex-direction: column;
	align-items: flex-end;
	gap: 8px;
	padding: 10px 10px 10px 6px;
}
.row-group {
	margin-top: auto;
}
.thread-list .open-thread {
	grid-area: 1 / 2;
	background: transparent;
	border: 0;
	text-align: left;
	cursor: pointer;
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 5px;
	width: 100%;
	padding: 12px 0;
	color: inherit;
	line-height: 1.5;
}
.thread-customer bdi {
	min-width: 0;
	overflow-wrap: anywhere;
}
.thread-list button:focus-visible {
	outline: 2px solid var(--color-primary-1);
	outline-offset: -3px;
}
.thread-list button:disabled {
	cursor: default;
}
.thread-list span {
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
}
.history {
	display: flex;
	flex-direction: column;
	gap: 14px;
	max-height: 40vh;
	padding: 16px;
	margin: 0;
}
.history li {
	max-width: 92%;
	align-self: flex-start;
}
.history li.out {
	align-self: flex-end;
}
.history li.out small {
	display: block;
	text-align: right;
}
pre {
	font: inherit;
	white-space: pre-wrap;
	overflow-wrap: anywhere;
	unicode-bidi: plaintext;
}
.history pre {
	background: var(--color-bg-2);
	border-radius: 10px;
	padding: 12px 14px;
	margin-top: 4px;
}
.history .out pre {
	background: var(--color-primary-2);
}
.compose {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 10px;
	border-top: 1px solid var(--color-border-1);
}
.reply-body {
	width: 100%;
	min-width: 0;
	box-sizing: border-box;
	min-height: 120px;
	max-height: max(160px, min(40vh, 380px));
	padding: 10px 12px;
	border-radius: 6px;
	border: 1px solid var(--color-border-2);
	color: var(--color-text-1);
	background: var(--color-bg-1);
	font: inherit;
	line-height: 1.5;
	overflow-wrap: anywhere;
	resize: vertical;
	field-sizing: content;
}
.reply-body:focus {
	outline: 2px solid var(--color-primary-1);
	outline-offset: 1px;
}
.signature {
	padding-top: 10px;
	color: var(--color-text-2);
	border-top: 1px solid var(--color-border-1);
}
@media (max-width: 960px) {
	.reply-grid {
		grid-template-columns: minmax(0, 1fr);
	}
	.reply-workspace {
		padding: 16px;
	}
	.thread-list {
		max-height: 44vh;
	}
	.return-list {
		display: block;
	}
	.thread-tools button,
	.list-heading button,
	.quoted summary {
		min-height: 40px;
	}
	.thread-tools button {
		padding-inline: 5px;
	}
	.compose :deep(.n-button) {
		min-height: 40px;
	}
	.reply-body,
	.search :deep(input),
	.group-filter,
	.lookup input,
	.plan input {
		font-size: 16px;
	}
	.group-filter {
		min-height: 40px;
	}
	.thread-list .open-thread {
		gap: 2px;
		padding: 10px 0;
	}
	.row-group,
	.group-selection button {
		min-height: 36px;
	}
}
@media (max-width: 640px) {
	.reply-workspace {
		padding: 12px;
	}
	.mail-heading {
		width: 100%;
	}
	.mobile-more {
		display: block;
		min-height: 40px;
	}
	.reply-workspace:not(.expanded) .reply-head .identity,
	.reply-workspace:not(.expanded) .reply-head .actions,
	.reply-workspace:not(.expanded) .sync-time {
		display: none;
	}
	.note {
		margin: 6px 0;
		font-size: 13px;
	}
	.reply-workspace:not(.expanded) :deep(.mode-line) {
		margin-top: 0;
	}
	.sync-state {
		margin: 6px 0;
	}
	.mail-tabs {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0;
	}
	.mail-tabs button {
		min-height: 38px;
		font-size: 13px;
		padding-inline: 2px;
	}
	.actions {
		gap: 8px;
	}
	.lookup input {
		flex: 1 1 140px;
		width: 100%;
	}
	.thread-tools {
		gap: 0;
	}
	.thread-tools button {
		padding-inline: 4px;
	}
	.compose .actions > .n-button {
		flex: 1 1 auto;
	}
	.compose .actions small {
		flex-basis: 100%;
	}
	.history {
		max-height: 44vh;
	}
	.history pre {
		padding: 10px;
	}
	.thread-head,
	.search,
	.compose,
	.history {
		padding: 12px;
	}
	.history li {
		max-width: 100%;
	}
	:global(body:has(.reply-workspace) .n-layout-header) {
		padding-inline: 6px;
	}
	:global(body:has(.reply-workspace) .header-left > :not(:first-child)) {
		display: none;
	}
	:global(body:has(.reply-workspace) .header-right) {
		gap: 2px;
	}
	:global(body:has(.reply-workspace) .n-layout-header .icon-btn) {
		width: 32px;
	}
}
</style>

<template>
	<n-card v-if="!hidden" class="health" size="small">
		<header class="toolbar">
			<div>
				<h2>发信监控</h2>
				<p class="hint">按 UTC 统计。Resend 邮箱共用渠道上限，Workspace 上限含跟进邮件。</p>
			</div>
			<div class="actions">
				<n-button size="small" :loading="busy" :disabled="!!dialog" @click="refresh">刷新</n-button>
				<template v-if="status">
					<outreach-review
						:status="status"
						:disabled="busy"
						@denied="clearSession"
						@finished="refresh" />
					<n-button size="small" :disabled="busy" @click="openEvent">回执与反馈</n-button>
					<n-button type="primary" size="small" :disabled="busy" @click="openBoxes"
						>发件邮箱</n-button
					>
				</template>
			</div>
		</header>
		<n-alert v-if="failure" type="error" role="alert">{{ failure }}</n-alert>
		<n-alert v-if="notice" type="success" role="status">{{ notice }}</n-alert>
		<template v-if="status">
			<div v-if="status.pending.length" class="actions">
				<n-button size="small" type="warning" :disabled="busy" @click="openPending">
					待核对回执（{{ status.pending.length }}）
				</n-button>
				<span class="warning">请先到邮件服务商核实，结果不明时请勿重发。</span>
			</div>
			<p v-if="!status.feedback_ready" class="warning" role="status">
				Resend 自动反馈尚未配置。请人工登记回信、投诉、退订和退信。
			</p>
			<table v-if="status.rows.length" aria-label="发信渠道和邮箱">
				<thead>
					<tr>
						<th>渠道 / 邮箱</th>
						<th>今日已发 / 上限</th>
						<th>7 日投递尝试</th>
						<th>7 日退信率</th>
						<th>7 日退订率</th>
						<th>7 日回复</th>
						<th>暂停原因</th>
					</tr>
				</thead>
				<tbody>
					<tr
						v-for="row in status.rows"
						:key="row.line + '/' + row.mailbox"
						:class="{ total: !row.mailbox }">
						<th scope="row">
							<span v-if="row.mailbox" class="mailbox">{{ row.mailbox }}</span>
							<span v-else>{{ lineNames[row.line] }}</span>
						</th>
						<td data-label="今日已发 / 上限">{{ row.sent_today }} / {{ row.daily_limit }}</td>
						<td data-label="7 日投递尝试">{{ row.sent_7d }}</td>
						<td data-label="7 日退信率">{{ percent(row.bounce_7d, row.sent_7d) }}</td>
						<td data-label="7 日退订率">{{ percent(row.unsubscribe_7d, row.sent_7d) }}</td>
						<td data-label="7 日回复">{{ row.replies_7d }}</td>
						<td data-label="暂停原因">
							<div v-if="row.paused" class="actions" role="alert">
								<span class="stopped">{{ row.paused }}</span>
								<span v-if="!authHold(row) && !row.pause_version" class="hint">
									请刷新后再恢复
								</span>
								<n-button
									v-else
									size="tiny"
									:disabled="authHold(row) ? !canEdit : busy"
									@click="openResume(row)"
									>{{ authHold(row) ? '更新凭据' : '恢复' }}</n-button
								>
							</div>
							<span v-else class="hint">无</span>
						</td>
					</tr>
				</tbody>
			</table>
			<n-empty v-else description="暂无发信数据" />
		</template>
		<p v-else-if="busy" role="status">正在读取发信状态…</p>
		<n-modal
			v-if="status"
			:show="!!dialog"
			preset="card"
			:title="titles[dialog || 'boxes']"
			:style="{ width: 'min(540px, calc(100vw - 24px))', margin: '20px auto' }"
			:closable="!busy"
			:close-on-esc="!busy"
			:mask-closable="false"
			@update:show="close">
			<template v-if="dialog === 'boxes'">
				<p>仅登记本人名下的 Workspace 邮箱，最多两个。只联系明确同意接收邮件的企业。</p>
				<p v-if="!canEdit" role="alert" class="warning">
					{{
						!secure
							? '请通过 HTTPS 访问后台后设置应用密码。'
							: '尚未配置凭据加密密钥，暂不能保存邮箱。'
					}}
				</p>
				<div v-for="box in status.mailboxes" :key="box.email" class="toolbar account">
					<div>
						<strong>{{ box.name }}</strong> · {{ box.active ? '参与排期' : '未参与排期' }}
						<p>{{ box.email }}</p>
					</div>
					<n-button size="small" :disabled="!canEdit" @click="openBox(box)">编辑</n-button>
				</div>
				<n-button
					v-if="status.mailboxes.length < 2"
					type="primary"
					:disabled="!canEdit"
					@click="openBox()"
					>添加邮箱</n-button
				>
			</template>
			<template v-else-if="dialog === 'mailbox'">
				<n-form label-placement="top" :disabled="busy" autocomplete="off" @submit.prevent>
					<n-alert v-if="updatingCredential" type="warning" role="alert"
						>SMTP 认证失败。请重新填写应用专用密码并勾选“允许该邮箱参与排期”。</n-alert
					>
					<n-form-item label="发件邮箱">
						<n-input
							v-model:value="boxForm.email"
							:disabled="!!editing"
							placeholder="姓名@okwhiptrade.com"
							:input-props="{ type: 'email', autocomplete: 'off', 'aria-label': '发件邮箱' }" />
					</n-form-item>
					<n-form-item label="真实姓名">
						<n-input
							v-model:value="boxForm.name"
							:maxlength="80"
							:input-props="{ autocomplete: 'off', 'aria-label': '真实姓名' }" />
					</n-form-item>
					<n-form-item label="Google Workspace 应用专用密码">
						<n-input
							v-model:value="boxForm.password"
							type="password"
							:placeholder="
								editing && !updatingCredential ? '留空沿用已保存的密码' : '16 位，请勿填写登录密码'
							"
							:input-props="{
								autocomplete: 'new-password',
								spellcheck: false,
								'aria-label': '应用专用密码',
							}" />
					</n-form-item>
					<n-form-item label="后台登录密码（必填）">
						<n-input
							v-model:value="boxForm.admin_password"
							type="password"
							placeholder="输入当前后台密码以确认身份"
							:input-props="{
								autocomplete: 'off',
								spellcheck: false,
								'aria-label': '后台登录密码',
							}" />
					</n-form-item>
					<p>每阶段每日上限（含跟进，每个邮箱 0–50 封）</p>
					<div class="stages">
						<label v-for="(label, index) in stages" :key="label">
							{{ label }}
							<n-input-number
								v-model:value="boxForm.limits[index]"
								:min="0"
								:max="50"
								:precision="0"
								:show-button="false"
								:input-props="{ 'aria-label': label }" />
						</label>
					</div>
					<n-checkbox v-model:checked="boxForm.active">允许该邮箱参与排期</n-checkbox>
					<p class="hint">保存只更新配置，不会发信。实际投递还需通过全局发信开关和收件许可检查。</p>
				</n-form>
			</template>
			<template v-else-if="dialog === 'pending'">
				<p class="hint">
					每个渠道最多显示 20 条。登记结果不会发信。如无法确定，请关闭窗口并保留待核对状态。
				</p>
				<div
					v-for="(item, index) in checking ? [checking.item] : status.pending"
					:key="index"
					class="account pending-account">
					<strong
						>{{ item.line === 'resend' ? 'Resend · 未匹配回执' : lineNames[item.line] }} ·
						{{ receiptTime(item) }}</strong
					>
					<p>回执 ID {{ item.reference }}</p>
					<template v-if="item.line === 'outreach'">
						<p>{{ item.mailbox }} → {{ item.recipient }}</p>
						<n-alert type="warning" :show-icon="false">
							{{ item.state === 'sending' ? '投递中' : '结果未知' }}，超过 10
							分钟仍未确认。请核对该发件邮箱的 Gmail“已发送”记录，不要仅凭查不到记录判定未发送。
						</n-alert>
					</template>
					<n-alert v-else type="warning" :show-icon="false">
						请到 Resend 核实这条暂未匹配的{{
							pendingLabel(item)
						}}回执。如系统找到对应群发记录，将按该事件执行暂停或禁发。
					</n-alert>
					<template v-if="checking">
						<p>本次将登记为“{{ reviewKinds[checking.kind] }}”。</p>
						<n-checkbox v-model:checked="confirmed" :disabled="busy">
							{{
								item.line === 'outreach'
									? '已核对 Gmail 发信记录，确认该邮件' + reviewKinds[checking.kind]
									: '已在 Resend 核对该回执并处理相关退信或投诉'
							}}
						</n-checkbox>
					</template>
					<div v-else-if="reviewActions(item).length" class="actions">
						<n-button
							v-for="kind in reviewActions(item)"
							:key="kind"
							size="small"
							:disabled="busy"
							@click="prepareReview(item, kind)"
							>{{ reviewKinds[kind] }}</n-button
						>
					</div>
					<span v-else class="stopped">回执信息不完整，请刷新后再核对。</span>
				</div>
			</template>
			<template v-else-if="dialog === 'event'">
				<n-form label-placement="top" :disabled="busy" @submit.prevent>
					<details ref="receiptList" class="recent">
						<summary>最近回执（{{ status.recent.length }} / 20，仅管理员可见）</summary>
						<p v-if="!status.recent.length" class="hint">
							暂无回执，可手动填写已接受邮件的回执 ID。
						</p>
						<div v-else class="receipts">
							<div v-for="(item, index) in status.recent" :key="index" class="account">
								<strong>{{ item.recipient }}</strong>
								<p class="hint">
									{{ lineNames[item.line] }} · {{ item.mailbox }}<br />
									{{ receiptTime(item) }}
									<br />{{ item.reference || '暂无回执 ID' }}
								</p>
								<div class="actions">
									<span v-if="item.state === 'accepted'">服务已接受</span>
									<span v-else-if="item.state === 'rejected'" class="stopped">已拒绝</span>
									<span v-else class="stopped"
										>{{ item.state === 'sending' ? '投递中' : '结果未知' }}，请核对，勿重发</span
									>
									<n-button
										v-if="item.state === 'accepted' && item.reference"
										size="small"
										@click="pickReceipt(item)"
										>选用回执</n-button
									>
								</div>
							</div>
						</div>
					</details>
					<n-form-item label="发信渠道">
						<n-select v-model:value="feedback.line" :options="lines" placeholder="请选择发信渠道" />
					</n-form-item>
					<n-form-item label="发件回执 ID">
						<n-input
							v-model:value="feedback.reference"
							placeholder="填写这封邮件的回执 ID"
							:maxlength="200"
							:input-props="{ autocomplete: 'off' }" />
					</n-form-item>
					<n-form-item label="反馈类型">
						<n-select v-model:value="feedback.kind" :options="kinds" />
					</n-form-item>
					<n-form-item v-if="feedback.kind === 'reply'" label="回信摘要（选填）">
						<n-input
							v-model:value="feedback.note"
							type="textarea"
							:maxlength="500"
							:rows="3"
							placeholder="用于识别投诉和退订，不保存摘要。请勿填写个人信息。" />
					</n-form-item>
					<p class="hint">
						摘要出现 spam 或 abuse 将登记投诉，出现 unsubscribe
						将登记退订。投诉、硬退信或退订会禁止两条渠道再向该地址发信。
					</p>
				</n-form>
			</template>
			<template v-else-if="dialog === 'resume' && paused">
				<p>恢复 {{ paused.mailbox || lineNames[paused.line] }} 前，请确认暂停原因已处理。</p>
				<p class="stopped">{{ paused.paused }}</p>
				<p class="hint">
					恢复后，其他发送条件满足时，未完成的任务可能继续投递。已禁发地址仍然有效。
				</p>
			</template>
			<n-alert v-if="formError" type="error" role="alert">{{ formError }}</n-alert>
			<template #footer>
				<div class="actions end">
					<n-button :disabled="busy" @click="close">{{
						dialog === 'boxes' || (dialog === 'pending' && !checking) ? '关闭' : '取消'
					}}</n-button>
					<n-button
						v-if="dialog === 'mailbox'"
						type="primary"
						:loading="busy"
						:disabled="!canEdit"
						@click="saveBox"
						>保存配置</n-button
					>
					<n-button
						v-else-if="dialog === 'pending' && checking"
						type="warning"
						:loading="busy"
						:disabled="!confirmed"
						@click="confirmReview"
						>确认核对结果</n-button
					>
					<n-button
						v-else-if="dialog === 'event'"
						type="primary"
						:loading="busy"
						@click="recordEvent"
						>确认登记</n-button
					>
					<n-button v-else-if="dialog === 'resume'" type="warning" :loading="busy" @click="resume"
						>确认恢复</n-button
					>
				</div>
			</template>
		</n-modal>
	</n-card>
</template>

<script setup lang="ts">
import OutreachReview from './OutreachReview.vue'
import { useThemeVars } from 'naive-ui'
import { useUserStore } from '@/store'
import {
	feedbackKinds,
	lineNames,
	mailboxError,
	newMailbox,
	NoAccess,
	percent,
	readHealth,
	requestHealth,
	reviewActions,
	reviewKinds,
	validPauseVersion,
} from '../mail-health'
import type {
	Health,
	HealthRow,
	HealthWrites,
	Mailbox,
	Line,
	FeedbackKind,
	RecentReceipt,
	ReviewKind,
} from '../mail-health'

const theme = useThemeVars()
const user = useUserStore()
const secure = window.location.protocol === 'https:' && window.isSecureContext
const titles = {
	boxes: 'Workspace 发件邮箱',
	mailbox: '邮箱设置',
	event: '登记邮件反馈',
	pending: '待核对回执',
	resume: '恢复发信',
}
const lines = Object.entries(lineNames).map(([value, label]) => ({ value, label }))
const kinds = Object.entries(feedbackKinds).map(([value, label]) => ({ value, label }))
const stages = ['第 1–7 天', '第 8–14 天', '第 15–21 天', '第 22–28 天', '第 29 天起']
const status = ref<Health | null>(null)
const hidden = ref(false)
const failure = ref('')
const notice = ref('')
const dialog = ref<keyof typeof titles | null>(null)
const formError = ref('')
const busy = ref(false)
const paused = ref<HealthRow | null>(null)
const editing = ref('')
const boxForm = ref(newMailbox())
const feedback = ref({
	line: null as Line | null,
	reference: '',
	kind: 'reply' as FeedbackKind,
	note: '',
})
const receiptList = ref<HTMLDetailsElement | null>(null)
const checking = ref<{ item: RecentReceipt; kind: ReviewKind } | null>(null)
const confirmed = ref(false)
function receiptTime(item: RecentReceipt) {
	return item.sent_at
		? new Date(item.sent_at * 1000).toISOString().slice(0, 19).replace('T', ' ') + ' UTC'
		: '暂无时间'
}
function pendingLabel({ state }: RecentReceipt) {
	return state === 'complaint' || state === 'hard_bounce' || state === 'soft_bounce'
		? feedbackKinds[state]
		: ''
}
function openPending() {
	if (!busy.value && !dialog.value && status.value?.pending.length) dialog.value = 'pending'
}
function prepareReview(item: RecentReceipt, kind: ReviewKind) {
	if (
		busy.value ||
		dialog.value !== 'pending' ||
		checking.value ||
		!reviewActions(item).includes(kind)
	)
		return
	confirmed.value = false
	checking.value = { item: { ...item }, kind }
}
function confirmReview() {
	if (busy.value || dialog.value !== 'pending' || !checking.value || !confirmed.value) return
	const { item, kind } = checking.value
	if (
		!status.value?.pending.some(
			r =>
				r.line === item.line &&
				r.reference === item.reference &&
				r.state === item.state &&
				r.mailbox === item.mailbox &&
				r.recipient === item.recipient &&
				r.sent_at === item.sent_at &&
				reviewActions(r).includes(kind)
		)
	) {
		close()
		failure.value = '回执信息已变化，请刷新后重新核对。'
		return
	}
	confirmed.value = false
	return run('event', { line: item.line, reference: item.reference, kind, note: '' })
}
function pickReceipt(item: RecentReceipt) {
	if (busy.value || dialog.value !== 'event' || item.state !== 'accepted' || !item.reference) return
	feedback.value = { line: item.line, reference: item.reference, kind: 'reply', note: '' }
	formError.value = ''
	if (receiptList.value) receiptList.value.open = false
}
function authHold(row: HealthRow) {
	return row.line === 'outreach' && !!row.mailbox && row.paused.startsWith('SMTP 认证失败')
}
const updatingCredential = computed(
	() =>
		!!editing.value &&
		status.value?.rows.some(row => row.mailbox === editing.value && authHold(row))
)
const canEdit = computed(() => secure && status.value?.key_ready === true && !busy.value)
let controller: AbortController | null = null

function close() {
	checking.value = null
	confirmed.value = false
	boxForm.value = newMailbox()
	editing.value = ''
	feedback.value = { line: null, reference: '', kind: 'reply', note: '' }
	paused.value = null
	formError.value = ''
	dialog.value = null
}

function clearSession() {
	controller?.abort()
	status.value = null
	close()
	hidden.value = true
}

function openBoxes() {
	if (status.value && !busy.value) dialog.value = 'boxes'
}
function openBox(box?: Mailbox) {
	if (!canEdit.value || (!box && status.value!.mailboxes.length >= 2)) return
	editing.value = box?.email || ''
	boxForm.value = newMailbox(box)
	dialog.value = 'mailbox'
}
function openEvent() {
	if (status.value && !busy.value) dialog.value = 'event'
}
function openResume(row: HealthRow) {
	if (!status.value || busy.value || !row.paused) return
	if (authHold(row)) {
		const mailbox = status.value.mailboxes.find(box => box.email === row.mailbox)
		if (mailbox) openBox(mailbox)
		return
	}
	if (!validPauseVersion(row.pause_version)) {
		failure.value = '暂停信息不完整，请刷新后再恢复。'
		return
	}
	paused.value = { ...row }
	dialog.value = 'resume'
}

async function run(action: 'status' | keyof HealthWrites, payload: object) {
	if (busy.value || hidden.value || !user.isLogin) return
	const task = new AbortController()
	controller = task
	const timeout = window.setTimeout(() => task.abort(), 25000)
	busy.value = true
	failure.value = formError.value = notice.value = ''
	try {
		if (action !== 'status') {
			const reviewed = dialog.value === 'pending'
			await requestHealth(action, payload, user.login.token, task.signal)
			if (hidden.value) return
			close()
			notice.value = {
				mailbox: '邮箱设置已保存。',
				event: reviewed ? '已登记核对结果。' : '已登记反馈。',
				resume: '已提交恢复，请核对当前暂停状态。',
			}[action]
		}
		const data = await requestHealth('status', {}, user.login.token, task.signal)
		if (!hidden.value) status.value = readHealth(data)
	} catch (error) {
		if (error instanceof NoAccess) clearSession()
		else if (dialog.value === 'resume' || dialog.value === 'pending') {
			close()
			status.value = null
			failure.value =
				action === 'resume'
					? '未能确认恢复结果，请刷新并重新核对暂停原因。'
					: '未能确认登记结果，请刷新并核对待处理回执。'
		} else if (dialog.value)
			formError.value = '未能确认操作结果。请关闭窗口并刷新状态，再检查填写内容。'
		else {
			status.value = null
			failure.value = '暂时无法读取发信状态，请刷新后重试。'
		}
	} finally {
		window.clearTimeout(timeout)
		controller = null
		busy.value = false
	}
}

function refresh() {
	return run('status', {})
}
function saveBox() {
	if (!canEdit.value || !status.value || dialog.value !== 'mailbox') return
	const input = boxForm.value
	if (updatingCredential.value && (!input.password || !input.active)) {
		formError.value = '请填写新的应用专用密码并重新启用该邮箱。'
		return
	}
	formError.value = mailboxError(input, status.value.mailboxes, editing.value)
	if (formError.value) return
	const payload = { ...input, email: input.email.trim().toLowerCase(), name: input.name.trim() }
	input.password = ''
	input.admin_password = ''
	return run('mailbox', payload)
}
function recordEvent() {
	const { line, reference, kind, note } = feedback.value
	if (!status.value || dialog.value !== 'event' || busy.value) return
	if (!line || !reference.trim() || !Object.hasOwn(feedbackKinds, kind)) {
		formError.value = '请选择渠道、反馈类型并填写发件回执 ID。'
		return
	}
	if (
		status.value.pending.some(item => item.line === line && item.reference === reference.trim()) ||
		status.value.recent.some(
			item => item.line === line && item.reference === reference.trim() && item.state !== 'accepted'
		)
	) {
		formError.value = '仅可登记发件服务已接受的邮件，请先核对这条回执。'
		return
	}
	feedback.value.note = ''
	return run('event', {
		line,
		reference: reference.trim(),
		kind,
		note: kind === 'reply' ? note.trim() : '',
	})
}
function resume() {
	const row = paused.value
	if (!status.value || dialog.value !== 'resume' || !row?.paused || authHold(row) || busy.value)
		return
	const current = status.value.rows.find(r => r.line === row.line && r.mailbox === row.mailbox)
	if (
		!validPauseVersion(row.pause_version) ||
		current?.paused !== row.paused ||
		current.pause_version !== row.pause_version
	) {
		close()
		failure.value = '暂停信息已变化，请刷新并重新核对暂停原因。'
		return
	}
	return run('resume', {
		line: row.line,
		mailbox: row.mailbox,
		reason: row.paused,
		pause_version: row.pause_version,
	})
}

onMounted(refresh)
watch(() => user.login.token, clearSession)
onUnmounted(clearSession)
</script>

<style scoped lang="scss">
.health {
	container-type: inline-size;
	margin-bottom: 20px;
}
h2 {
	margin: 0;
	font-size: 18px;
	font-weight: 600;
}
p {
	margin: 4px 0 10px;
	overflow-wrap: anywhere;
}
.toolbar,
.actions {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 8px;
}
.toolbar {
	justify-content: space-between;
	margin-bottom: 12px;
}
.end {
	justify-content: flex-end;
}
.hint {
	font-size: 13px;
	color: var(--color-text-2);
}
.stopped {
	color: v-bind('theme.errorColor');
}
.warning {
	color: v-bind('theme.warningColor');
}
.recent {
	margin-bottom: 16px;
}
.recent summary {
	cursor: pointer;
	font-weight: 500;
	padding-block: 6px;
}
.receipts {
	max-height: 272px;
	overflow-y: auto;
}
.account {
	border-bottom: 1px solid var(--n-border-color);
	padding-block: 8px;
	overflow-wrap: anywhere;
}
.pending-account > .actions {
	margin-top: 10px;
}
.stages {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(78px, 1fr));
	gap: 10px;
	margin: 8px 0 18px;
}
.stages label {
	font-size: 13px;
}
table {
	width: 100%;
	border-collapse: collapse;
	font-variant-numeric: tabular-nums;
	overflow-wrap: anywhere;
}
th,
td {
	padding: 10px 8px;
	text-align: right;
	border-bottom: 1px solid var(--n-border-color);
}
th {
	font-weight: 500;
}
th:first-child,
td:last-child,
th:last-child {
	text-align: left;
}
th:first-child {
	width: 27%;
}
th:last-child {
	width: 22%;
}
thead,
.total {
	background-color: var(--n-color-embedded);
}
.mailbox {
	padding-left: 12px;
}
@container (max-width: 840px) {
	table,
	tbody,
	tr,
	td,
	th {
		display: block;
	}
	thead {
		display: none;
	}
	tr {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 8px;
		padding: 12px 0;
		border-top: 1px solid var(--n-border-color);
	}
	th:first-child,
	td:last-child {
		width: 100%;
		grid-column: 1 / -1;
	}
	td,
	th {
		padding: 0;
		border-bottom: none;
		text-align: left;
	}
	td::before {
		display: block;
		content: attr(data-label);
		font-size: 12px;
		color: var(--color-text-2);
	}
	td:last-child {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.mailbox {
		padding: 0;
	}
}
@container (max-width: 340px) {
	tr {
		grid-template-columns: repeat(2, minmax(0, 1fr));
	}
}
</style>

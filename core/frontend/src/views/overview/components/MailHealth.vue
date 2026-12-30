<template>
	<n-card v-if="!hidden" class="health" size="small">
		<header class="toolbar">
			<div>
				<h2>发信监控</h2>
				<p class="hint">按 UTC 统计。Resend 共用渠道上限，商务联系上限包含跟进邮件。</p>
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
						<th>暂停原因与提醒</th>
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
						<td data-label="暂停原因与提醒">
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
							<span v-else-if="!row.bounce_warning" class="hint">无</span>
							<p v-if="row.bounce_warning" class="bounce-notice" role="status">
								<strong>退信率仅作提醒。</strong>
								{{ row.bounce_warning }}
							</p>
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
				<p>最多登记两个本人管理的企业邮箱。仅联系明确同意接收邮件的企业。</p>
				<p v-if="!secure || !status.key_ready" role="alert" class="warning">
					{{
						!secure
							? '请通过 HTTPS 访问后台后设置应用密码。'
							: '尚未配置凭据加密密钥，暂不能保存邮箱。'
					}}
				</p>
				<div v-for="box in status.mailboxes" :key="box.email" class="account">
					<div class="toolbar">
						<div>
							<strong>{{ box.name }}</strong> · {{ providerNames[box.provider] }}
							<p>{{ box.email }}</p>
							<span class="hint">{{
								box.provider === 'aliyun'
									? '不参与自动排期'
									: box.active
										? '参与排期'
										: '未参与排期'
							}}</span>
						</div>
						<n-button :disabled="!canEdit" @click="openBox(box)">编辑</n-button>
					</div>
					<template v-if="box.provider === 'aliyun'">
						<div class="actions">
							<n-button
								v-for="(caption, action) in mailboxActions"
								:key="action"
								:disabled="!canEdit || !status.alimail_enabled"
								:loading="busy && operation?.email === box.email && operation.action === action"
								@click="useMailbox(action, box.email)">
								{{ caption }}
							</n-button>
						</div>
						<n-button
							v-if="box.email === 'amanda@okwhiptrade.com'"
							text
							type="primary"
							tag="a"
							href="/market/task/edit?mode=amanda"
							>查看 Amanda 批量直发与发送额度</n-button
						>
						<p v-if="!status.alimail_enabled" class="warning">服务器尚未启用阿里邮箱连接。</p>
						<p v-else class="hint">
							验证时不会发信。同步只查最近 50 封收件的邮件头，不读取正文。请在邮箱中核对退订和投诉。
						</p>
						<n-alert
							v-if="operation?.email === box.email && operation.result"
							:type="operation.result.ok ? 'success' : 'warning'"
							role="status">
							{{ operation.result.message }}
						</n-alert>
					</template>
				</div>
				<n-button
					v-if="status.mailboxes.length < 2"
					class="add-box"
					type="primary"
					:disabled="!canEdit"
					@click="openBox()"
					>添加邮箱</n-button
				>
			</template>
			<template v-else-if="dialog === 'mailbox'">
				<n-form label-placement="top" :disabled="busy" autocomplete="off" @submit.prevent>
					<n-alert v-if="updatingCredential && isAli" type="warning" role="alert"
						>阿里邮箱认证失败。请填写新的客户端安全密码，保存后验证连接。</n-alert
					>
					<n-alert v-if="updatingCredential && !isAli" type="warning" role="alert"
						>SMTP 认证失败。请重新填写应用专用密码并勾选“允许该邮箱参与排期”。</n-alert
					>
					<n-form-item label="邮箱服务商">
						<n-radio-group
							:value="boxForm.provider"
							:disabled="!!editing"
							class="actions"
							@update:value="selectProvider">
							<n-radio v-for="(label, provider) in providerNames" :key="provider" :value="provider">
								{{ label }}
							</n-radio>
						</n-radio-group>
					</n-form-item>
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
					<p v-if="isAli" class="hint">
						请在阿里邮箱的账户安全设置中生成第三方客户端安全密码。请勿填写邮箱登录密码。
					</p>
					<n-form-item :label="isAli ? '第三方客户端安全密码' : 'Google Workspace 应用专用密码'">
						<n-input
							v-model:value="boxForm.password"
							type="password"
							:placeholder="
								editing && !updatingCredential ? '留空沿用已保存的密码' : '16 位，请勿填写登录密码'
							"
							:input-props="{
								autocomplete: 'new-password',
								spellcheck: false,
								'aria-label': isAli ? '第三方客户端安全密码' : '应用专用密码',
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
					<template v-if="isAli">
						<p class="hint">
							保存后可验证收发连接、手动同步回复。商务回复需在「邮件营销 → 添加任务 →
							Amanda」单独审核和确认。
						</p>
						<p v-if="!status.alimail_enabled" class="warning">
							服务器尚未启用阿里邮箱连接，目前只可保存配置。
						</p>
					</template>
					<template v-else>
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
						<p class="hint">
							保存只更新配置，不会发信。实际投递还需通过全局发信开关和收件许可检查。
						</p>
					</template>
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
						{{ utcTime(item.sent_at) }}</strong
					>
					<p>回执 ID {{ item.reference }}</p>
					<template v-if="item.line === 'outreach'">
						<p>{{ item.mailbox }} → {{ item.recipient }}</p>
						<n-alert type="warning" :show-icon="false">
							{{ item.state === 'sending' ? '投递中' : '结果未知' }}，超过 10
							分钟仍未确认。请核对该邮箱的“已发送”记录，不要仅凭查不到记录判定未发送。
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
									? '已核对邮箱发信记录，确认该邮件' + reviewKinds[checking.kind]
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
									{{ utcTime(item.sent_at) }}
									<br />{{ item.reference || '暂无回执 ID' }}
								</p>
								<p v-if="item.replied_at" class="reply">
									已回复 · 登记于 {{ utcTime(item.replied_at) }}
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
	mailboxResult,
	newMailbox,
	NoAccess,
	percent,
	providerNames,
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
	MailboxAction,
	Provider,
	Line,
	FeedbackKind,
	RecentReceipt,
	ReviewKind,
} from '../mail-health'

const theme = useThemeVars()
const user = useUserStore()
const secure = window.location.protocol === 'https:' && window.isSecureContext
const titles = {
	boxes: '发件邮箱',
	mailbox: '邮箱设置',
	event: '登记邮件反馈',
	pending: '待核对回执',
	resume: '恢复发信',
}
const lines = Object.entries(lineNames).map(([value, label]) => ({ value, label }))
const kinds = Object.entries(feedbackKinds).map(([value, label]) => ({ value, label }))
const stages = ['第 1–7 天', '第 8–14 天', '第 15–21 天', '第 22–28 天', '第 29 天起']
const mailboxActions = { check: '验证收发连接', sync: '同步回复' }
const operation = ref<{
	email: string
	action: MailboxAction
	result?: ReturnType<typeof mailboxResult>
} | null>(null)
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
const isAli = computed(() => boxForm.value.provider === 'aliyun')
const feedback = ref({
	line: null as Line | null,
	reference: '',
	kind: 'reply' as FeedbackKind,
	note: '',
})
const receiptList = ref<HTMLDetailsElement | null>(null)
const checking = ref<{ item: RecentReceipt; kind: ReviewKind } | null>(null)
const confirmed = ref(false)
function utcTime(timestamp: number) {
	return timestamp
		? new Date(timestamp * 1000).toISOString().slice(0, 19).replace('T', ' ') + ' UTC'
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
	operation.value = null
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
	operation.value = null
	formError.value = ''
	editing.value = box?.email || ''
	boxForm.value = newMailbox(box)
	dialog.value = 'mailbox'
}
function selectProvider(provider: Provider) {
	if (editing.value || !canEdit.value || !Object.hasOwn(providerNames, provider)) return
	const form = boxForm.value
	if (provider === form.provider) return
	form.provider = provider
	form.password = ''
	form.admin_password = ''
	form.active = false
	if (provider === 'aliyun') form.limits = newMailbox().limits
	formError.value = ''
}
function useMailbox(action: MailboxAction, email: string) {
	if (
		!canEdit.value ||
		dialog.value !== 'boxes' ||
		!status.value?.alimail_enabled ||
		!status.value.mailboxes.some(
			box => box.email === email && box.provider === 'aliyun' && !box.active
		) ||
		!Object.hasOwn(mailboxActions, action)
	)
		return
	operation.value = { action, email }
	return run(action, { email })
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

async function run(action: 'status' | keyof HealthWrites | MailboxAction, payload: object) {
	if (busy.value || hidden.value || !user.isLogin) return
	const task = new AbortController()
	controller = task
	const mailboxTask = action === 'check' || action === 'sync'
	const savedAli = action === 'mailbox' && isAli.value
	const timeout = window.setTimeout(() => task.abort(), mailboxTask ? 60000 : 25000)
	busy.value = true
	failure.value = formError.value = notice.value = ''
	try {
		if (mailboxTask) {
			const data = await requestHealth(action, payload, user.login.token, task.signal)
			if (hidden.value || !operation.value) return
			operation.value.result = mailboxResult(action, data)
			if (action === 'check') return
		} else if (action !== 'status') {
			const reviewed = dialog.value === 'pending'
			await requestHealth(action, payload, user.login.token, task.signal)
			if (hidden.value) return
			close()
			notice.value = {
				mailbox: savedAli ? '阿里邮箱已保存，未开启自动发送。' : '邮箱设置已保存。',
				event: reviewed ? '已登记核对结果。' : '已登记反馈。',
				resume: '已提交恢复，请核对当前暂停状态。',
			}[action]
		}
		const data = await requestHealth('status', {}, user.login.token, task.signal)
		if (!hidden.value) {
			status.value = readHealth(data)
			if (savedAli) dialog.value = 'boxes'
		}
	} catch (error) {
		if (error instanceof NoAccess) clearSession()
		else if (mailboxTask) {
			formError.value = operation.value?.result
				? '回复已同步，但回执列表未能刷新。请关闭窗口后刷新状态。'
				: action === 'sync'
					? '未能确认同步结果。请检查收信设置并刷新回执。'
					: '连接验证未完成。请核对客户端安全密码和邮箱服务设置。'
		} else if (dialog.value === 'resume' || dialog.value === 'pending') {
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
	if (isAli.value && updatingCredential.value && !input.password) {
		formError.value = '请填写新的阿里邮箱客户端安全密码。'
		return
	}
	if (!isAli.value && updatingCredential.value && (!input.password || !input.active)) {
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
.bounce-notice {
	padding-inline-start: 8px;
	border-inline-start: 3px solid v-bind('theme.warningColor');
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
.add-box {
	margin-top: 16px;
}
.reply {
	color: v-bind('theme.successColor');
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

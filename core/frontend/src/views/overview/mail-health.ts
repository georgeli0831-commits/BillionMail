// This endpoint accepts only the existing administrator session. Keep the
// write-only app password out of the global axios request de-duplication map.
export const lineNames = { resend: 'Resend · 订阅邮件', outreach: '企业邮箱 · 商务联系' }
export const providerNames = { aliyun: '阿里企业邮箱', gmail: 'Google Workspace' }
export type Provider = keyof typeof providerNames
export type MailboxAction = 'check' | 'sync'
export type Line = keyof typeof lineNames
export const feedbackKinds = {
	reply: '已回复',
	complaint: '投诉',
	hard_bounce: '硬退信',
	soft_bounce: '软退信',
	unsubscribe: '退订',
}
export type FeedbackKind = keyof typeof feedbackKinds
export const reviewKinds = {
	verified_sent: '已发送',
	verified_unsent: '未发送',
	reviewed_complaint: '已处理投诉',
	reviewed_hard_bounce: '已处理硬退信',
	reviewed_soft_bounce: '已处理软退信',
}
export type ReviewKind = keyof typeof reviewKinds

export interface Mailbox {
	provider: Provider
	email: string
	name: string
	limits: number[]
	active: boolean
}
export interface HealthRow {
	line: Line
	mailbox: string
	sent_today: number
	daily_limit: number
	sent_7d: number
	bounce_7d: number
	bounce_warning?: string
	unsubscribe_7d: number
	replies_7d: number
	paused: string
	pause_version?: string
}
export interface RecentReceipt {
	line: Line
	reference: string
	mailbox: string
	recipient: string
	state: string
	sent_at: number
	replied_at: number
}
export interface Health {
	recent: RecentReceipt[]
	pending: RecentReceipt[]
	key_ready: boolean
	alimail_enabled: boolean
	feedback_ready: boolean
	mailboxes: Mailbox[]
	rows: HealthRow[]
}
export interface HealthWrites {
	mailbox: Mailbox & { password: string; admin_password: string }
	event: { line: Line; reference: string; kind: FeedbackKind | ReviewKind; note: string }
	resume: { line: Line; mailbox: string; reason: string; pause_version: string }
}

export class NoAccess extends Error {
	constructor(public status = 401) {
		super()
	}
}
// Only a transient failure of the read between recipients. Never used for a write.
export class StatusReadUnavailable extends Error {}
export class ReviewRefused extends Error {
	constructor(
		message: string,
		public receipt?: { reference: string; state: string }
	) {
		super(message)
	}
}

export async function requestHealth(
	action:
		| 'status'
		| keyof HealthWrites
		| MailboxAction
		| 'outreach_preview'
		| 'outreach_dispatch'
		| 'amanda_status'
		| 'amanda_groups'
		| 'amanda_ai_draft'
		| 'amanda_compose_draft'
		| 'amanda_batch_draft'
		| 'amanda_followup'
		| 'amanda_send_index'
		| 'amanda_engagement'
		| 'amanda_domain_check'
		| 'amanda_inbox'
		| 'amanda_preferences'
		| 'amanda_limit'
		| 'amanda_schedule'
		| 'amanda_preview'
		| 'amanda_threads'
		| 'amanda_reply_preview'
		| 'amanda_reply_dispatch'
		| 'amanda_dispatch',
	payload: object,
	token: string,
	signal: AbortSignal,
	policy?: 'paced-status'
) {
	if (!token) throw new NoAccess()
	const outreach = action === 'outreach_preview' || action === 'outreach_dispatch'
	const path =
		'/api/okwhip/v1/sourcing/batches/mail_' +
		(outreach || action.startsWith('amanda_') ? action : 'health_' + action)
	// In WebKit, a same-origin POST inheriting the console's no-referrer
	// policy supplies Origin: null. Keep the exact same-origin transport and
	// redirect prohibition. Only the site origin may appear, never the page URL.
	const perform = () =>
		fetch(path, {
			method: 'POST',
			mode: 'same-origin',
			referrerPolicy: 'strict-origin',
			credentials: 'same-origin',
			redirect: 'error',
			cache: 'no-store',
			headers: {
				'Content-Type': 'application/json',
				'X-Okwhip-Login': '1',
				Authorization: 'Bearer ' + token,
			},
			signal,
			body: JSON.stringify(payload),
		})
	// Only these startup reads are idempotent. In particular never replay
	// saving, marking, configuring, synchronizing, previewing or sending.
	const op = (payload as { action?: string })?.action
	// The sending loop owns the retry budget and cancellation for this check.
	const paced = action === 'amanda_status' && policy === 'paced-status'
	const canRetry =
		(action === 'amanda_status' && !paced) ||
		(action === 'amanda_groups' && op === 'shortcuts') ||
		((action === 'amanda_compose_draft' || action === 'amanda_batch_draft') && op === 'get')
	let response: Response | undefined
	try {
		response = await perform()
	} catch (error) {
		if (paced && !signal.aborted && error instanceof TypeError) throw new StatusReadUnavailable()
		if (!canRetry || signal.aborted || !(error instanceof TypeError)) throw error
	}
	if (canRetry && (!response || [502, 503, 504].includes(response.status))) {
		await new Promise(resolve => setTimeout(resolve, 450))
		signal.throwIfAborted()
		response = await perform()
	}
	if (!response) throw new Error()
	if ([401, 403, 404].includes(response.status)) throw new NoAccess(response.status)
	if (paced && [408, 500, 502, 503, 504, 520, 521, 522, 523, 524].includes(response.status))
		throw new StatusReadUnavailable()
	if (!response.ok) throw new Error()
	let envelope
	try {
		envelope = await response.json()
	} catch (error) {
		if (paced && !signal.aborted && error instanceof TypeError) throw new StatusReadUnavailable()
		throw error
	}
	if ([401, 403, 404].includes(envelope?.code)) throw new NoAccess(envelope.code)
	if ((outreach || action.startsWith('amanda_')) && envelope?.code === 1006)
		throw new ReviewRefused(typeof envelope.msg === 'string' ? envelope.msg : '', envelope.data)
	if (envelope?.code !== 0 || envelope.success !== true) throw new Error()
	return envelope.data
}

export function newMailbox(existing?: Mailbox): HealthWrites['mailbox'] {
	return {
		provider: existing ? (existing.provider ?? 'gmail') : 'aliyun',
		email: existing?.email || '',
		name: existing?.name || '',
		limits: existing ? [...existing.limits] : [5, 10, 15, 25, 40],
		active: existing?.active === true,
		password: '',
		admin_password: '',
	}
}

function validLimits(limits: number[]) {
	return (
		Array.isArray(limits) &&
		limits.length === 5 &&
		limits.every(value => Number.isInteger(value) && value >= 0 && value <= 50)
	)
}

export function mailboxError(input: HealthWrites['mailbox'], boxes: Mailbox[], editing: string) {
	const provider = input.provider ?? 'gmail'
	if (provider !== 'gmail' && provider !== 'aliyun') return '请选择邮箱服务商。'
	if (provider === 'aliyun' && input.active) return '阿里企业邮箱暂不参与发信排期。'
	const email = input.email.trim().toLowerCase()
	const [local] = email.split('@')
	if (
		!/^[a-z0-9]+(?:[._-][a-z0-9]+)*@okwhiptrade\.com$/.test(email) ||
		local.length > 64 ||
		/^(contact|noreply|no-reply|postmaster|abuse|info|sales|support|admin|marketing)$/.test(local)
	)
		return '请使用本人名下的 @okwhiptrade.com 邮箱。'
	if (editing && editing !== email) return '已登记的邮箱地址不能更换。'
	if (editing) {
		const saved = boxes.find(box => box.email === editing)
		if (!saved || (saved.provider ?? 'gmail') !== provider) return '已登记的邮箱不能更换服务商。'
	}
	if (!editing && boxes.some(box => box.email === email)) return '邮箱已登记，请选择编辑。'
	if (!editing && boxes.length >= 2) return '最多可登记两个发件邮箱。'
	if (!/^[\p{L}][\p{L}\p{M} .’'·-]*$/u.test(input.name.trim()) || input.name.trim().length > 80)
		return '请填写真实发件人姓名。'
	if (!editing || input.password) {
		if (provider === 'aliyun') {
			if (!/^(?:[!-~]{16}|[!-~]{4}(?: [!-~]{4}){3})$/.test(input.password))
				return '请输入阿里邮箱生成的 16 位客户端安全密码。'
		} else if (!/^(?:[a-zA-Z0-9]{16}|[a-zA-Z0-9]{4}(?: [a-zA-Z0-9]{4}){3})$/.test(input.password))
			return '请输入 Google 生成的 16 位应用专用密码。'
	}
	if (!input.admin_password?.trim()) return '请输入当前后台登录密码。'
	if (!validLimits(input.limits)) return '每个阶段的每日上限须为 0 到 50 的整数。'
	return ''
}

// Preserve both database IDs as text, including IDs beyond JS safe integer range.
export function validPauseVersion(value: unknown): value is string {
	return (
		typeof value === 'string' &&
		value !== '0.0' &&
		/^(?:0|[1-9]\d{0,18})\.(?:0|[1-9]\d{0,18})$/.test(value)
	)
}

export function reviewActions(item: RecentReceipt): ReviewKind[] {
	if (!item.reference.trim()) return []
	if (item.line === 'outreach' && item.mailbox && item.recipient) {
		if (item.state === 'sending' || item.state === 'unknown')
			return ['verified_sent', 'verified_unsent']
	}
	if (item.line === 'resend' && !item.mailbox && !item.recipient) {
		switch (item.state) {
			case 'complaint':
				return ['reviewed_complaint']
			case 'hard_bounce':
				return ['reviewed_hard_bounce']
			case 'soft_bounce':
				return ['reviewed_soft_bounce']
		}
	}
	return []
}

// Only the console can show these identifiers. Never store them outside this view.
function readReceipt({
	line,
	reference,
	mailbox,
	recipient,
	state,
	sent_at,
	replied_at = 0,
}: RecentReceipt) {
	if (
		!Object.hasOwn(lineNames, line) ||
		![reference, mailbox, recipient, state].every(field => typeof field === 'string') ||
		![sent_at, replied_at].every(
			time => Number.isSafeInteger(time) && time >= 0 && time <= 8640000000000
		)
	)
		throw new Error()
	return { line, reference, mailbox, recipient, state, sent_at, replied_at }
}

export function readHealth(data: Health): Health {
	if (
		typeof data?.key_ready !== 'boolean' ||
		typeof data.feedback_ready !== 'boolean' ||
		!Array.isArray(data.rows) ||
		!Array.isArray(data.pending ?? []) ||
		!Array.isArray(data.recent ?? []) ||
		!Array.isArray(data.mailboxes ?? [])
	)
		throw new Error()
	const rows = data.rows.map(row => {
		const {
			line,
			mailbox,
			paused,
			sent_today,
			daily_limit,
			sent_7d,
			bounce_7d,
			unsubscribe_7d,
			replies_7d,
		} = row
		if (
			!Object.hasOwn(lineNames, line) ||
			typeof mailbox !== 'string' ||
			typeof paused !== 'string' ||
			![sent_today, daily_limit, sent_7d, bounce_7d, unsubscribe_7d, replies_7d].every(
				value => Number.isSafeInteger(value) && value >= 0
			)
		)
			throw new Error()
		return {
			line,
			mailbox,
			paused,
			bounce_warning:
				typeof row.bounce_warning === 'string' ? row.bounce_warning.trim() : undefined,
			pause_version: validPauseVersion(row.pause_version) ? row.pause_version : undefined,
			sent_today,
			daily_limit,
			sent_7d,
			bounce_7d,
			unsubscribe_7d,
			replies_7d,
		}
	})
	const mailboxes = (data.mailboxes || []).map(
		({ email, name, limits, active, provider = 'gmail' }) => {
			if (
				(provider !== 'gmail' && provider !== 'aliyun') ||
				(provider === 'aliyun' && active) ||
				!validLimits(limits) ||
				typeof email !== 'string' ||
				typeof name !== 'string' ||
				typeof active !== 'boolean'
			)
				throw new Error()
			return { email, name, limits, active, provider }
		}
	)
	const recent = (data.recent || []).slice(0, 20).map(readReceipt)
	const pending = (data.pending || []).map(readReceipt)
	return {
		key_ready: data.key_ready,
		alimail_enabled: data.alimail_enabled === true,
		feedback_ready: data.feedback_ready,
		rows,
		mailboxes,
		recent,
		pending,
	}
}

export function mailboxResult(action: MailboxAction, data: unknown) {
	if (!data || typeof data !== 'object') throw new Error()
	if (action === 'check') {
		if (
			!('smtp_ok' in data) ||
			!('imap_ok' in data) ||
			typeof data.smtp_ok !== 'boolean' ||
			typeof data.imap_ok !== 'boolean'
		)
			throw new Error()
		return {
			ok: data.smtp_ok && data.imap_ok,
			message: `发信连接${data.smtp_ok ? '正常' : '未通过'}，收信连接${data.imap_ok ? '正常' : '未通过'}。未发送邮件。`,
		}
	}
	if (
		!('scanned' in data) ||
		!('matched' in data) ||
		typeof data.scanned !== 'number' ||
		typeof data.matched !== 'number' ||
		!Number.isInteger(data.scanned) ||
		!Number.isInteger(data.matched) ||
		data.scanned < 0 ||
		data.scanned > 50 ||
		data.matched < 0 ||
		data.matched > data.scanned
	)
		throw new Error()
	return {
		ok: true,
		message: `已检查 ${data.scanned} 封邮件，新增 ${data.matched} 条回复记录。可在“回执与反馈”查看。`,
	}
}

export function percent(count: number, sent: number) {
	if (!sent) return '—'
	return ((count / sent) * 100).toFixed(2).replace(/\.?0+$/, '') + '%'
}

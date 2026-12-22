import { mailbox } from '../market/task/amanda'

export interface ThreadMessage {
	id: string
	direction: 'in' | 'out'
	state: string
	body: string
	at: number
}
export interface MailThread {
	company?: string
	can_plan?: boolean
	bounce_reason?: import('../market/task/delivery').Delivery['bounce_reason']
	feedback?: string
	feedback_at?: number
	followup?: {
		status: 'open' | 'closed' | 'submitted'
		version: number
		date: string
		request: string
		note: string
		paused?: string
	}
	has_more?: boolean
	before?: string
	id: string
	recipient: string
	subject: string
	updated_at: number
	can_reply: boolean
	block_reason: string
	unread?: number
	draft?: string
	draft_state?: 'pending' | 'ready' | 'failed' | 'disabled'
	messages: ThreadMessage[]
}
export interface ThreadList {
	total?: number
	today?: string
	threads: MailThread[]
	daily_limit: number
	remaining: number
	scanned: number
	synced: number
}
export interface ReplyPreview {
	thread_id: string
	recipient: string
	subject: string
	body: string
	footer: string
	sender: string
	fingerprint: string
	expires_at: number
}
function count(n: number, max: number) {
	return Number.isSafeInteger(n) && n >= 0 && n <= max
}
function stamp(at: number) {
	return Number.isSafeInteger(at) && at > 0 && Number.isFinite(new Date(at * 1000).getTime())
}
function validThread(thread: MailThread) {
	const messages = thread?.messages
	return (
		!!thread &&
		(thread.company === undefined || typeof thread.company === 'string') &&
		(!thread.has_more || (typeof thread.before === 'string' && /^[1-9]\d*$/.test(thread.before))) &&
		(thread.followup === undefined ||
			(thread.followup &&
				count(thread.followup.version, Number.MAX_SAFE_INTEGER) &&
				thread.followup.version > 0 &&
				['open', 'closed', 'submitted'].includes(thread.followup.status) &&
				/^\d{4}-\d{2}-\d{2}$/.test(thread.followup.date) &&
				typeof thread.followup.request === 'string' &&
				typeof thread.followup.note === 'string')) &&
		typeof thread.id === 'string' &&
		/^ws-[a-f0-9]{32}$/.test(thread.id) &&
		typeof thread.recipient === 'string' &&
		/^[^\s@,;<>]+@[^\s@,;<>]+$/.test(thread.recipient) &&
		typeof thread.subject === 'string' &&
		!/[\r\n]/.test(thread.subject) &&
		stamp(thread.updated_at) &&
		typeof thread.can_reply === 'boolean' &&
		typeof thread.block_reason === 'string' &&
		(thread.unread === undefined || count(thread.unread, Number.MAX_SAFE_INTEGER)) &&
		(thread.draft === undefined || typeof thread.draft === 'string') &&
		(thread.draft_state === undefined ||
			['pending', 'ready', 'failed', 'disabled'].includes(thread.draft_state)) &&
		Array.isArray(messages) &&
		messages.length > 0 &&
		messages.every(
			message =>
				message &&
				typeof message.id === 'string' &&
				/^[1-9]\d*$/.test(message.id) &&
				(message.direction === 'in' || message.direction === 'out') &&
				stamp(message.at) &&
				typeof message.state === 'string' &&
				typeof message.body === 'string'
		) &&
		new Set(messages.map(message => message.id)).size === messages.length
	)
}

export function readThreads(value: ThreadList) {
	if (
		!value ||
		!Array.isArray(value.threads) ||
		value.threads.length > 100 ||
		!value.threads.every(validThread) ||
		new Set(value.threads.map(thread => thread.id)).size !== value.threads.length ||
		!count(value.daily_limit, 2000) ||
		!count(value.remaining, value.daily_limit) ||
		(value.total !== undefined && !count(value.total, Number.MAX_SAFE_INTEGER)) ||
		!count(value.scanned, 200) ||
		!count(value.synced, value.scanned)
	)
		throw new Error('Invalid thread list')
	return value
}

// The list is sorted by time first, and IDs may exceed Number.MAX_SAFE_INTEGER.
export function latestIncoming(thread: MailThread) {
	let last = ''
	for (const { direction, id } of thread.messages) {
		if (direction === 'in' && (id.length > last.length || (id.length === last.length && id > last)))
			last = id
	}
	return last
}

// Collapse only a clearly separated trailing quote. Never fold interleaved
// answers, non-quoted signatures, or the entire message. Do not parse HTML.
export function splitQuotedReply(text: string) {
	const lines = text.split(/\r?\n/)
	let start = lines.length
	let quotes = 0
	while (start > 0) {
		const line = lines[start - 1].trimStart()
		if (line.startsWith('>')) quotes++
		else if (line.trim()) break
		start--
	}
	if (quotes >= 2) {
		if (start && /(?:wrote|写道)[:：]\s*$/i.test(lines[start - 1])) start--
		const message = lines.slice(0, start).join('\n').trimEnd()
		if (message) return { message, quote: lines.slice(start).join('\n').trimStart() }
	}
	return { message: text, quote: '' }
}

export function replyHold(thread: MailThread, list: ThreadList) {
	if (!latestIncoming(thread)) {
		if (thread.followup?.paused) return thread.followup.paused
		if (!thread.can_plan || thread.followup?.status !== 'open')
			return (
				thread.block_reason ||
				(thread.can_plan
					? '可登记原信补件，到期后由你预览并确认。'
					: '尚无客户来信，仅可查看记录。')
			)
	}
	if (thread.block_reason) return thread.block_reason
	if (!thread.can_reply) return '本会话暂时无法回复。'
	if (!list.remaining) return '今日额度已用完，请核对 Amanda 的每日上限。'
	if (!thread.subject.trim() || Array.from(thread.subject).length > 160)
		return '主题无效，无法直接回复。'
	if (
		thread.messages.some(
			row => row.direction === 'out' && ['sending', 'unknown'].includes(row.state)
		)
	)
		return '上一封结果待核对，请勿重复发送。'
	return ''
}

// Neither the mailbox identity nor the destination may be edited by the client.
export function validPreview(value: ReplyPreview, thread: MailThread, body: string, now: number) {
	return (
		!!value &&
		value.thread_id === thread.id &&
		value.sender === mailbox &&
		value.recipient === thread.recipient &&
		value.subject === thread.subject &&
		value.body === body &&
		!!body &&
		typeof value.footer === 'string' &&
		!!value.footer.trim() &&
		stamp(value.expires_at) &&
		value.expires_at > now &&
		typeof value.fingerprint === 'string' &&
		/^\d{10}\.[a-f0-9]{64}$/.test(value.fingerprint) &&
		value.fingerprint.startsWith(String(value.expires_at) + '.')
	)
}

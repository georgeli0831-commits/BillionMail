import { validDelivery, type Delivery } from './delivery.ts'
export { bounceLabel } from './delivery.ts'
import { sameDesign, type MailDesign } from '../../mail-design/design.ts'

// Owner-approved batches never share a queue, transport or receipt with Resend.
export const mailbox = 'amanda@okwhiptrade.com'
const enterpriseMax = 2000
const reviewSize = 50
export const maxBatchSize = 1000

export interface AmandaLookup {
	review_id: number
	review_ids?: number[]
}

// The first id identifies a single list on older screens. Combined lists must
// preserve the complete ordered set of server-created review ids.
export function batchCapacity({ review_id, review_ids }: AmandaLookup) {
	if (!Number.isSafeInteger(review_id) || review_id <= 0) return 0
	if (review_ids === undefined) return reviewSize
	if (
		!Array.isArray(review_ids) ||
		review_ids[0] !== review_id ||
		review_ids.length > maxBatchSize / reviewSize ||
		new Set(review_ids).size !== review_ids.length ||
		review_ids.some(id => !Number.isSafeInteger(id) || id <= 0)
	)
		return 0
	return review_ids.length * reviewSize
}

export function parseBatchCount(text: string, available: number) {
	const count = Number(text)
	return /^[1-9]\d{0,3}$/.test(text) && count <= maxBatchSize && count <= available ? count : null
}
function validLimit(value: number) {
	return Number.isSafeInteger(value) && value >= 0 && value <= enterpriseMax
}
export function parseDailyLimit(text: string): number | null {
	const value = Number(text)
	return /^(0|[1-9]\d{0,3})$/.test(text) && validLimit(value) ? value : null
}
export const displayName = 'Amanda | OK Whip'
export const dispositions = {
	accepted: '阿里邮箱已受理',
	rejected: '未受理',
	sending: '正在核对',
	unknown: '结果待核实',
}
// Never show raw SMTP replies or infer a cause for historical rejections.
const failureLabels = {
	transport: '邮件连接或传输失败，请检查网络和发件服务',
	auth_failed: '邮箱登录失败，请核对发件设置',
	ali_frequency: '阿里限制发信频率，请先核对发送间隔',
	ali_spam: '阿里反垃圾系统拦截，请先核对邮件内容和发信方式',
	invalid_address: '收件地址无效，已跳过',
	recipient_rejected: '收件地址被拒收',
	rejected: '邮件服务器拒收，请核对发信记录',
	unknown: '发送结果不明，请先核对回执，勿重复发送',
	configuration: '发件配置或内容检查未通过，请先核对',
}
export function validSentTimes(times: number[] | undefined, count: number) {
	return (
		times === undefined ||
		(Array.isArray(times) &&
			times.length === count &&
			times.every(t => Number.isSafeInteger(t) && t >= 0 && t <= 253402300799))
	)
}

export interface AmandaReceipt extends Delivery {
	channel?: 'directmail'
	failure_reason?: keyof typeof failureLabels
	tracking?: boolean
	interval_seconds?: number
	next_send_at?: number
	sent_at?: number
	recipient: string
	state: keyof typeof dispositions
	reference: string
}
export interface AmandaStatus {
	interval_seconds?: number
	next_send_at?: number
	bounce_24h?: number
	batch_paused?: boolean
	pause_reason?: string
	pause_version?: number
	sender: string
	display_name: string
	reply_to: string
	company: string
	postal_address: string
	can_set_limit?: boolean
	tracking_available?: boolean
	directmail_ready?: boolean
	directmail_from?: string
	custom_limit?: number
	daily_limit: number
	remaining: number
	enabled: boolean
	block_reason: string
	receipts: AmandaReceipt[]
}
export type ContactInfo = { contact: string; company: string }
export type PersonalCopy = { recipient: string; subject: string; body: string }

const fields = /\{\{\s*(contact|company)\s*\}\}/gi
export function hasFields(text: string) {
	return /\{\{\s*(contact|company)\s*\}\}/i.test(text)
}
export function cleanField(value?: string) {
	const s = (value ?? '').trim()
	return !s ||
		Array.from(s).length > 180 ||
		/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}@{}<>]/u.test(s) ||
		/^[=+-]/.test(s)
		? ''
		: s
}

export function personalizeText(text: string, person?: ContactInfo, greeting = text) {
	const [fallback, organization] = greeting.startsWith('Hola ')
		? ['', 'su empresa']
		: greeting.startsWith('Bonjour ')
			? ['', 'votre entreprise']
			: greeting.startsWith('Guten Tag ')
				? ['', 'Ihr Unternehmen']
				: greeting.startsWith('Olá ')
					? ['', 'sua empresa']
					: /[\u3400-\u9fff]/.test(greeting)
						? ['', '贵公司']
						: ['there', 'your team']
	const name = cleanField(person?.contact)
	const company = cleanField(person?.company)
	// A missing name must never produce "Dear there" or an empty salutation.
	// Handle only a whole greeting line. Never rewrite somebody's message text.
	text = text.replace(
		/^Dear[ \t]+\{\{\s*(contact|company)\s*\}\}([ \t]+team)?[ \t]*[,，][ \t]*(?=\r?\n|$)/i,
		(_, key: string, suffix?: string) => {
			if (key.toLowerCase() === 'contact' && name) return 'Dear ' + name + ','
			if (company)
				return 'Dear ' + company + (suffix && !/\bteam$/i.test(company) ? suffix : '') + ','
			return name ? 'Dear ' + name + ',' : 'Hello,'
		}
	)
	const source =
		!name && !company && !fallback
			? text
					.replace(/^\{\{contact\}\}，您好/, '您好')
					.replace(/^(Hola|Bonjour|Guten Tag|Olá) \{\{contact\}\},/, '$1,')
			: text
	return source.replace(fields, (_, key: string) =>
		key.toLowerCase() === 'contact' ? name || company || fallback : company || organization
	)
}

// A subject has no salutation. A missing name should identify the company
// when available, never read "For there" or derive a name from an address.
export function personalizeSubject(text: string, person: ContactInfo | undefined, body: string) {
	const contact = cleanField(person?.contact) || cleanField(person?.company)
	const source = contact ? text : text.replace(/\{\{\s*contact\s*\}\}/gi, '{{company}}')
	return personalizeText(source, { contact, company: cleanField(person?.company) }, body)
}

export function copiesMatch(
	actual: PersonalCopy[] | undefined,
	expected: PersonalCopy[] | undefined,
	recipients: string[]
) {
	if (expected === undefined) return actual === undefined
	return (
		Array.isArray(expected) &&
		Array.isArray(actual) &&
		actual.length === recipients.length &&
		expected.length === actual.length &&
		actual.every(
			(item, i) =>
				item &&
				item.recipient === recipients[i] &&
				expected[i]?.recipient === item.recipient &&
				item.subject === expected[i].subject &&
				item.body === expected[i].body
		)
	)
}
export interface AmandaInput extends AmandaLookup {
	resume_only?: boolean
	channel?: 'directmail'
	stop_at?: number
	variants?: string[]
	send_at?: number
	tracking?: boolean
	design?: MailDesign
	personalized?: PersonalCopy[]
	recipients: string[]
	subject: string
	body: string
	batch_reviewed: boolean
}
export interface AmandaPreview extends AmandaStatus, Omit<AmandaInput, 'batch_reviewed'> {
	missing_subscriptions?: number[]
	tracked_slots?: number[]
	last_sent_at?: number[]
	footer: string
	fingerprint: string
	expires_at: number
}

// Budget for the largest confirmed request, including the fingerprint. A
// preview that only just fits must not fail when the final fields are added.
export function fitsDesignRequest(input: AmandaInput) {
	if (!input.design) return true
	const enc = new TextEncoder()
	const total = enc.encode(
		JSON.stringify({
			...(input.send_at ? { action: 'create', draft: input } : input),
			fingerprint: '0'.repeat(75),
			confirmed: true,
			index: input.recipients.length - 1,
		})
	).length
	const copies = input.personalized ? enc.encode(JSON.stringify(input.personalized)).length : 0
	return total <= 1024 * 1024 && total - copies <= 384 * 1024
}

export type PaceChange = { interval_seconds: number } | { resume: true; pause_version: number }
export function parseInterval(text: string) {
	const value = Number(text)
	return /^[1-9]\d{1,2}$/.test(text) && value <= 600 ? value : null
}

function validPace(row: AmandaReceipt | AmandaStatus) {
	return (
		(row.interval_seconds === undefined ||
			parseInterval(String(row.interval_seconds)) === row.interval_seconds) &&
		(row.next_send_at === undefined || validSentTimes([row.next_send_at], 1))
	)
}

export function matchesReceipt(row: AmandaReceipt, recipient: string) {
	return (
		!!row &&
		row.recipient === recipient &&
		validPace(row) &&
		validDelivery(row) &&
		typeof row.state === 'string' &&
		Object.hasOwn(dispositions, row.state) &&
		(row.channel === undefined || row.channel === 'directmail') &&
		!(
			row.failure_reason === 'invalid_address' &&
			row.bounce_reason &&
			row.bounce_reason !== 'invalid_address'
		) &&
		(row.tracking === undefined || typeof row.tracking === 'boolean') &&
		(row.failure_reason === undefined ||
			(typeof row.failure_reason === 'string' &&
				Object.hasOwn(failureLabels, row.failure_reason) &&
				(row.state === 'unknown'
					? row.failure_reason === 'unknown'
					: row.state === 'rejected' && row.failure_reason !== 'unknown'))) &&
		(row.sent_at === undefined || validSentTimes([row.sent_at], 1)) &&
		typeof row.reference === 'string' &&
		/^ws-[a-f0-9]{32}$/.test(row.reference)
	)
}

export function receiptLabel(row: AmandaReceipt) {
	if (row.failure_reason) return failureLabels[row.failure_reason]
	if (row.state === 'rejected') return '未受理，未记录具体原因'
	if (row.state === 'unknown') return failureLabels.unknown
	return dispositions[row.state]
}

export function skipInvalid(row: AmandaReceipt) {
	return (
		row.state === 'rejected' &&
		row.failure_reason === 'invalid_address' &&
		(!row.bounce_reason || row.bounce_reason === 'invalid_address')
	)
}

// Only an accepted submission can have a non-blocking delivery notice.
// Policy refusals and unclassified submission failures still stop the loop.
export function ordinaryBounce(row: AmandaReceipt) {
	return (
		!row.channel &&
		row.state === 'accepted' &&
		(row.bounce_reason === 'invalid_address' ||
			row.bounce_reason === 'invalid_domain' ||
			row.bounce_reason === 'needs_review' ||
			row.bounce_reason === 'hard_bounce' ||
			row.bounce_reason === 'soft_bounce')
	)
}

// A bare rejected state, a provider hold or a conflicting signal is not
// evidence of a definitive, recipient-specific refusal.
export function ordinaryRejection(row: AmandaReceipt) {
	return (
		!row.channel &&
		row.state === 'rejected' &&
		row.failure_reason === 'recipient_rejected' &&
		!row.sent_at &&
		!row.replied_at &&
		!row.bounced_at &&
		!row.bounce_reason
	)
}

export function canRepeat(row: AmandaReceipt): row is AmandaReceipt & { sent_at: number } {
	return row.state === 'accepted' && !!row.sent_at
}

export function readStatus(value: AmandaStatus, eligible: string[]) {
	if (
		!value ||
		value.sender !== mailbox ||
		value.reply_to !== mailbox ||
		value.display_name !== displayName ||
		typeof value.company !== 'string' ||
		typeof value.postal_address !== 'string' ||
		typeof value.enabled !== 'boolean' ||
		typeof value.block_reason !== 'string' ||
		!validLimit(value.daily_limit) ||
		!validPace(value) ||
		(value.batch_paused !== undefined && typeof value.batch_paused !== 'boolean') ||
		(value.pause_reason !== undefined && typeof value.pause_reason !== 'string') ||
		(value.pause_version !== undefined &&
			(!Number.isSafeInteger(value.pause_version) || value.pause_version < 0)) ||
		(value.custom_limit !== undefined && !validLimit(value.custom_limit)) ||
		(value.can_set_limit !== undefined && typeof value.can_set_limit !== 'boolean') ||
		(value.directmail_ready !== undefined && typeof value.directmail_ready !== 'boolean') ||
		(value.directmail_from !== undefined &&
			value.directmail_from !== 'amanda@dm.okwhiptrade.com') ||
		(value.directmail_ready && !value.directmail_from) ||
		(value.tracking_available !== undefined && typeof value.tracking_available !== 'boolean') ||
		!Number.isSafeInteger(value.remaining) ||
		value.remaining < 0 ||
		value.remaining > value.daily_limit ||
		!Array.isArray(value.receipts) ||
		value.receipts.some(
			row => !row || !eligible.includes(row.recipient) || !matchesReceipt(row, row.recipient)
		)
	)
		throw new Error('Invalid mailbox status')
	return value
}

function validTrackedSlots({ tracked_slots: slots, design, tracking }: AmandaPreview) {
	if (!tracking) return slots === undefined || (Array.isArray(slots) && !slots.length)
	return (
		Array.isArray(slots) &&
		new Set(slots).size === slots.length &&
		slots.every(index => Number.isSafeInteger(index) && !!design?.blocks[index]?.href)
	)
}

export function readPreview(
	result: AmandaPreview,
	input: AmandaInput,
	eligible: string[],
	current: AmandaStatus,
	now: number
) {
	readStatus(result, eligible)
	const capacity = batchCapacity(input)
	const allowed = new Set(eligible)
	if (
		input.batch_reviewed !== true ||
		(input.resume_only !== undefined && input.resume_only !== true) ||
		result.resume_only !== input.resume_only ||
		result.send_at !== input.send_at ||
		result.stop_at !== input.stop_at ||
		(input.stop_at !== undefined &&
			(!input.send_at ||
				!Number.isSafeInteger(input.stop_at) ||
				input.stop_at <= input.send_at ||
				input.stop_at > 253402300799)) ||
		result.channel !== input.channel ||
		(result.missing_subscriptions !== undefined &&
			(result.enabled ||
				input.channel !== 'directmail' ||
				!Array.isArray(result.missing_subscriptions) ||
				!result.missing_subscriptions.length ||
				!result.missing_subscriptions.every(
					(slot, i, all) =>
						Number.isSafeInteger(slot) &&
						slot >= 0 &&
						slot < input.recipients.length &&
						(i === 0 || slot > all[i - 1])
				))) ||
		(input.channel !== undefined &&
			(input.channel !== 'directmail' ||
				!current.directmail_from ||
				result.directmail_from !== current.directmail_from ||
				(result.enabled && (!current.directmail_ready || !result.directmail_ready)))) ||
		JSON.stringify(result.variants) !== JSON.stringify(input.variants) ||
		(input.variants !== undefined &&
			(!input.personalized ||
				input.variants.length !== input.recipients.length ||
				!input.variants.every(v => /^[A-D]$/.test(v)))) ||
		(result.tracking !== undefined && typeof result.tracking !== 'boolean') ||
		(result.tracking ?? false) !== (input.tracking ?? false) ||
		(input.tracking &&
			(!input.design || !current.tracking_available || !result.tracking_available)) ||
		(input.send_at !== undefined &&
			(!Number.isSafeInteger(input.send_at) ||
				input.send_at < Math.floor(now) + 60 ||
				input.send_at > Math.floor(now) + 30 * 86400)) ||
		!capacity ||
		input.recipients.length > capacity ||
		new Set(input.recipients.map(email => email.toLowerCase())).size !== input.recipients.length ||
		result.review_id !== input.review_id ||
		!batchCapacity(result) ||
		JSON.stringify(result.review_ids) !== JSON.stringify(input.review_ids) ||
		result.subject !== input.subject ||
		result.body !== input.body ||
		!sameDesign(result.design, input.design) ||
		!validTrackedSlots(result) ||
		!copiesMatch(result.personalized, input.personalized, input.recipients) ||
		result.company !== current.company ||
		result.postal_address !== current.postal_address ||
		!Array.isArray(result.recipients) ||
		!input.recipients.length ||
		result.recipients.length !== input.recipients.length ||
		result.recipients.some(
			(address, i) => address !== input.recipients[i] || !allowed.has(address)
		) ||
		!validSentTimes(result.last_sent_at, input.recipients.length) ||
		result.receipts.some(row => {
			const index = input.recipients.indexOf(row.recipient)
			return (
				index >= 0 &&
				(input.resume_only || !canRepeat(row) || (result.last_sent_at?.[index] ?? 0) < row.sent_at)
			)
		}) ||
		typeof result.footer !== 'string' ||
		!result.footer.trim() ||
		typeof result.fingerprint !== 'string' ||
		!/^\d{10}\.[a-f0-9]{64}$/.test(result.fingerprint) ||
		!Number.isSafeInteger(result.expires_at) ||
		result.expires_at <= now ||
		!result.fingerprint.startsWith(String(result.expires_at) + '.')
	)
		throw new Error('Invalid batch preview')
	return result
}

export function hold(status: AmandaStatus, count: number) {
	if (status.batch_paused) return status.pause_reason || '批量发送已暂停。请检查退信后再解除暂停。'
	if (status.block_reason) return status.block_reason
	if (!status.enabled) return '客户外发未开放。可以审核，不会发送。'
	if (!status.company.trim() || !status.postal_address.trim()) return '运营主体或邮寄地址尚未确认。'
	if (count > status.remaining || !status.remaining)
		return (
			'所选 ' +
			count +
			' 人，今日剩余 ' +
			status.remaining +
			' 封。请减少人数、调整每日上限或改日重新审核。'
		)
	return ''
}

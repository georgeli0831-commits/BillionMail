import { validDelivery, type Delivery } from './delivery.ts'
export { bounceLabels, bounceLabel } from './delivery.ts'

interface TrackedLink {
	label: string
	url: string
	clicks: number
	last_click: number
}
type Variant = 'A' | 'B' | 'C' | 'D'
export interface Engagement extends Delivery {
	replies?: number
	campaign_id?: string
	variant?: Variant | ''
	channel?: 'amanda' | 'directmail' | ''
	reference: string
	recipient: string
	company: string
	subject: string
	sent_at: number
	review_id: number
	tracked: boolean
	opens: number
	last_open: number
	automated: number
	replied: boolean
	suppressed: boolean
	links: TrackedLink[]
}
export interface EngagementReport {
	enabled: boolean
	truncated: boolean
	rows: Engagement[]
}

const count = (value: number) => Number.isSafeInteger(value) && value >= 0
const timestamp = (value: number) => count(value) && value < 253402300800
function validLink(link: TrackedLink) {
	return (
		link &&
		typeof link.label === 'string' &&
		typeof link.url === 'string' &&
		count(link.clicks) &&
		timestamp(link.last_click)
	)
}

export function readEngagement(report: EngagementReport) {
	if (
		!report ||
		typeof report.enabled !== 'boolean' ||
		typeof report.truncated !== 'boolean' ||
		!Array.isArray(report.rows) ||
		report.rows.length > 1000
	)
		throw new Error('Invalid report')
	const seen = new Set<string>()
	const stopped = new Set<string>()
	const rows = report.rows.map(row => {
		if (
			!row ||
			typeof row.reference !== 'string' ||
			!row.reference ||
			seen.has(row.reference) ||
			typeof row.recipient !== 'string' ||
			!row.recipient.trim() ||
			(row.campaign_id !== undefined &&
				(typeof row.campaign_id !== 'string' ||
					(row.campaign_id !== '' && !/^ws-[a-f0-9]{32}$/.test(row.campaign_id)))) ||
			(row.variant !== undefined && !['', 'A', 'B', 'C', 'D'].includes(row.variant)) ||
			(row.channel !== undefined && !['', 'amanda', 'directmail'].includes(row.channel)) ||
			typeof row.subject !== 'string' ||
			typeof row.company !== 'string' ||
			!timestamp(row.sent_at) ||
			!row.sent_at ||
			!count(row.review_id) ||
			typeof row.tracked !== 'boolean' ||
			typeof row.replied !== 'boolean' ||
			typeof row.suppressed !== 'boolean' ||
			!validDelivery(row) ||
			(row.replies !== undefined && !count(row.replies)) ||
			!count(row.opens) ||
			!timestamp(row.last_open) ||
			!count(row.automated) ||
			(row.links !== null && (!Array.isArray(row.links) || !row.links.every(validLink)))
		) {
			throw new Error('Invalid engagement')
		}
		seen.add(row.reference)
		if (row.suppressed) stopped.add(emailKey(row))
		return { ...row, links: row.links ?? [] }
	})
	// Filtering to a prior mailing must not restore a suppressed address.
	for (const row of rows) if (stopped.has(emailKey(row))) row.suppressed = true
	return { ...report, rows }
}

export const emailKey = (row: Engagement) => row.recipient.trim().toLowerCase()

export const filters = {
	all: '全部客户',
	opened: '有打开信号',
	clicked: '点击过链接',
	replied: '已回复',
	priority: '重点跟进',
	silent: '暂无互动',
	untracked: '未跟踪',
	automated: '有自动请求',
}
export type Filter = keyof typeof filters
export function clicks(row: Engagement) {
	return row.links.reduce((sum, link) => sum + link.clicks, 0)
}
export function matches(row: Engagement, filter: Filter) {
	switch (filter) {
		case 'all':
			return true
		case 'opened':
			return row.tracked && row.opens > 0
		case 'clicked':
			return row.tracked && clicks(row) > 0
		case 'replied':
			return row.replied
		case 'priority':
			return (
				!row.suppressed && !row.bounce_reason && (row.replied || (row.tracked && clicks(row) > 0))
			)
		case 'silent':
			return !row.bounce_reason && row.tracked && row.opens === 0 && !row.replied && !clicks(row)
		case 'untracked':
			return !row.tracked
		case 'automated':
			return row.automated > 0
	}
}

export function searchRows(rows: Engagement[], query: string, review: number) {
	const term = query.trim().toLowerCase()
	return rows.filter(
		row =>
			(!review || row.review_id === review) &&
			(!term ||
				[
					row.recipient,
					row.company,
					row.subject,
					...row.links.flatMap(link => [link.label, link.url]),
				].some(value => value.toLowerCase().includes(term)))
	)
}

export function people(rows: Engagement[]) {
	return (Object.keys(filters) as Filter[]).map(key => {
		const emails = new Set(rows.filter(row => matches(row, key)).map(emailKey))
		return { key, label: filters[key], count: emails.size }
	})
}

export const segments = {
	priority: '重点跟进',
	reply: '已回复',
	click: '点击未回复',
	repeat: '多次打开',
	open: '打开未回复',
	quiet: '无互动信号',
	untracked: '未跟踪',
	stopped: '停止跟进',
}

export type Segment = keyof typeof segments

// One message per mailbox. A repeat campaign must not double-count a customer.
// Use the latest *sent* message; a delayed reply belongs to the original send.
export function latestCustomers(rows: Engagement[]) {
	const latest = new Map<string, Engagement>()
	for (const row of rows) {
		const key = emailKey(row)
		if ((latest.get(key)?.sent_at ?? 0) < row.sent_at) latest.set(key, row)
	}
	return [...latest.values()].sort((a, b) => b.sent_at - a.sent_at)
}

export function inSegment(row: Engagement, key: Segment) {
	if (row.suppressed) return key === 'stopped'
	if (row.bounce_reason) return false
	switch (key) {
		case 'stopped':
			return false
		case 'priority':
			return matches(row, 'priority')
		case 'reply':
			return row.replied
		case 'click':
			return matches(row, 'clicked') && !row.replied
		case 'repeat':
			return row.tracked && row.opens >= 2
		case 'open':
			return matches(row, 'opened') && !row.replied
		case 'quiet':
			return matches(row, 'silent')
		case 'untracked':
			return !row.tracked
	}
}

export function campaignReports(rows: Engagement[]) {
	const campaigns = new Map<string, Map<Variant, Engagement[]>>()
	for (const row of rows) {
		if (!row.campaign_id?.trim() || !row.variant) continue
		const campaign = campaigns.get(row.campaign_id) ?? new Map<Variant, Engagement[]>()
		const batch = campaign.get(row.variant) ?? []
		batch.push(row)
		campaign.set(row.variant, batch)
		campaigns.set(row.campaign_id, campaign)
	}
	return [...campaigns]
		.map(([id, campaign]) => {
			const versions = [...campaign]
				.sort(([a], [b]) => a.localeCompare(b))
				.map(([version, messages]) => {
					const unique = (records: Engagement[]) => new Set(records.map(emailKey)).size
					const size = unique(messages)
					const tracked = unique(messages.filter(row => row.tracked))
					const linked = unique(messages.filter(row => row.tracked && row.links.length > 0))
					const rate = (key: 'opened' | 'clicked' | 'replied', denominator: number) => {
						const n = unique(messages.filter(row => matches(row, key)))
						return {
							n,
							denominator,
							percent: denominator ? Number(((100 * n) / denominator).toFixed(1)) + '%' : '—',
						}
					}
					return {
						version,
						size,
						subject: messages[0].subject,
						opens: rate('opened', tracked),
						clicks: rate('clicked', linked),
						replies: rate('replied', size),
					}
				})
			const time = Math.max(...[...campaign.values()].flat().map(row => row.sent_at))
			return { id, versions, time }
		})
		.sort((a, b) => b.time - a.time)
}

// Count letters here. Interaction filters deduplicate *people* separately.
export function deliverySummary(rows: Engagement[]) {
	const bounced = rows.filter(row => row.bounce_reason)
	return {
		accepted: rows.length,
		bounced: bounced.length,
		unknown: rows.length - bounced.length,
	}
}

interface TrackedLink {
	label: string
	url: string
	clicks: number
	last_click: number
}
export interface Engagement {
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
	const rows = report.rows.map(row => {
		if (
			!row ||
			typeof row.reference !== 'string' ||
			!row.reference ||
			seen.has(row.reference) ||
			typeof row.recipient !== 'string' ||
			!row.recipient.trim() ||
			typeof row.subject !== 'string' ||
			typeof row.company !== 'string' ||
			!timestamp(row.sent_at) ||
			!row.sent_at ||
			!count(row.review_id) ||
			typeof row.tracked !== 'boolean' ||
			typeof row.replied !== 'boolean' ||
			typeof row.suppressed !== 'boolean' ||
			!count(row.opens) ||
			!timestamp(row.last_open) ||
			!count(row.automated) ||
			(row.links !== null && (!Array.isArray(row.links) || !row.links.every(validLink)))
		) {
			throw new Error('Invalid engagement')
		}
		seen.add(row.reference)
		return { ...row, links: row.links ?? [] }
	})
	return { ...report, rows }
}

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
			return !row.suppressed && (row.replied || (row.tracked && clicks(row) > 0))
		case 'silent':
			return row.tracked && row.opens === 0 && !row.replied && !clicks(row)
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
				[row.recipient, row.company, row.subject, ...row.links.map(link => link.label)].some(
					value => value.toLowerCase().includes(term)
				))
	)
}

export function people(rows: Engagement[]) {
	return (Object.keys(filters) as Filter[]).map(key => {
		const emails = new Set(
			rows.filter(row => matches(row, key)).map(row => row.recipient.trim().toLowerCase())
		)
		return { key, label: filters[key], count: emails.size }
	})
}

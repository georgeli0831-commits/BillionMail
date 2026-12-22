import { bounceLabel, validDelivery, type Delivery } from './delivery.ts'
export { deliveryMatches, deliveryFilters, type DeliveryFilter } from './delivery.ts'

export type HistoryEntry = Delivery & { sent_at: number; pending: boolean; hard_bounce?: boolean }
type IndexRow = HistoryEntry & { key: string }

export type CompanyHistoryEntry = {
	company_id: number
	sent_at?: number
	received_at?: number
	inquiry_group?: boolean
	quoted_group?: boolean
	deal_group?: boolean
	returning_group?: boolean
	owner_group?: number
	owner_version?: number
	owner_conflict?: boolean
}

const beijing = new Intl.DateTimeFormat('zh-CN', {
	timeZone: 'Asia/Shanghai',
	year: 'numeric',
	month: '2-digit',
	day: '2-digit',
	hour: '2-digit',
	minute: '2-digit',
	hourCycle: 'h23',
})

export function sentLabel(seconds: number, pending = false, entry?: Delivery) {
	if (!seconds) return '结果待核实'
	return [
		'已发过',
		beijing.format(seconds * 1000),
		entry?.bounce_reason ? '已退信 · ' + bounceLabel(entry) : entry ? '已受理，未见退信' : '',
		entry?.replied_at ? '已回复' : '',
		pending ? '另有待核实' : '',
	]
		.filter(Boolean)
		.join(' · ')
}

function companyIndex(rows: (CompanyHistoryEntry & { key: string })[] | null) {
	// A missing, oversized or invalid company snapshot must not erase valid
	// delivery evidence, or imply that an address has never been contacted.
	if (!Array.isArray(rows) || rows.length > 50000) return
	const index = new Map<string, CompanyHistoryEntry>()
	for (const row of rows) {
		if (
			!row ||
			typeof row.key !== 'string' ||
			!/^[0-9a-f]{64}$/.test(row.key) ||
			index.has(row.key) ||
			!Number.isSafeInteger(row.company_id) ||
			row.company_id < 0 ||
			[row.sent_at, row.received_at].some(
				v => v !== undefined && (!Number.isSafeInteger(v) || v <= 0 || v > 253402300799)
			) ||
			[row.owner_group, row.owner_version].some(
				v => v !== undefined && (!Number.isSafeInteger(v) || v <= 0)
			) ||
			!!row.owner_group !== !!row.owner_version ||
			[
				row.inquiry_group,
				row.quoted_group,
				row.deal_group,
				row.returning_group,
				row.owner_conflict,
			].some(v => v !== undefined && typeof v !== 'boolean')
		)
			return
		index.set(row.key, row)
	}
	return index
}

// The server sends only salted email identifiers for its own records. Spreadsheet
// cells and the identifiers calculated here never leave this browser.
export async function matchHistory(result: unknown, keys: string[], signal: AbortSignal) {
	const data = result as {
		salt: string
		rows: IndexRow[]
		companies: (CompanyHistoryEntry & { key: string })[] | null
	}
	if (
		!data ||
		typeof data.salt !== 'string' ||
		!/^[0-9a-f]{32}$/.test(data.salt) ||
		!Array.isArray(data.rows) ||
		data.rows.length > 50000 ||
		keys.length > 1000
	)
		throw new Error()
	const index = new Map<string, HistoryEntry>()
	for (const row of data.rows) {
		if (
			!row ||
			typeof row.key !== 'string' ||
			!/^[0-9a-f]{64}$/.test(row.key) ||
			!Number.isSafeInteger(row.sent_at) ||
			row.sent_at < 0 ||
			row.sent_at > 253402300799 ||
			typeof row.pending !== 'boolean' ||
			!validDelivery(row) ||
			(row.hard_bounce !== undefined && typeof row.hard_bounce !== 'boolean') ||
			(!row.sent_at && !row.pending) ||
			index.has(row.key)
		)
			throw new Error()
		index.set(row.key, {
			sent_at: row.sent_at,
			pending: row.pending,
			...(row.hard_bounce ? { hard_bounce: true } : {}),
			...(row.bounce_reason ? { bounce_reason: row.bounce_reason } : {}),
			...(row.bounced_at ? { bounced_at: row.bounced_at } : {}),
			...(row.replied_at ? { replied_at: row.replied_at } : {}),
		})
	}
	const organizations = companyIndex(data.companies)
	const companies = organizations && new Map<string, CompanyHistoryEntry>()
	const hits = new Map<string, HistoryEntry>()
	const encoder = new TextEncoder()
	for (let i = 0; i < keys.length; i += 50) {
		signal.throwIfAborted()
		await Promise.all(
			keys.slice(i, i + 50).map(async key => {
				const bytes = await crypto.subtle.digest('SHA-256', encoder.encode(data.salt + ':' + key))
				const digest = Array.from(new Uint8Array(bytes), n => n.toString(16).padStart(2, '0')).join(
					''
				)
				const found = index.get(digest)
				if (found) hits.set(key, found)
				const company = organizations?.get(digest)
				if (company) companies?.set(key, company)
			})
		)
	}
	signal.throwIfAborted()
	return { sent: hits, companies }
}

import type { ParsedSheet } from '../../outreach/sourcing/parser-core'
import { LIMITS } from '../../outreach/sourcing/parser-limits.ts'
import { cleanField, maxBatchSize } from './amanda.ts'

// Mirrors bulkmail.parseManualRecipients. The server still makes the final
// decision about eligibility, permission, suppression and prior deliveries.
export const RECIPIENT_LIMIT = 50
// Other consumers still submit a single manual review, capped at 50 rows.
export const AMANDA_SHEET_LIMIT = Math.min(LIMITS.rows, maxBatchSize)
export const PAGE_SIZE = 20
export const ROW_LABELS = {
	available: '可选择',
	reviewed: '已提交审核',
	processed: '本次已排队',
	duplicate: '重复',
	invalid: '无效',
	empty: '空行',
}
type Status = keyof typeof ROW_LABELS
export type RecipientFilter =
	| Status
	| 'selected'
	| 'all'
	| 'unreviewed'
	| 'missing-contact'
	| 'missing-company'
export interface ColumnChoice {
	header: boolean
	email: number | null
	company: number | null
	contact?: number | null
}
export interface SheetRecipient {
	line: number
	address: string
	key: string
	company: string
	contact?: string
	status: Status
	reason: string
}

const encoder = new TextEncoder()
const atom = /^[a-zA-Z0-9!#$%&'*+/=?^_`{|}~-]+$/
const formula = /^['"]?[=+@-]/

export function recipientAddress(raw: string): string {
	// No display names, lists, commands, line breaks or spreadsheet formulas.
	if (/[\p{Cc}\p{Cf}\p{Zl}\p{Zp},;，；、]/u.test(raw)) return ''
	const text = raw.trim()
	const parts = text.split('@')
	if (parts.length !== 2 || encoder.encode(text).length > 320 || formula.test(text)) return ''
	const [local, domain] = parts
	if (!local.split('.').every(part => atom.test(part))) return ''
	if (!/^[\p{L}\p{M}\p{N}.。．｡-]+$/u.test(domain)) return ''
	// Use the browser's IDNA conversion only. The suffix prevents a numeric
	// final label being silently rewritten by the URL parser as an IPv4 host.
	let hostname: string
	try {
		hostname = new URL(`https://${domain}.invalid`).hostname
	} catch {
		return ''
	}
	if (!hostname.endsWith('.invalid')) return ''
	const ascii = hostname.slice(0, -'.invalid'.length)
	if (
		ascii.length > 253 ||
		!ascii.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
	)
		return ''
	const address = local + '@' + ascii
	return address.length <= 320 ? address : ''
}

const emailLabel =
	/^(?:e?mail(?:address)?|电子邮件(?:地址)?|邮件地址|电子邮箱|(?:联系|客户|公司|收件人)?邮箱(?:地址)?)$/
const contactLabel =
	/^(?:联系人(?:姓名|名字)?|收件人(?:姓名)?|客户姓名|姓名|称呼|名字|contact(?:name|person|firstname)?|name|fullname|firstname|givenname|recipientname|customername)$/
const companyLabel =
	/^(?:公司(?:名称|名)?|企业(?:名称|名)?|company(?:name)?|organisation|organization|businessname)$/
const labelKey = (name: string) => name.toLowerCase().replace(/[\s_-]/g, '')

// Do not guess which person's name to use when an export has several name columns.
function contactColumn(sheet: ParsedSheet, email: number | null, company: number | null) {
	const found = sheet.columns.flatMap((label, index) =>
		index !== email && index !== company && contactLabel.test(labelKey(label)) ? [index] : []
	)
	return found.length === 1 ? found[0] : null
}

export function suggestColumns(sheet: ParsedSheet): ColumnChoice {
	const first = sheet.firstRow ?? sheet.columns
	const labels = sheet.columns.map(labelKey)
	const header =
		!first.some(text => recipientAddress(text)) &&
		(sheet.rows.length > 0 || labels.some(name => emailLabel.test(name)))
	const unique = (predicate: (label: string, index: number) => boolean) => {
		const indices = labels.flatMap((label, index) => (predicate(label, index) ? [index] : []))
		return indices.length === 1 ? indices[0] : null
	}
	const sample = [first, ...sheet.rows.slice(0, 24)]
	const email =
		labels.length === 1
			? 0
			: ((header ? unique(name => emailLabel.test(name)) : null) ??
				unique((_, index) => sample.some(row => recipientAddress(row[index] || ''))))
	const company = header ? unique(name => companyLabel.test(name)) : null
	const contact = header ? contactColumn(sheet, email, company) : null
	return { header, email, company: company === email ? null : company, contact }
}

export function processedKeys(addresses: readonly string[] = []): Set<string> {
	return new Set(addresses.map(address => recipientAddress(address).toLowerCase()).filter(Boolean))
}

export function inspectRecipients(
	sheet: ParsedSheet,
	choice: ColumnChoice,
	processed: ReadonlySet<string>,
	reviewed: ReadonlySet<string> = new Set()
) {
	const { header, email, company } = choice
	const counts: Record<Status, number> = {
		available: 0,
		reviewed: 0,
		processed: 0,
		duplicate: 0,
		invalid: 0,
		empty: 0,
	}
	const rows: SheetRecipient[] = []
	const source = header ? sheet.rows : [sheet.firstRow ?? sheet.columns, ...sheet.rows]
	const result = { counts, rows, message: '' }
	if (source.length > LIMITS.rows)
		return { ...result, message: '最多读取 1000 行数据，请拆分表格。' }
	if (!source.length)
		return { ...result, message: '表头下没有数据。如果首行就是邮箱，请取消勾选“首行是表头”。' }
	if (email === null || !Number.isInteger(email) || email < 0 || email >= sheet.columns.length)
		return { ...result, message: '请选择包含收件人邮箱的列。' }
	const formulas = new Set<number>()
	const formulaRows = new Set<number>()
	for (const [row, column] of sheet.formulaCells || []) {
		formulaRows.add(row)
		if (column === email) formulas.add(row)
	}
	const contact = choice.contact
	const field = (fields: string[], index: number | null | undefined) => {
		if (index == null || index === email) return ''
		const text = fields[index]?.trim() || ''
		return formula.test(text) ? '' : cleanField(text)
	}
	const seen = new Set<string>()
	for (const [index, fields] of source.entries()) {
		const physical = header ? index + 1 : index
		const raw = fields[email] || ''
		const text = raw.trim()
		// The local parser returns an empty cell for every Excel formula. A
		// formula in another column (e.g. a total) must not suppress the greeting.
		const name = field(fields, company)
		const person = contact === company ? '' : field(fields, contact)
		const isFormula = formulas.has(physical) || formula.test(text)
		const address = isFormula ? '' : recipientAddress(raw)
		const key = address.toLowerCase()
		let status: Status
		let reason = ''
		if (!formulaRows.has(physical) && fields.every(cell => !cell.trim())) {
			status = 'empty'
		} else if (!address) {
			status = 'invalid'
			reason = isFormula ? '公式或特殊前缀' : !text ? '缺少邮箱' : '每格仅限一个有效邮箱'
		} else if (seen.has(key)) {
			status = 'duplicate'
		} else {
			seen.add(key)
			status = processed.has(key) ? 'processed' : reviewed.has(key) ? 'reviewed' : 'available'
		}
		counts[status]++
		rows.push({
			line: physical + 1,
			address: address || (isFormula ? '' : text.slice(0, 320)),
			key,
			...(person ? { contact: person } : {}),
			company: name,
			status,
			reason,
		})
	}
	return result
}

export function canSelect(row: SheetRecipient) {
	return row.status === 'available' || row.status === 'reviewed'
}

export function defaultFilter(reviewed: ReadonlySet<string>): RecipientFilter {
	return reviewed.size ? 'unreviewed' : 'available'
}

export function filterRecipients(
	rows: SheetRecipient[],
	status: RecipientFilter,
	search: string,
	selected: ReadonlySet<string>
) {
	const query = search.trim().toLowerCase()
	return rows.filter(row => {
		if (status === 'missing-contact' || status === 'missing-company') {
			if (!canSelect(row) || (status === 'missing-contact' ? row.contact : row.company))
				return false
		} else if (status === 'selected') {
			if (!canSelect(row) || !selected.has(row.key)) return false
		} else if (status === 'available') {
			if (!canSelect(row)) return false
		} else if (status === 'unreviewed') {
			if (row.status !== 'available') return false
		} else if (status !== 'all' && row.status !== status) return false
		return (
			!query ||
			row.address.toLowerCase().includes(query) ||
			row.company.toLowerCase().includes(query) ||
			!!row.contact?.toLowerCase().includes(query)
		)
	})
}

// Always serialize from the current sheet, never from arbitrary UI text.
// The address column is the sole field allowed to cross the component boundary.
export function selectedAddresses(
	rows: SheetRecipient[],
	selected?: ReadonlySet<string>,
	limit = RECIPIENT_LIMIT
): string[] {
	if (!Number.isSafeInteger(limit) || limit < 1 || limit > LIMITS.rows) return []
	const out: string[] = []
	const seen = new Set<string>()
	for (const row of rows) {
		if (!canSelect(row) || (selected && !selected.has(row.key)) || seen.has(row.key)) continue
		const address = recipientAddress(row.address)
		if (!address || address.toLowerCase() !== row.key) continue
		seen.add(row.key)
		out.push(address)
		if (out.length === limit) break
	}
	return out
}

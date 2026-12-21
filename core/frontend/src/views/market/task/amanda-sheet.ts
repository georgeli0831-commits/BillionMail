import type { BulkMailPreviewRow, BulkMailReview } from '@/api/modules/bulk-mail-preview'
import { AMANDA_SHEET_LIMIT, RECIPIENT_LIMIT, recipientAddress } from './sheet-recipients.ts'

// Amanda's owner may review a previous successful send. Keep the evidence
// and shared assessment intact for the other channels and for the reminder.
export function canReviewAmanda(row: BulkMailPreviewRow) {
	return (
		typeof row.delivery_address === 'string' &&
		!!row.delivery_address &&
		row.delivery_address.toLowerCase() === row.email &&
		Array.isArray(row.company_ids) &&
		!row.company_ids.length &&
		(row.status === 'already_sent'
			? row.reason === 'positive_send_evidence' &&
				typeof row.last_sent_at === 'number' &&
				Number.isSafeInteger(row.last_sent_at) &&
				row.last_sent_at > 0 &&
				row.last_sent_at <= 253402300799 &&
				['outreach', 'campaign_https', 'campaign_smtp', 'api_mail'].includes(
					row.history_source ?? ''
				)
			: (row.last_sent_at === undefined || row.last_sent_at === 0) &&
				(row.history_source === undefined || row.history_source === '') &&
				((row.status === 'eligible' && row.reason === 'opt_in_without_matching_send') ||
					(row.status === 'review' && row.reason === 'missing_email_opt_in')))
	)
}

export function matchesSheetRows(addresses: string[], rows: BulkMailPreviewRow[], limit: number) {
	if (
		!addresses.length ||
		addresses.length > limit ||
		!Array.isArray(rows) ||
		addresses.length !== rows.length
	)
		return false
	const unique = new Set(addresses.map(email => email.toLowerCase()))
	return (
		unique.size === addresses.length &&
		addresses.every((address, index) => {
			const row = rows[index]
			return (
				Array.isArray(row?.company_ids) &&
				row.company_ids.length === 0 &&
				row.email === address.toLowerCase() &&
				row.delivery_address === address
			)
		})
	)
}

// Each manual submission runs the server precheck and stores its snapshot. A
// retry after an interrupted response must use the same key for every group.
export function newSheetIntent(selection: string) {
	const addresses = selection.split('\n')
	if (
		addresses.some(a => !a || recipientAddress(a) !== a) ||
		addresses.length > AMANDA_SHEET_LIMIT ||
		new Set(addresses.map(a => a.toLowerCase())).size !== addresses.length
	)
		throw new Error('Invalid sheet selection')
	const keys = Array.from({ length: Math.ceil(addresses.length / RECIPIENT_LIMIT) }, () =>
		crypto.randomUUID()
	)
	return { selection, keys }
}

export async function saveAmandaSheet(
	intent: ReturnType<typeof newSheetIntent>,
	submit: (addresses: string, key: string) => Promise<BulkMailReview>,
	current: () => boolean,
	progress: (checked: number, total: number) => void
): Promise<BulkMailReview | null> {
	const addresses = intent.selection.split('\n')
	const ids: number[] = []
	const rows: BulkMailPreviewRow[] = []
	let first: BulkMailReview | undefined
	for (const key of intent.keys) {
		if (!current()) return null
		const group = addresses.slice(rows.length, rows.length + RECIPIENT_LIMIT)
		const record = await submit(group.join('\n'), key)
		if (!current()) return null
		if (
			record?.batch_id !== 0 ||
			record.status !== 'pending_review' ||
			record.campaign ||
			record.snapshot?.batch_id !== 0 ||
			record.recipient_count !== group.length ||
			!Number.isSafeInteger(record.id) ||
			record.id <= 0 ||
			ids.includes(record.id) ||
			!Number.isSafeInteger(record.created_by) ||
			record.created_by <= 0 ||
			(first && first.created_by !== record.created_by) ||
			record.review_ids !== undefined ||
			!matchesSheetRows(group, record.snapshot.rows, RECIPIENT_LIMIT)
		)
			throw new Error('Invalid review group')
		first ??= record
		ids.push(record.id)
		rows.push(...record.snapshot.rows)
		progress(rows.length, addresses.length)
	}
	if (!first || !matchesSheetRows(addresses, rows, AMANDA_SHEET_LIMIT))
		throw new Error('Incomplete review')
	return ids.length === 1
		? first
		: {
				...first,
				review_ids: ids,
				recipient_count: rows.length,
				snapshot: { batch_id: 0, rows },
			}
}

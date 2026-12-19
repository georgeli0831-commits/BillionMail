export type HistoryEntry = { sent_at: number; pending: boolean }
type IndexRow = HistoryEntry & { key: string }

// The server sends only salted identifiers for its own records. Spreadsheet
// cells and the identifiers calculated here never leave this browser.
export async function matchHistory(result: unknown, keys: string[], signal: AbortSignal) {
	const data = result as { salt: string; rows: IndexRow[] }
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
			(!row.sent_at && !row.pending) ||
			index.has(row.key)
		)
			throw new Error()
		index.set(row.key, { sent_at: row.sent_at, pending: row.pending })
	}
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
			})
		)
	}
	signal.throwIfAborted()
	return hits
}

export interface SuppressionEntry {
	id: number
	kind: 'email' | 'domain'
	value: string
	reason: string
	source: string
	created_at: number
	updated_at: number
	created_by: string
}

export interface SuppressionInput {
	kind: 'email' | 'domain'
	value: string
	reason: string
	source: string
}

export interface WriteIntent {
	signature: string
	idempotency_key: string
}

// A transport failure may follow a committed write. Retry the same intent with
// the same key; editing its content starts a new intent instead.
export function writeIntent(
	previous: WriteIntent | null,
	payload: unknown,
	createKey: () => string = () => crypto.randomUUID()
): WriteIntent {
	const signature = JSON.stringify(payload)
	return previous?.signature === signature ? previous : { signature, idempotency_key: createKey() }
}

export function suppressionEnabled(data: unknown): boolean {
	return (
		typeof data === 'object' &&
		data !== null &&
		'okwhip_u1_enabled' in data &&
		data.okwhip_u1_enabled === true
	)
}

export function suppressionCount(value: unknown): number | undefined {
	return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined
}

export function validSuppressionPage(
	data: unknown
): data is { list: SuppressionEntry[]; total: number } {
	if (typeof data !== 'object' || data === null) return false
	const page = data as { list?: unknown; total?: unknown }
	return (
		suppressionCount(page.total) !== undefined &&
		Array.isArray(page.list) &&
		page.list.every(entry => {
			if (typeof entry !== 'object' || entry === null) return false
			return (
				Number.isSafeInteger(entry.id) &&
				entry.id > 0 &&
				(entry.kind === 'email' || entry.kind === 'domain') &&
				['value', 'reason', 'source', 'created_by'].every(key => typeof entry[key] === 'string') &&
				['created_at', 'updated_at'].every(key => suppressionCount(entry[key]) !== undefined)
			)
		})
	)
}

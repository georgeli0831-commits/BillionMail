import { recipientAddress } from './sheet-recipients.ts'

export const routeLabels = {
	no_mail: '域名明确拒收邮件',
	no_route: '查不到收信地址',
	unknown: '暂时无法确认，可保留',
	fallback: '仅有备用地址，收信情况不确定',
	mx: '域名已设置收信',
}

export type MailRoute = keyof typeof routeLabels
export interface MailRouteRow {
	address: string
	status: MailRoute
}

type Lookup = (payload: { domains: string[] }, signal: AbortSignal) => Promise<unknown>

function addressDomain(address: string): string {
	const domain = recipientAddress(address).split('@')[1] || ''
	if (!domain.includes('.') || /\.\d+$/.test(domain)) return ''
	return domain
}

// Never let a missing, duplicate or stale row classify the wrong address.
function readBatch(result: unknown, domains: string[]): Map<string, MailRoute> {
	const rows = (result as { rows?: unknown })?.rows
	if (!Array.isArray(rows) || rows.length !== domains.length) throw new Error()
	const found = new Map<string, MailRoute>()
	for (const row of rows) {
		if (
			!domains.includes(row?.domain) ||
			found.has(row.domain) ||
			typeof row.status !== 'string' ||
			!Object.prototype.hasOwnProperty.call(routeLabels, row.status)
		)
			throw new Error()
		found.set(row.domain, row.status)
	}
	return found
}

export async function checkMailRoutes(
	addresses: string[],
	signal: AbortSignal,
	lookup: Lookup,
	progress: (checked: number, total: number) => void
): Promise<MailRouteRow[]> {
	const entries = addresses.map(address => ({ address, domain: addressDomain(address) }))
	const domains = [...new Set(entries.map(entry => entry.domain).filter(Boolean))]
	const result = new Map<string, MailRoute>()
	progress(0, domains.length)
	for (let start = 0; start < domains.length; start += 50) {
		signal.throwIfAborted()
		const batch = domains.slice(start, start + 50)
		const raw = await lookup({ domains: batch }, signal)
		signal.throwIfAborted()
		for (const [domain, status] of readBatch(raw, batch)) result.set(domain, status)
		progress(result.size, domains.length)
	}
	return entries.map(({ address, domain }) => ({
		address,
		status: result.get(domain) ?? 'unknown',
	}))
}

export function likelyUnreachable(row: MailRouteRow) {
	return row.status === 'no_mail' || row.status === 'no_route'
}

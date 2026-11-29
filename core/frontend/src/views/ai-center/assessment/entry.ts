import type { CompanyDetail, Strategy } from '@/types/sourcing'
interface EntryAPI {
	company(id: number): Promise<CompanyDetail>
	strategy(id: number, version?: number): Promise<Strategy>
}
export function positiveQueryID(value: unknown): number | null {
	if (typeof value !== 'string' || !/^[1-9]\d{0,15}$/.test(value)) return null
	const id = Number(value)
	return Number.isSafeInteger(id) ? id : null
}
export async function resolveAssessmentEntry(
	companyValue: unknown,
	strategyValue: unknown,
	api: EntryAPI
) {
	const companyID = positiveQueryID(companyValue)
	const requestedStrategy = strategyValue === undefined ? null : positiveQueryID(strategyValue)
	if (!companyID || (strategyValue !== undefined && !requestedStrategy)) throw new Error('entry')
	const detail = await api.company(companyID)
	if (
		detail.company.id !== companyID ||
		(requestedStrategy && requestedStrategy !== detail.company.strategy_id)
	)
		throw new Error('entry')
	const strategy = await api.strategy(detail.company.strategy_id)
	if (strategy.id !== detail.company.strategy_id || strategy.status !== 'active')
		throw new Error('entry')
	return { company: detail.company, strategy }
}

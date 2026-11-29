import type { Strategy } from '@/types/sourcing'

export const STRATEGY_PAGE_SIZE = 50
export function strategyOffset(page: number): number {
	if (!Number.isInteger(page) || page < 1 || page > 20001) throw new Error('策略页码超出范围。')
	return (page - 1) * STRATEGY_PAGE_SIZE
}
export function strategyPageOptions(
	rows: Strategy[],
	selected: Strategy | null,
	activeOnly: boolean
): Strategy[] {
	const visible = rows.filter(item => !activeOnly || item.status === 'active')
	return selected && !visible.some(item => item.id === selected.id)
		? [selected, ...visible]
		: visible
}

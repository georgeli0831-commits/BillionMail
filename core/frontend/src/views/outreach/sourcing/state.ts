import type { CompanyInput, SourcingFilters, StrategyConfig } from '@/types/sourcing'

export const defaultFilters = (): SourcingFilters => ({
	schema_version: 2,
	include_all: [],
	include_any: [],
	exclude: [],
	countries: [],
	states: [],
	company_types: [],
	company_type_labels: [],
	industries: [],
	size_bands: [],
	purchase: { from: '', to: '', products: [], hs_codes: [], min_shipments: 0 },
	website: 'any',
	public_email: 'any',
	min_evidence_completeness: 0,
})
export const defaultConfig = (): StrategyConfig => ({
	group_id: 0,
	products: [],
	buyer_roles: [],
	exclusions: [],
	allowed_sources: ['customs', 'manual'],
	required_fields: ['name', 'email'],
	max_companies: 100,
	max_queries: 10,
	max_pages: 10,
	max_model_calls: 0,
	max_tokens: 0,
	review_mode: 'owner',
	filters: defaultFilters(),
})
export const defaultCompany = (): CompanyInput => ({
	name: '',
	domain: '',
	country: '',
	state: '',
	entity_role: 'unknown',
	company_type: 'unknown',
	company_type_label: '',
	industry: '',
	size_band: '',
	products: [],
	hs_codes: [],
	shipment_date: '',
	shipment_count: 0,
	notes: '',
})
export const roleOptions = [
	{ label: '采购企业', value: 'buyer' },
	{ label: '货代', value: 'forwarder' },
	{ label: '报关行 / 经纪', value: 'broker' },
	{ label: '身份待核实', value: 'unknown' },
]
export const companyTypeOptions = [
	{ label: '进口商', value: 'importer' },
	{ label: '分销 / 批发', value: 'distributor_wholesale' },
	{ label: '餐饮供应商', value: 'foodservice_supplier' },
	{ label: '烘焙店', value: 'bakery' },
	{ label: '咖啡店', value: 'cafe' },
	{ label: '餐饮集团', value: 'restaurant_group' },
	{ label: '乳品 / 甜品', value: 'dairy_dessert' },
	{ label: '其他食品企业', value: 'other_food' },
	{ label: '待核实', value: 'unknown' },
]
export const statusLabel: Record<string, string> = {
	candidate: '候选',
	review: '待审核',
	approved: '已入库',
	excluded: '已排除',
	active: '启用',
	archived: '已归档',
}
export const verificationLabel: Record<string, string> = {
	none: '未验证',
	valid: '已验证有效',
	accept_all: '全部接收（未证实）',
	unknown: '未知',
	invalid: '无效',
}
export function lines(value: string): string[] {
	return value
		.split(/[\n,，]/)
		.map(item => item.trim())
		.filter(Boolean)
}
export interface Intent {
	payload: string
	key: string
}
export function writeIntent(previous: Intent | null, value: unknown): Intent {
	const payload = JSON.stringify(value)
	return previous?.payload === payload ? previous : { payload, key: crypto.randomUUID() }
}
export function safeSource(value: string): string | undefined {
	try {
		const u = new URL(value)
		return u.protocol === 'https:' && !u.username && !u.password ? u.href : undefined
	} catch {
		return undefined
	}
}
export const timeText = (seconds: number) =>
	seconds > 0
		? new Date(seconds * 1000).toLocaleString('zh-CN', { timeZone: 'UTC' }) + ' UTC'
		: '未提供'

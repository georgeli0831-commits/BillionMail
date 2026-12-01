import type { SourcingFilters, Strategy } from '@/types/sourcing'
import type { SearchStartInput } from '@/types/sourcing-search'

export const MAX_RESULTS_PER_PAGE = 50
export function copyFilters(value: SourcingFilters): SourcingFilters {
	return {
		schema_version: value.schema_version,
		include_all: value.include_all.map(item => ({ ...item })),
		include_any: value.include_any.map(item => ({ ...item })),
		exclude: value.exclude.map(item => ({ ...item })),
		countries: [...value.countries],
		states: [...value.states],
		company_types: [...value.company_types],
		...(value.schema_version === 2
			? { company_type_labels: [...(value.company_type_labels || [])] }
			: {}),
		industries: [...value.industries],
		size_bands: [...value.size_bands],
		purchase: {
			...value.purchase,
			products: [...value.purchase.products],
			hs_codes: [...value.purchase.hs_codes],
		},
		website: value.website,
		public_email: value.public_email,
		min_evidence_completeness: value.min_evidence_completeness,
	}
}
export function searchSnapshot(
	strategy: Strategy,
	filters: SourcingFilters,
	limit: number
): SearchStartInput {
	if (
		!Number.isInteger(limit) ||
		limit < 1 ||
		limit > MAX_RESULTS_PER_PAGE ||
		strategy.id < 1 ||
		strategy.version < 1
	)
		throw new Error('请选择有效策略和每页 1 至 50 条结果。')
	return {
		strategy_id: strategy.id,
		strategy_version: strategy.version,
		filters: copyFilters(filters),
		limit,
	}
}
// Responses from a stopped wait or an older request never replace a newer run.
export class RequestGate {
	private sequence = 0
	begin(): number {
		return ++this.sequence
	}
	current(ticket: number): boolean {
		return ticket === this.sequence
	}
	stop(): void {
		this.sequence++
	}
}
const labels: Record<string, string> = {
	query: '公网查询语句',
	'provider.country_hint': '搜索结果地区提示（不是公司国家核验）',
	'provider.search_lang': '搜索语言',
	'provider.ui_lang': '搜索界面语言',
	search_lang: '搜索语言',
	ui_lang: '结果界面语言',
	countries: '国家 / 地区',
	states: '州 / 省',
	company_types: '客户类型',
	company_type_labels: '自定义企业类型',
	industries: '行业',
	size_bands: '企业规模',
	'policy.status': '排除状态',
	'policy.identity': '买方身份',
	'policy.suppression': '禁止联系',
	'policy.explicit_misuse': '不适合本项目的业务事实',
	policy: '联系与身份规则',
	entity_role: '企业身份',
	country: '国家 / 地区',
	state: '州 / 省',
	company_type: '客户类型',
	company_type_label: '自定义企业类型',
	industry: '行业',
	size_band: '企业规模',
	website: '网站',
	public_email: '公开企业邮箱',
	'purchase.from': '采购开始日期',
	'purchase.to': '采购结束日期',
	'purchase.products': '相关采购产品',
	'purchase.hs_codes': '已记录 HS 编码（字面比较）',
	'purchase.min_shipments': '最少出货次数',
	min_evidence_completeness: '最低证据完整度',
	'purchase.min_shipments_in_window': '指定日期区间内的最少出货次数',
	name: '公司名称',
	domain: '企业域名',
	products: '产品',
	hs_codes: 'HS 编码',
	shipment_date: '出货日期',
	shipment_count: '出货次数',
	notes: '备注',
	include_all: '必须全部包含',
	include_any: '至少包含一项',
	exclude: '排除关键词',
}
export function fieldLabel(field: string): string {
	const keyword = /^(include_all|include_any|exclude)\[(\d+)\]$/.exec(field)
	if (keyword) return `${labels[keyword[1]]} · 第 ${Number(keyword[2]) + 1} 项`
	if (field.startsWith('evidence.')) return `证据字段 · ${labels[field.slice(9)] || field.slice(9)}`
	return labels[field] || field || '未指定字段'
}
export const conditionLabels: Record<string, string> = {
	matched: '已匹配',
	failed: '未匹配',
	unknown: '待核实',
	unsupported: '此来源不支持，未筛选',
}
export const evidenceLabels: Record<string, string> = {
	recorded: '有系统快照记录，未独立核验',
	cited: '有记录来源，尚未独立核验',
	uncited: '缺少字段证据',
	unknown: '来源未知',
}

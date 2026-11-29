import type { AIStartInput, AIMode, AIModelChoice, AITargetChannel } from '@/types/sourcing-ai'
import type { Strategy, SourcingFilters } from '@/types/sourcing'

export const MAX_COMPANIES = 50
export const COMPANY_PAGE_SIZE = 20
export const terminalStatuses = new Set([
	'success',
	'partial',
	'failed',
	'cancelled',
	'interrupted',
])
export const aiStatusLabel: Record<string, string> = {
	queued: '排队中',
	running: '进行中',
	success: '已完成',
	partial: '部分完成',
	failed: '失败',
	cancelling: '正在取消',
	cancelled: '已取消',
	interrupted: '执行中断',
	excluded: '已排除',
	unchanged: '来源未变化',
	skipped: '已跳过',
	filtered_out: '条件不匹配，已停止研究',
	rules_only: '本地规则已评估',
	already_complete: '资料已齐全，未重复研究',
	unknown: '待核实',
}
export const findingLabel: Record<string, string> = {
	phone: '公开国际电话（不等于 WhatsApp 账号）',
	whatsapp_url: '公开 WhatsApp 链接（未平台核验 / 许可未知）',
	company_type: '客户类型',
	entity_role: '企业身份',
	industry: '行业',
	products: '产品',
	email: '公开企业邮箱',
	food_fit_reason: '食品业务匹配依据',
	purchase_signal_reason: '采购信号依据',
	web_excerpt: '网页引文',
	shipment_count: '出货次数',
	evidence: '来源证据',
	entity_role_inference: '企业身份推断',
}
export function copyFilters(filters: SourcingFilters): SourcingFilters {
	return JSON.parse(JSON.stringify(filters)) as SourcingFilters
}
export function sourceURLs(ids: number[], source: Record<number, string>) {
	return ids.flatMap(company_id => {
		const urls = (source[company_id] || '')
			.split('\n')
			.map(s => s.trim())
			.filter(Boolean)
		if (urls.length > 3 || new Set(urls).size !== urls.length) throw new Error('urls')
		for (const raw of urls) {
			const url = new URL(raw)
			if (
				raw.length > 2048 ||
				url.protocol !== 'https:' ||
				url.username ||
				url.password ||
				url.hash ||
				(url.port && url.port !== '443') ||
				/[\\\s]/.test(raw)
			)
				throw new Error('urls')
		}
		return urls.length ? [{ company_id, urls }] : []
	})
}
export function assessmentSnapshot(
	strategy: Strategy,
	filters: SourcingFilters,
	ids: number[],
	mode: AIMode,
	model: AIModelChoice | null,
	urls: Record<number, string>,
	targetChannel: AITargetChannel = 'email'
): AIStartInput {
	if (targetChannel !== 'email' && targetChannel !== 'whatsapp') throw new Error('target-channel')
	if (
		!ids.length ||
		ids.length > Math.min(MAX_COMPANIES, strategy.config.max_companies) ||
		new Set(ids).size !== ids.length ||
		ids.some(id => !Number.isSafeInteger(id) || id < 1)
	)
		throw new Error('companies')
	if (
		mode === 'research' &&
		(!model?.configured || !strategy.config.allowed_sources.includes('web'))
	)
		throw new Error('model')
	return {
		...(targetChannel === 'whatsapp' ? { target_channel: 'whatsapp' as const } : {}),
		strategy_id: strategy.id,
		strategy_version: strategy.version,
		company_ids: [...ids],
		filters: copyFilters(filters),
		mode,
		supplier_name: mode === 'research' ? model!.supplier_name : '',
		model_id: mode === 'research' ? model!.model_id : '',
		urls: mode === 'research' ? sourceURLs(ids, urls) : [],
	}
}

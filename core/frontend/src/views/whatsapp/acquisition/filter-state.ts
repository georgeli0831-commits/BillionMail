import type { Strategy, SourcingFilters } from '@/types/sourcing'
import type { AcquisitionInput, ChannelFilters } from '@/types/whatsapp-acquisition'
import { copyFilters, MAX_RESULTS_PER_PAGE } from '../../ai-center/research/state.ts'
import { fieldLabel } from '../../ai-center/research/state.ts'

export const defaultChannelFilters = (): ChannelFilters => ({
	availability: 'any',
	provenance: 'any',
	identity: 'any',
	followup: 'any',
})
export const channelOptions: Record<keyof ChannelFilters, { value: string; label: string }[]> = {
	availability: [
		{ value: 'any', label: '不限联系方式' },
		{ value: 'whatsapp_link', label: '有引用的 WhatsApp 链接（公开性未核实）' },
		{ value: 'phone_only', label: '仅普通国际电话（非 WhatsApp 账号）' },
		{ value: 'missing', label: '缺少可用联系方式' },
	],
	provenance: [
		{ value: 'any', label: '不限来源记录' },
		{ value: 'sourced', label: '有联系方式来源' },
		{ value: 'missing', label: '联系方式来源缺失' },
	],
	identity: [
		{ value: 'any', label: '不限人工身份' },
		{ value: 'linked', label: '已关联 WhatsApp 人工身份' },
		{ value: 'unlinked', label: '尚未关联人工身份' },
	],
	followup: [
		{ value: 'any', label: '不限跟进状态' },
		{ value: 'open', label: '有未完成待办' },
		{ value: 'overdue', label: '有逾期待办' },
		{ value: 'none', label: '没有未完成待办' },
	],
}
export const channelFieldLabels: Record<keyof ChannelFilters, string> = {
	availability: '联系方式',
	provenance: '联系方式来源',
	identity: '人工身份关联',
	followup: '跟进待办',
}
export function copyChannelFilters(value: ChannelFilters): ChannelFilters {
	for (const field of Object.keys(channelOptions) as (keyof ChannelFilters)[]) {
		if (!channelOptions[field].some(option => option.value === value[field]))
			throw new Error('channel-filter')
	}
	return {
		availability: value.availability,
		provenance: value.provenance,
		identity: value.identity,
		followup: value.followup,
	}
}
export function acquisitionSnapshot(
	strategy: Strategy,
	filters: SourcingFilters,
	channel: ChannelFilters,
	limit: number
): { input: AcquisitionInput; limit: number } {
	if (
		!Number.isSafeInteger(strategy.id) ||
		strategy.id < 1 ||
		!Number.isSafeInteger(strategy.version) ||
		strategy.version < 1 ||
		strategy.status !== 'active' ||
		!Number.isInteger(limit) ||
		limit < 1 ||
		limit > MAX_RESULTS_PER_PAGE
	)
		throw new Error('snapshot')
	return {
		input: {
			strategy_id: strategy.id,
			strategy_version: strategy.version,
			filters: copyFilters(filters),
			channel_filters: copyChannelFilters(channel),
		},
		limit,
	}
}
export function officialWhatsAppURL(value: string): string | undefined {
	try {
		const url = new URL(value)
		if (
			url.protocol !== 'https:' ||
			url.username ||
			url.password ||
			url.port ||
			url.hash ||
			url.search
		)
			return
		if (url.hostname === 'wa.me' && /^\/[1-9]\d{6,14}$/.test(url.pathname)) return url.href
	} catch {
		/* An invalid link stays visible as a source value, never clickable. */
	}
	return undefined
}
export function sourceReferenceURL(value: string): string | undefined {
	try {
		const url = new URL(value)
		if (url.protocol !== 'https:' || url.username || url.password || url.hash || url.port) return
		if (
			url.hostname === 'wa.me' ||
			url.hostname.endsWith('.wa.me') ||
			url.hostname === 'whatsapp.com' ||
			url.hostname.endsWith('.whatsapp.com')
		)
			return
		return url.href
	} catch {
		return undefined
	}
}
export function acquisitionFieldLabel(value: string): string {
	const field = value.replace(/^channel(?:_filters)?\./, '')
	return channelFieldLabels[field as keyof ChannelFilters] || fieldLabel(value)
}

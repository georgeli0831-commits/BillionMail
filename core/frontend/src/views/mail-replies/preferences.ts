import type { InboxStatus } from './inbox'

export const modeLabels = {
	manual: '人工审核',
	preset: '预设原文自动回复',
	ai: '自有服务器 AI 自动回复',
} as const

export type ReplyMode = keyof typeof modeLabels
export interface Preferences {
	version: number
	mode: ReplyMode
	presets: { name: string; body: string }[]
	selected: number
	instruction: string
}

export function copyPreferences(p: Preferences): Preferences {
	return {
		version: p.version,
		mode: p.mode,
		presets: p.presets.map(row => ({
			name: row.name.trim(),
			body: row.body.replace(/\r\n/g, '\n').trim(),
		})),
		selected: p.selected,
		instruction: p.instruction.replace(/\r\n/g, '\n').trim(),
	}
}

function validText(value: unknown, limit: number, multiline = true): value is string {
	return (
		typeof value === 'string' &&
		Array.from(value).length <= limit &&
		!/[^\p{L}\p{M}\p{N}\p{P}\p{S} ]/u.test(multiline ? value.replace(/\r?\n/g, '') : value)
	)
}
export function settingsError(p: Preferences) {
	if (
		!p ||
		!Number.isSafeInteger(p.version) ||
		p.version < 0 ||
		typeof p.mode !== 'string' ||
		!Object.hasOwn(modeLabels, p.mode)
	)
		return '回复模式或设置版本无效。'
	if (!Array.isArray(p.presets) || p.presets.length > 10) return '最多保存 10 条预设。'
	if (
		!Number.isSafeInteger(p.selected) ||
		p.selected < 0 ||
		p.selected >= Math.max(1, p.presets.length)
	)
		return '请选择有效的预设。'
	if (!validText(p.instruction, 1000)) return 'AI 要求限 1,000 字，请检查长度和特殊字符。'
	const names = new Set<string>()
	for (const [index, row] of p.presets.entries()) {
		if (!row || !validText(row.name, 30, false) || !row.name.trim())
			return '第 ' + (index + 1) + ' 条预设需要 1–30 字的名称。'
		const name = row.name.trim().toLowerCase()
		if (names.has(name)) return '请给每条预设使用不同的名称。'
		names.add(name)
		if (!validText(row.body, 2000) || !row.body.trim())
			return '第 ' + (index + 1) + ' 条预设需要 1–2,000 字的正文。'
	}
	if (p.mode === 'preset' && !p.presets.length) return '请先添加一条预设并选择用于自动回复的原文。'
	return ''
}

export function availability(mode: ReplyMode, status?: InboxStatus) {
	if (mode === 'manual') return ''
	if (mode === 'ai' && !status?.ai_enabled) return 'AI 回复未启用'
	if (!status) return '暂时无法确认自动同步状态。'
	if (!status.auto_sync) return '自动回复需要先开启自动同步。'
	return ''
}
export function readPreferences(value: Preferences): Preferences {
	if (settingsError(value)) throw new Error('Invalid reply preferences')
	return copyPreferences(value)
}

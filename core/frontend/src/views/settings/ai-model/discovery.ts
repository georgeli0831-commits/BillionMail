import type { Model, ModelDiscovery } from './dto'

const sources = ['account', 'official_preset', 'saved'] as const
const object = (value: unknown): value is Record<string, unknown> =>
	typeof value === 'object' && value !== null && !Array.isArray(value)
const source = (value: unknown): value is ModelDiscovery['source'] =>
	typeof value === 'string' && (sources as readonly string[]).includes(value)

export function decodeDiscovery(value: unknown, supplierName: string): ModelDiscovery {
	if (
		!object(value) ||
		!source(value.source) ||
		!Array.isArray(value.models) ||
		value.models.length > 1000 ||
		!Number.isSafeInteger(value.checked_at) ||
		(value.checked_at as number) < 0 ||
		(value.warning !== undefined &&
			(typeof value.warning !== 'string' || value.warning.length > 4000))
	)
		throw new Error('Invalid model discovery')
	const ids = new Set<string>()
	const models: Model[] = value.models.map(item => {
		if (
			!object(item) ||
			item.supplierName !== supplierName ||
			typeof item.modelId !== 'string' ||
			!item.modelId ||
			item.modelId.length > 200 ||
			/[\r\n]/.test(item.modelId) ||
			item.modelId.includes('\0') ||
			ids.has(item.modelId) ||
			typeof item.title !== 'string' ||
			typeof item.status !== 'boolean' ||
			!Number.isSafeInteger(item.max_tokens) ||
			(item.max_tokens as number) < 1 ||
			!Array.isArray(item.capability) ||
			!item.capability.every(capability => typeof capability === 'string') ||
			!source(item.source)
		)
			throw new Error('Invalid discovered model')
		ids.add(item.modelId)
		return {
			modelId: item.modelId,
			supplierName,
			title: item.title,
			status: item.status,
			max_tokens: item.max_tokens as number,
			capability: item.capability as string[],
			source: item.source,
		}
	})
	return {
		models,
		source: value.source,
		checked_at: value.checked_at as number,
		...(typeof value.warning === 'string' ? { warning: value.warning } : {}),
	}
}

export const modelSourceLabel = (model: Model) =>
	model.source === 'account'
		? '账户模型'
		: model.source === 'official_preset'
			? '官方预设 · 未验证'
			: '已保存模型'

export const preferredModelId = (models: Model[]) =>
	models.find(model => model.status && model.source === 'account')?.modelId ||
	models.find(model => model.status && model.source !== 'official_preset')?.modelId ||
	models.find(model => model.status)?.modelId ||
	null

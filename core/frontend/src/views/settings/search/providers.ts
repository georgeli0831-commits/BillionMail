import type { SearchProvider } from '@/types/local-search'
export const searchProviders: { value: SearchProvider; label: string }[] = [
	{ value: 'brave', label: 'Brave Search' },
	{ value: 'serper', label: 'Serper · Google SERP' },
	{ value: 'tavily', label: 'Tavily' },
	{ value: 'exa', label: 'Exa' },
	{ value: 'hunter', label: 'Hunter · 域名邮箱线索' },
]
export const providerLabel = (provider: SearchProvider) =>
	searchProviders.find(item => item.value === provider)?.label || provider

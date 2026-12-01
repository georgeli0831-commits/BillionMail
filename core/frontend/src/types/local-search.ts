export type SearchProvider = 'brave' | 'serper' | 'tavily' | 'exa' | 'hunter'
export type ContactChannel = 'any' | 'email' | 'whatsapp'
export interface LocalSearchConfig {
	provider: SearchProvider
	enabled: boolean
	hasApiKey: boolean
	storageRightsConfirmed: boolean
	status: string
}
export interface SearchContact {
	channel: 'email' | 'whatsapp'
	value: string
	status: 'provider_reported' | 'unverified_search_result'
	provider_status?: string
	sources: string[]
}
export interface SearchPreviewRow {
	url: string
	title: string
	description: string
	contacts?: SearchContact[]
}
export interface LocalSearchPreview {
	batch_id?: number
	batch_name?: string
	provider: SearchProvider
	provider_status: 'completed'
	results: SearchPreviewRow[]
	requests_used: number
	ephemeral: true
	excluded_results: number
	unsupported_filters: string[]
	contact_channel: ContactChannel
}

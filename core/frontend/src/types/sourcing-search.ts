import type { SourcingFilters } from './sourcing'

export interface SearchStartInput {
	strategy_id: number
	strategy_version: number
	filters: SourcingFilters
	limit: number
}
export interface SearchCounts {
	scanned: number
	matched: number
	unknown: number
	failed: number
	excluded: number
	omitted: number
}
export interface SearchBudget {
	search_queries: number
	web_pages: number
	model_calls: number
	tokens: number
	local_rows: number
}
export interface SearchRun {
	id: string
	version: number
	strategy_id: number
	strategy_version: number
	strategy_name: string
	filters: SourcingFilters
	filters_overridden: boolean
	source: string
	status: string
	applied: string[]
	unsupported: string[]
	counts: SearchCounts
	scan_cap: number
	limit: number
	pages_used: number
	result_pages: number
	budget_used: SearchBudget
	source_truncated: boolean
	truncation_reason: string
	created_at: number
	updated_at: number
}
export interface SearchCitation {
	id: number
	source_url: string
	import_batch_id: number
	import_row: number
	retrieved_at: number
	contact_id: number
	recorded_at: number
}
export interface SearchCondition {
	field: string
	term: string
	status: string
	actual: string
	reason: string
	evidence_status: string
	evidence: SearchCitation[]
	source_field: string
}
export interface SearchHit {
	company_id: number
	company_version: number
	name: string
	domain: string
	country: string
	state: string
	entity_role: string
	company_type: string
	company_type_label?: string
	company_status: string
	domain_suppressed: boolean
	contact_suppressed: boolean
	classification: string
	conditions: SearchCondition[]
	corpus_truncated: boolean
	evidence_completeness: number
}
export interface SearchPage {
	run: SearchRun
	hits: SearchHit[]
	unknowns: SearchHit[]
	next_cursor: string
	total: number
}
export interface SearchProviderStatus {
	provider: 'brave'
	enabled: boolean
	configured: boolean
	storage_rights_confirmed: boolean
	status: 'not_configured' | 'storage_rights_required' | 'ready'
}
export interface DiscoveryInput {
	strategy_id: number
	strategy_version: number
	filters: SourcingFilters
	query: string
	count: number
	offset: number
	search_lang: string
	ui_lang: string
}
export interface DiscoveryRun {
	id: string
	version: number
	provider: string
	status: string
	input: DiscoveryInput
	provider_query: { query: string; country: string; count: number; offset: number }
	filters_overridden: boolean
	applied: string[]
	unsupported: string[]
	results: { url: string; title: string; description: string }[]
	requests_reserved: number
	requests_used: number
	max_queries: number
	charge_uncertain: boolean
	more_results_available: boolean
	next_offset: number | null
	skipped_results: number
	query_altered: boolean
	error_code: string
	created_at: number
	updated_at: number
}

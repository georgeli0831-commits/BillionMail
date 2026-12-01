export interface Keyword {
	term: string
	match: 'exact' | 'fuzzy'
}
export interface SourcingFilters {
	schema_version: 1 | 2
	include_all: Keyword[]
	include_any: Keyword[]
	exclude: Keyword[]
	countries: string[]
	states: string[]
	company_types: string[]
	company_type_labels?: string[]
	industries: string[]
	size_bands: string[]
	purchase: {
		from: string
		to: string
		products: string[]
		hs_codes: string[]
		min_shipments: number
	}
	website: 'any' | 'required' | 'missing'
	public_email: 'any' | 'required' | 'missing'
	min_evidence_completeness: number
}
export interface StrategyConfig {
	group_id: number
	products: string[]
	buyer_roles: string[]
	exclusions: string[]
	allowed_sources: string[]
	required_fields: string[]
	max_companies: number
	max_queries: number
	max_pages: number
	max_model_calls: number
	max_tokens: number
	review_mode: 'owner'
	filters: SourcingFilters
}
export interface Strategy {
	id: number
	version: number
	name: string
	status: 'active' | 'archived'
	config: StrategyConfig
	created_at: number
	updated_at: number
}
export interface CompanyInput {
	name: string
	domain: string
	country: string
	state: string
	entity_role: 'buyer' | 'forwarder' | 'broker' | 'unknown'
	company_type: string
	company_type_label?: string
	industry: string
	size_band: string
	products: string[]
	hs_codes: string[]
	shipment_date: string
	shipment_count: number
	notes: string
}
export interface Company extends CompanyInput {
	id: number
	version: number
	strategy_id: number
	strategy_version: number
	status: 'candidate' | 'review' | 'approved' | 'excluded'
	exclusion_reason: string
	prospect_id: number
	created_at: number
	updated_at: number
	domain_suppressed?: boolean
}
export interface EvidenceInput {
	field: string
	value: string
	kind: 'customs_shipment' | 'web_page' | 'listing' | 'open_data_row' | 'owner_note'
	source_url: string
	import_batch_id: number
	import_row: number
	retrieved_at: number
	excerpt: string
	label: 'fact' | 'inference' | 'unknown'
	basis_evidence_ids: number[]
}
export interface Evidence extends EvidenceInput {
	import_sources?: {
		batch_id: number
		row: number
		source_name: string
		source_kind: string
		retrieved_at: number
	}[]
	import_reference_invalid?: boolean
	id: number
	company_id: number
	created_at: number
}
export interface ContactInput {
	name: string
	role: string
	email: string
	email_source_url: string
	email_source_kind: 'company_site' | 'official_listing' | 'owner_entered' | 'vendor'
	verification_status: 'none' | 'valid' | 'accept_all' | 'unknown' | 'invalid'
	checker: string
	checked_at: number
}
export interface Contact extends ContactInput {
	id: number
	company_id: number
	suppressed?: boolean
	/** Archived as a duplicate by the customer audit; hidden from lists. */
	audit_archived?: boolean
}
export interface MergeSuggestion {
	id: number
	company_id: number
	other_id: number
	reason: string
	status: string
}
export interface CompanyDetail {
	company: Company
	evidence: Evidence[]
	contacts: Contact[]
	merge_suggestions: MergeSuggestion[]
	merge_suggestions_total: number
	merge_suggestions_truncated: boolean
	import_batches: ImportBatch[]
}
export interface ImportBatch {
	batch_name: string
	id: number
	strategy_id: number
	strategy_version: number
	source: 'browser_file' | 'mcp_rows'
	source_kind: string
	source_name: string
	terms_note: string
	file_name: string
	client_declared_sha256: string
	canonical_payload_sha256: string
	column_mapping: Partial<Record<ImportMappingField, number>>
	columns: string[]
	row_count: number
	retrieved_at: number
	created_at: number
	updated_at: number
}
export interface Page<T> {
	list: T[]
	total: number
}
export type ImportMappingField =
	| 'name'
	| 'domain'
	| 'country'
	| 'state'
	| 'entity_role'
	| 'company_type'
	| 'company_type_label'
	| 'industry'
	| 'size_band'
	| 'products'
	| 'hs_codes'
	| 'shipment_date'
	| 'shipment_count'
	| 'notes'
	| 'email'
	| 'email_source_url'
	| 'contact_name'
	| 'phone'
	| 'phone_source_url'
	| 'whatsapp_url'
	| 'whatsapp_source_url'
export interface ImportInput {
	strategy_id: number
	strategy_version: number
	source_kind: 'customs' | 'open_data' | 'trade_show' | 'directory' | 'vendor' | 'manual'
	source_name: string
	terms_note: string
	terms_confirmed: boolean
	file_name: string
	client_declared_sha256: string
	columns: string[]
	mapping: Partial<Record<ImportMappingField, number>>
	rows: string[][]
	retrieved_at: number
}
export interface ImportPreview {
	actions: { row: number; company_id?: number; disposition: string; reason: string }[]
	new_count: number
	reused_count: number
	review_count: number
	conflict_count: number
	count: number
	samples: { row: number; company: CompanyInput; email: string }[]
	errors: { row: number; code: string }[]
	duplicate_suggestions: { row: number; other_row?: number; company_id?: number; reason: string }[]
	suppressed_rows: number[]
	canonical_payload_sha256: string
	client_declared_sha256: string
	errors_total: number
	errors_truncated: boolean
	duplicate_suggestions_truncated: boolean
}
export interface ImportResult {
	batch_name: string
	new_count: number
	reused_count: number
	review_count: number
	conflict_count: number
	batch_id: number
	count: number
	company_ids: number[]
	source: string
	client_declared_sha256: string
	canonical_payload_sha256: string
}

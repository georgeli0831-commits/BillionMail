import type { SourcingFilters } from './sourcing'
import type { SearchCondition } from './sourcing-search'
import type { AIOutputErrorReason, AIOutputWarning } from './ai-output-diagnostics'

export type AIMode = 'research' | 'screen'
export type AITargetChannel = 'email' | 'whatsapp'
export interface AIPreselection {
	company_id: number
	company_version: number
	strategy_id: number
	strategy_version: number
}
export interface AIStartInput {
	strategy_id: number
	strategy_version: number
	company_ids: number[]
	filters: SourcingFilters
	mode: AIMode
	supplier_name: string
	model_id: string
	urls: { company_id: number; urls: string[] }[]
	target_channel?: AITargetChannel
}
export interface AIModelChoice {
	supplier_name: string
	model_id: string
	title: string
	configured: boolean
}
export interface AIStatus {
	enabled: boolean
	research_enabled: boolean
	configured: boolean
	status: string
	models: AIModelChoice[]
	token_budget_note: string
}
export interface AIBudget {
	max_pages: number
	max_http_requests: number
	max_model_calls: number
	max_tokens: number
	pages: number
	http_requests: number
	model_calls: number
	reserved_tokens: number
	reported_input_tokens: number
	reported_output_tokens: number
	reported_total_tokens: number
	usage_uncertain: boolean
}
export interface AIRun {
	target_channel?: AITargetChannel
	id: string
	version: number
	strategy_id: number
	strategy_version: number
	filters: SourcingFilters
	mode: AIMode
	execution_mode: string
	supplier_name: string
	model_id: string
	status: string
	completed: number
	total: number
	error_code: string
	output_error_reason?: AIOutputErrorReason
	budget: AIBudget
	created_at: number
	updated_at: number
}
export interface AISubScore {
	value: number | null
	reason: string
	evidence_ids: number[]
	unknowns: string[]
}
export interface AIScreening {
	excluded: boolean
	exclusion_reason: string
	food_fit: AISubScore
	purchase_signal: AISubScore
	evidence_confidence: AISubScore
}
export interface AIFinding {
	field: string
	value: string
	label: string
	quote: string
	source_url: string
	retrieved_at: number
	evidence_id: number
	basis_evidence_ids: number[]
}
export interface AIFilterResult {
	classification: 'matched' | 'unknown' | 'failed' | 'excluded'
	conditions: SearchCondition[]
	applied: string[]
	unsupported: string[]
	corpus_truncated: boolean
	evidence_completeness: number
}
export interface AICompanyResult {
	company_id: number
	company_version: number
	result_version: number
	name: string
	status: string
	error_code: string
	output_error_reason?: AIOutputErrorReason
	findings: AIFinding[]
	output_warnings?: AIOutputWarning[]
	screening: AIScreening
	filter_result: AIFilterResult
	details_truncated: boolean
	pages_used: number
	unchanged_pages: number
}
export interface AIResult {
	run: AIRun
	companies: AICompanyResult[]
}

// Okwhip modification, 2026-12-01: AI customer data audit (admin only).
// No endpoint sends mail; clean-up is a reversible logical archive.
import { instance } from '@/api'

export type AuditKind = 'company' | 'prospect' | 'company_contact' | 'contact' | 'whatsapp_identity'

export interface KindSnapshot {
	max_id: number
	total: number
	applicable: boolean
	skipped_reason?: string
	recorded_unknown?: number
}

// D4 conditions on a company's own recorded fields, compared server side
// exactly as the strategy search compares them.
export interface AuditRecordedFilters {
	countries?: string[]
	states?: string[]
	company_types?: string[]
	company_type_labels?: string[]
	industries?: string[]
	size_bands?: string[]
	products?: string[]
	hs_codes?: string[]
}

export interface AuditScope extends AuditRecordedFilters {
	kinds: AuditKind[]
	strategy_id?: number
	import_batch_id?: number
	company_status?: string
	group_id?: number
	created_from?: number
	created_to?: number
}

export interface AuditRun {
	id: number
	version: number
	policy_version: string
	scope: AuditScope
	full: boolean
	snapshot: Record<string, KindSnapshot>
	state: 'scanning' | 'pairing' | 'completed' | 'failed' | 'cancelled'
	total: number
	processed: number
	skipped_archived: number
	/** Frozen rows deleted or moved out of scope before they were read. */
	drifted: number
	/** Single-record data quality findings. */
	quality: number
	duplicates: number
	conflicts: number
	reviews: number
	failures: number
	ai_calls: number
	ai_failures: number
	ai_input_tokens: number
	ai_output_tokens: number
	ai_budget: AuditAIBudget
	created_at: number
	completed_at: number
}

/** Whole-run AI limit; each call is reserved before it is sent. */
export interface AuditAIBudget {
	calls: number
	tokens: number
	used_calls: number
	used_tokens: number
	reserved_calls: number
	reserved_tokens: number
	uncertain_calls: number
	paused: boolean
}

export interface AuditSuggestResult {
	suggested: number
	failed: number
	input_tokens: number
	output_tokens: number
	remaining: number
	paused: boolean
	budget: AuditAIBudget
}

export interface AuditMember {
	id: number
	fingerprint: string
	summary: Record<string, unknown>
}

export interface AuditEvidence {
	member_id: number
	field: string
}

/** Where a company came from: an import batch and how it is linked. */
export interface AuditImportSource {
	batch_id: number
	source_name: string
	source_kind: string
	file_name: string
	rows: number
	first_row: number
	facts: number
	origin: 'evidence_sources' | 'import_members' | 'company_batch'
}

export interface AuditFinding {
	id: number
	run_id: number
	version: number
	kind: AuditKind
	class: 'exact' | 'conflict' | 'review' | 'quality'
	key_type: string
	members: AuditMember[]
	reasons: string[]
	truncated: boolean
	/** Per company member id; only for company findings. */
	sources?: Record<string, AuditImportSource[]>
	status: 'open' | 'archived' | 'linked' | 'dismissed' | 'stale'
	ai_status: 'none' | 'running' | 'suggested' | 'failed'
	ai_suggestion: {
		decision?: string
		confidence?: number
		reasons?: { text: string; evidence: AuditEvidence[] }[]
		error?: string
		model?: string
	}
	action_id: number
}

export interface AuditOverview {
	policy_version: string
	kinds: { kind: AuditKind; total: number; archived: number; available: boolean }[]
	runs: AuditRun[]
	models: { supplier: string; model: string; title: string }[]
	scope_note: string
}

export interface ActionResult {
	action_id: number
	finding_id: number
	decision: string
	state: string
	archived: number[]
	replayed: boolean
	later_changed?: number[]
}

const write = { headers: { 'X-Okwhip-Login': '1' } }

export const getAuditOverview = () => instance.get<AuditOverview, AuditOverview>('/okwhip/customer-audit/overview')

export const createAuditRun = (scope: AuditScope, idempotency_key: string) =>
	instance.post<AuditRun, AuditRun>('/okwhip/customer-audit/runs/create', { ...scope, idempotency_key }, write)

export const stepAuditRun = (run_id: number) => instance.post<AuditRun, AuditRun>('/okwhip/customer-audit/runs/step', { run_id }, write)

export const cancelAuditRun = (run_id: number) => instance.post<AuditRun, AuditRun>('/okwhip/customer-audit/runs/cancel', { run_id }, write)

export const getAuditRun = (run_id: number) => instance.get<AuditRun, AuditRun>('/okwhip/customer-audit/runs/get', { params: { run_id } })

export const listAuditFindings = (params: { run_id: number; class?: string; status?: string; kind?: string; page?: number; size?: number }) =>
	instance.get<{ list: AuditFinding[]; total: number }, { list: AuditFinding[]; total: number }>('/okwhip/customer-audit/findings', { params })

export const decideAuditFinding = (payload: {
	finding_id: number
	finding_version: number
	decision: 'archive' | 'link' | 'dismiss'
	canonical_id?: number
	archive_ids?: number[]
	idempotency_key: string
}) => instance.post<ActionResult, ActionResult>('/okwhip/customer-audit/findings/decide', payload, write)

export const suggestAudit = (payload: { run_id: number; supplier: string; model: string; limit?: number; finding_ids?: number[] }) =>
	instance.post<AuditSuggestResult, AuditSuggestResult>('/okwhip/customer-audit/findings/ai', payload, write)

export const setAuditAIBudget = (run_id: number, calls: number, tokens: number) =>
	instance.post<AuditAIBudget, AuditAIBudget>('/okwhip/customer-audit/runs/ai-budget', { run_id, calls, tokens }, write)

export const autoCleanAudit = (run_id: number, limit = 50) =>
	instance.post<
		{ applied: number; stale: number; refused: number; failed: number; archived: number; remaining: number; done: boolean; errors?: string[] },
		{ applied: number; stale: number; refused: number; failed: number; archived: number; remaining: number; done: boolean; errors?: string[] }
	>('/okwhip/customer-audit/runs/auto-clean', { run_id, limit }, write)

export const undoAuditAction = (action_id: number, idempotency_key: string) =>
	instance.post<ActionResult, ActionResult>('/okwhip/customer-audit/actions/undo', { action_id, idempotency_key }, write)

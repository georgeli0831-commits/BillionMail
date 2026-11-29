import type { SourcingFilters } from './sourcing'
import type { SearchRun, SearchHit } from './sourcing-search'
import type { WhatsAppIdentity } from './whatsapp'

export interface ChannelFilters {
	availability: 'any' | 'whatsapp_link' | 'phone_only' | 'missing'
	provenance: 'any' | 'sourced' | 'missing'
	identity: 'any' | 'linked' | 'unlinked'
	followup: 'any' | 'open' | 'overdue' | 'none'
}
export interface AcquisitionInput {
	strategy_id: number
	strategy_version: number
	filters: SourcingFilters
	channel_filters: ChannelFilters
}
export interface AcquisitionStart {
	input: AcquisitionInput
	limit: number
	idempotency_key: string
}
export interface ChannelProvenance {
	evidence_id: number
	company_id: number
	field: string
	raw_value: string
	source_url: string
	quote: string
	retrieved_at: number
	created_at: number
	import_batch_id: number
	import_row: number
	import_source_kind: string
	import_source_name: string
	import_file_name: string
	import_payload_sha256: string
}
export interface PublicChannelContact {
	kind: 'phone' | 'whatsapp_url'
	canonical: string
	phone_e164: string
	whatsapp_url: string
	source_status: 'source_unverified'
	consent_status: 'consent_unknown'
	platform_verified: false
	provenance: ChannelProvenance[]
}
export interface UnknownChannelContact {
	reason: string
	source_status: 'source_unverified'
	consent_status: 'consent_unknown'
	platform_verified: false
	provenance: ChannelProvenance
}
export interface PublicChannelResult {
	contacts: PublicChannelContact[]
	unknown: UnknownChannelContact[]
	truncated: boolean
}
export interface AcquisitionSelection {
	company_id: number
	company_version: number
	strategy_id: number
	strategy_version: number
	target_channel: 'whatsapp'
}
export interface AcquisitionRun extends SearchRun {
	channel_filters: ChannelFilters
	source: 'whatsapp_import_pool'
}
export interface AcquisitionIdentity {
	id: number
	version: number
	display_name: string
	phone: string
	consent_status: 'unknown' | 'opted_in' | 'opted_out'
	blocked: boolean
}
export interface AcquisitionHit extends SearchHit {
	channel_contacts: PublicChannelResult
	identities: AcquisitionIdentity[]
	identities_total: number
	followup: { open_count: number; overdue_count: number; done_count: number }
}
export interface AcquisitionPage {
	run: AcquisitionRun
	hits: AcquisitionHit[]
	unknowns: AcquisitionHit[]
	next_cursor: string
	total: number
}
export interface ChannelTransferSelection {
	company_id: number
	company_version: number
	company_name: string
	contact: PublicChannelContact
}
export type AssessmentSlot = (props: { entry: AcquisitionSelection }) => unknown
export interface TransferInput {
	company_id: number
	company_version: number
	contact_kind: 'phone' | 'whatsapp_url'
	canonical: string
	account_ref: string
	user_id: string
	display_name: string
	notes: string
}
export interface TransferRequest {
	input: TransferInput
	idempotency_key: string
}
export interface TransferResult {
	identity: WhatsAppIdentity
	related_id: number
	review_status: 'pending_confirmation'
	contact: PublicChannelContact
}

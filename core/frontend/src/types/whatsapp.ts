import type { Page } from './sourcing'
export type ConsentStatus = 'unknown' | 'opted_in' | 'opted_out'
export interface WhatsAppStatus {
	enabled: boolean
	provider: 'cloud_api'
	connection_status: 'not_configured'
	mode: 'manual_workspace'
	can_send: false
	official_window_status: 'unknown'
}
export interface IdentityInput {
	company_id: number
	account_ref: string
	user_id: string
	phone: string
	display_name: string
	notes: string
}
export interface ProfileInput {
	company_id: number
	display_name: string
	notes: string
}
export interface WhatsAppIdentity extends IdentityInput {
	id: number
	version: number
	consent_status: ConsentStatus
	consent_source: string
	consent_at: number
	consent_declared_by: string
	blocked: boolean
	block_reason: string
	draft_allowed: boolean
	draft_block_reason: string
	official_window_status: 'unknown'
	last_official_inbound_at: 0
	official_window_expires_at: 0
	created_at: number
	updated_at: number
}
export interface WhatsAppCompany {
	id: number
	version: number
	name: string
	domain: string
	status: string
	domain_suppressed: boolean
}
export type SelectedCompany = Pick<WhatsAppCompany, 'id' | 'name' | 'domain'>
export interface ConsentInput {
	status: ConsentStatus
	source: string
	at: number
}
export interface NoteInput {
	direction: 'inbound' | 'outbound' | 'note'
	text: string
	occurred_at: number
}
export interface DraftInput {
	id: number
	version: number
	purpose: 'service'
	kind: 'text' | 'image_caption'
	text: string
	caption: string
	image_url: string
	language: string
}
export interface WhatsAppDraft extends DraftInput {
	identity_id: number
	source: string
	status: string
	created_at: number
	updated_at: number
}
export interface TaskInput {
	id: number
	version: number
	title: string
	due_at: number
}
export interface WhatsAppTask extends TaskInput {
	identity_id: number
	status: 'open' | 'done'
	source: string
	created_at: number
	updated_at: number
}
export interface WhatsAppEvent {
	id: number
	identity_id: number
	kind: string
	source: string
	actor: string
	direction: string
	text: string
	related_id: number
	occurred_at: number
	created_at: number
	updated_at: number
}
export interface WhatsAppDetail {
	identity: WhatsAppIdentity
	company: WhatsAppCompany
	timeline: Page<WhatsAppEvent>
	drafts: Page<WhatsAppDraft>
	tasks: Page<WhatsAppTask>
}
export interface WhatsAppMutation {
	identity: WhatsAppIdentity
	related_id: number
}
export interface IdentityListInput {
	company_id: number
	query: string
	consent_status: '' | ConsentStatus
	blocked_only: boolean
	limit: number
	offset: number
}
export type WorkspaceSection = 'timeline' | 'drafts' | 'tasks'
export type WorkspaceCommand =
	| { action: 'create'; identity: IdentityInput }
	| { action: 'profile'; profile: ProfileInput }
	| { action: 'consent'; consent: ConsentInput }
	| { action: 'note'; note: NoteInput }
	| { action: 'draft'; draft: DraftInput }
	| { action: 'task'; task: TaskInput }
	| { action: 'complete'; task_id: number; task_version: number }
	| { action: 'block'; reason: string }
export type BoundWorkspaceCommand = WorkspaceCommand & {
	id: number
	version: number
	idempotency_key: string
}
export type WorkspaceWriter = (command: WorkspaceCommand) => Promise<boolean>

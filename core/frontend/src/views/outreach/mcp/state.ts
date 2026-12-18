import { WHATSAPP_SCOPES } from '../../whatsapp/scopes.ts'
import { ACQUISITION_SCOPES } from '../../whatsapp/acquisition/scopes.ts'
export const LOCAL_SEARCH_SCOPES = [
	'sourcing_search_config_status',
	'sourcing_search_preview',
] as const
export const SEARCH_CLIENT_IDS = ['codex-search', 'claude-search'] as const
export const LOCAL_CLIENT_IDS = ['codex-desktop', 'claude-desktop', ...SEARCH_CLIENT_IDS] as const
export const REMOTE_CLIENT_IDS = ['codex-remote', 'claude-remote'] as const
export const REMOTE_PROFILE = 'production-ssh-readonly' as const
export const DRAFT_REMOTE_PROFILE = 'production-ssh-readonly-with-drafts' as const
export const DRAFT_CLIENT_IDS = ['codex-drafts', 'claude-drafts'] as const
export const DRAFT_SCOPES = ['email_draft_create', 'email_draft_get', 'email_draft_update'] as const
export const DRAFT_VALID_DAYS = 1
// Customer data audit: a separate opt-in read-only contract, one-day tokens.
export const AUDIT_REMOTE_PROFILE = 'production-ssh-readonly-with-customer-audit' as const
export const DRAFT_AUDIT_REMOTE_PROFILE =
	'production-ssh-readonly-with-drafts-and-customer-audit' as const
export const AUDIT_CLIENT_IDS = ['codex-audit', 'claude-audit'] as const
export const AUDIT_READ_SCOPES = [
	'customer_audit_overview',
	'customer_audit_runs_list',
	'customer_audit_run_get',
	'customer_audit_findings_list',
] as const
// Execution (Spec D5): each operation is its own scope and is never preselected.
export const AUDIT_EXEC_SCOPES = [
	'customer_audit_run_create',
	'customer_audit_run_step',
	'customer_audit_run_cancel',
	'customer_audit_ai_suggest',
	'customer_audit_decide',
	'customer_audit_auto_clean',
	'customer_audit_undo',
] as const
export const AUDIT_SCOPES = [...AUDIT_READ_SCOPES, ...AUDIT_EXEC_SCOPES] as const
export const AUDIT_VALID_DAYS = 1
// Controlled acquisition: a separate opt-in profile, one-day tokens, a closed
// list of the native search, Brave preview, AI and WhatsApp acquisition tools.
// No send, transfer, discovery storage, approval or import tool is in it.
export const ACQUIRE_CLIENT_IDS = ['codex-acquire', 'claude-acquire'] as const
export const ACQUIRE_SCOPES = [
	'sourcing_strategies_list',
	'sourcing_strategies_get',
	'sourcing_search_config_status',
	'sourcing_search_preview',
	'sourcing_search_start',
	'sourcing_search_get',
	'sourcing_search_results',
	'sourcing_ai_metadata',
	'sourcing_ai_start',
	'sourcing_ai_get',
	'sourcing_ai_result',
	'sourcing_ai_cancel',
	'whatsapp_acquisition_start',
	'whatsapp_acquisition_get',
	'whatsapp_acquisition_results',
] as const
export const ACQUIRE_VALID_DAYS = 1
// Controlled import and classification: a separate opt-in profile, one-day
// tokens. Parsed-row import (customs or other licensed sources), batch reads
// and classification evidence only; company fields are never overwritten and
// approval, contacts, taxonomy writes and sending stay out.
export const IMPORT_CLIENT_IDS = ['codex-import', 'claude-import'] as const
export const IMPORT_SCOPES = [
	'sourcing_strategies_list',
	'sourcing_strategies_get',
	'sourcing_batches_list',
	'sourcing_batch_companies',
	'sourcing_companies_list',
	'sourcing_companies_get',
	'sourcing_import_preview',
	'sourcing_import_commit',
	'sourcing_evidence_add',
] as const
export const IMPORT_VALID_DAYS = 1
// The server names the opt-in purposes it offers in a fixed order:
// production-ssh-readonly[-with-<part>[-and-<part>]...].
const PROFILE_PARTS = ['drafts', 'customer-audit', 'acquisition', 'import'] as const
export type RemoteProfile = string
export function remoteProfileParts(profile?: string) {
	if (profile === REMOTE_PROFILE)
		return { drafts: false, audit: false, acquisition: false, import: false }
	const prefix = REMOTE_PROFILE + '-with-'
	if (typeof profile !== 'string' || !profile.startsWith(prefix)) return null
	const parts = profile.slice(prefix.length).split('-and-')
	let last = -1
	for (const part of parts) {
		const index = (PROFILE_PARTS as readonly string[]).indexOf(part)
		if (index <= last) return null
		last = index
	}
	return {
		drafts: parts.includes('drafts'),
		audit: parts.includes('customer-audit'),
		acquisition: parts.includes('acquisition'),
		import: parts.includes('import'),
	}
}
export const isRemoteProfile = (profile?: string) => remoteProfileParts(profile) !== null
export const profileHasDrafts = (profile?: string) => !!remoteProfileParts(profile)?.drafts
export const profileHasAudit = (profile?: string) => !!remoteProfileParts(profile)?.audit
export const profileHasAcquisition = (profile?: string) =>
	!!remoteProfileParts(profile)?.acquisition
export const profileHasImport = (profile?: string) => !!remoteProfileParts(profile)?.import
export const importClient = (client: string) =>
	(IMPORT_CLIENT_IDS as readonly string[]).includes(client)
export const acquireClient = (client: string) =>
	(ACQUIRE_CLIENT_IDS as readonly string[]).includes(client)
export const draftClient = (client: string) =>
	(DRAFT_CLIENT_IDS as readonly string[]).includes(client)
export const auditClient = (client: string) =>
	(AUDIT_CLIENT_IDS as readonly string[]).includes(client)
export const REMOTE_AGENT_ADDRESS = 'unix:/run/okwhip-mcp/agent.sock' as const
export const REMOTE_VALID_DAYS = 7
export const MAIL_HEALTH_SCOPE = 'get_mail_health_summary' as const
export const REMOTE_READ_SCOPES = [
	'suppression_check',
	'get_task_overview',
	'get_api_overview_stats',
	'get_task_send_count_summary',
	MAIL_HEALTH_SCOPE,
	'sourcing_strategies_list',
	'sourcing_strategies_get',
	'sourcing_companies_list',
	'sourcing_companies_get',
	'sourcing_search_get',
	'sourcing_search_results',
	'sourcing_search_provider_status',
	'sourcing_search_discovery_get',
	'sourcing_ai_get',
	'sourcing_ai_result',
	'sourcing_ai_metadata',
] as const
export const MCP_CLIENT_IDS = [
	...LOCAL_CLIENT_IDS,
	...REMOTE_CLIENT_IDS,
	...DRAFT_CLIENT_IDS,
	...AUDIT_CLIENT_IDS,
	...ACQUIRE_CLIENT_IDS,
	...IMPORT_CLIENT_IDS,
] as const
export const MCP_SCOPES = [
	'sourcing_batches_list',
	'sourcing_batch_companies',
	'suppression_check',
	'suppression_add',
	'get_task_overview',
	'get_api_overview_stats',
	'get_task_send_count_summary',
	MAIL_HEALTH_SCOPE,
	'sourcing_strategies_list',
	'sourcing_strategies_get',
	'sourcing_strategies_create',
	'sourcing_strategies_update',
	'sourcing_companies_list',
	'sourcing_companies_get',
	'sourcing_companies_create',
	'sourcing_companies_update',
	'sourcing_companies_exclude',
	'sourcing_evidence_add',
	'sourcing_contacts_add',
	'sourcing_import_preview',
	'sourcing_import_commit',
	'sourcing_search_start',
	'sourcing_search_get',
	'sourcing_search_results',
	'sourcing_search_provider_status',
	'sourcing_search_discover',
	'sourcing_search_discovery_get',
	'sourcing_ai_start',
	'sourcing_ai_get',
	'sourcing_ai_result',
	'sourcing_ai_cancel',
	'sourcing_ai_metadata',
	...WHATSAPP_SCOPES,
	...ACQUISITION_SCOPES,
	...LOCAL_SEARCH_SCOPES,
	...DRAFT_SCOPES,
	...AUDIT_SCOPES,
] as const
export type McpScope = (typeof MCP_SCOPES)[number]
export type ClientId = (typeof MCP_CLIENT_IDS)[number]
export const LEGACY_MCP_SCOPES = MCP_SCOPES.filter(
	scope =>
		!(LOCAL_SEARCH_SCOPES as readonly string[]).includes(scope) &&
		!(DRAFT_SCOPES as readonly string[]).includes(scope) &&
		!(AUDIT_SCOPES as readonly string[]).includes(scope)
)
export const searchClient = (client: string) =>
	(SEARCH_CLIENT_IDS as readonly string[]).includes(client)
export const remoteClient = (client: string) =>
	(REMOTE_CLIENT_IDS as readonly string[]).includes(client)
export const clientIdsForProfile = (profile?: string): readonly ClientId[] =>
	isRemoteProfile(profile)
		? [
				...REMOTE_CLIENT_IDS,
				...(profileHasDrafts(profile) ? DRAFT_CLIENT_IDS : []),
				...(profileHasAudit(profile) ? AUDIT_CLIENT_IDS : []),
				...(profileHasAcquisition(profile) ? ACQUIRE_CLIENT_IDS : []),
				...(profileHasImport(profile) ? IMPORT_CLIENT_IDS : []),
			]
		: profile === undefined
			? LOCAL_CLIENT_IDS
			: []
// Audit clients hold only audit scopes, and only audit clients hold them.
// Acquisition clients hold only the closed acquisition list.
const clientAllowsScope = (client: string, scope: McpScope): boolean =>
	acquireClient(client)
		? (ACQUIRE_SCOPES as readonly string[]).includes(scope)
		: importClient(client)
		? (IMPORT_SCOPES as readonly string[]).includes(scope)
		: auditClient(client) || (AUDIT_SCOPES as readonly string[]).includes(scope)
		? auditClient(client) && (AUDIT_SCOPES as readonly string[]).includes(scope)
		: draftClient(client)
		? (DRAFT_SCOPES as readonly string[]).includes(scope)
		: (DRAFT_SCOPES as readonly string[]).includes(scope)
			? false
			: remoteClient(client)
				? (REMOTE_READ_SCOPES as readonly string[]).includes(scope)
				: searchClient(client) === (LOCAL_SEARCH_SCOPES as readonly string[]).includes(scope)
export const scopesForClient = (client: string, available: McpScope[]) =>
	available.filter(scope => clientAllowsScope(client, scope))
export const legacySearchCollision = (row: { client_id: string; scopes: McpScope[] }) =>
	searchClient(row.client_id) && row.scopes.every(scope => LEGACY_MCP_SCOPES.includes(scope))
export interface TokenMetadata {
	id: number
	client_id: string
	account_id: number
	scopes: McpScope[]
	created_at: number
	expires_at: number
	revoked_at: number
	last_used_at: number
}
export interface ClientList {
	clients: TokenMetadata[]
	agent_address: string
	available_scopes: McpScope[]
	profile?: RemoteProfile
}
export interface IssueInput {
	client_id: ClientId
	scopes: McpScope[]
	valid_days: number
	confirm: true
}
const metadataKeys = [
	'id',
	'client_id',
	'account_id',
	'scopes',
	'created_at',
	'expires_at',
	'revoked_at',
	'last_used_at',
]
const object = (value: unknown): value is Record<string, unknown> =>
	typeof value === 'object' && value !== null && !Array.isArray(value)
const integer = (value: unknown, min = 0): value is number =>
	typeof value === 'number' && Number.isSafeInteger(value) && value >= min
const exactKeys = (value: Record<string, unknown>, keys: string[]) =>
	Object.keys(value).length === keys.length && keys.every(key => Object.hasOwn(value, key))
export const validScopes = (value: unknown): value is McpScope[] =>
	Array.isArray(value) &&
	value.length > 0 &&
	value.length <= MCP_SCOPES.length &&
	new Set(value).size === value.length &&
	value.every(scope => MCP_SCOPES.includes(scope))

export function mcpEnabled(data: unknown): boolean {
	return object(data) && data.okwhip_u1_enabled === true && data.okwhip_mcp_enabled === true
}
export function validMetadata(data: unknown): data is TokenMetadata {
	return (
		object(data) &&
		exactKeys(data, metadataKeys) &&
		integer(data.id, 1) &&
		integer(data.account_id, 1) &&
		typeof data.client_id === 'string' &&
		/^[a-z][a-z0-9_-]{0,31}$/.test(data.client_id) &&
		validScopes(data.scopes) &&
		(data.scopes.every(scope => clientAllowsScope(data.client_id as string, scope)) ||
			legacySearchCollision(data as unknown as TokenMetadata)) &&
		integer(data.created_at, 1) &&
		integer(data.expires_at, data.created_at + 1) &&
		(!remoteClient(data.client_id) ||
			data.expires_at - data.created_at <= REMOTE_VALID_DAYS * 86400) &&
		(!draftClient(data.client_id) ||
			data.expires_at - data.created_at <= DRAFT_VALID_DAYS * 86400) &&
		(!auditClient(data.client_id) ||
			data.expires_at - data.created_at <= AUDIT_VALID_DAYS * 86400) &&
		(!acquireClient(data.client_id) ||
			data.expires_at - data.created_at <= ACQUIRE_VALID_DAYS * 86400) &&
		(!importClient(data.client_id) ||
			data.expires_at - data.created_at <= IMPORT_VALID_DAYS * 86400) &&
		integer(data.revoked_at) &&
		integer(data.last_used_at)
	)
}
export function validAgentAddress(value: unknown): value is string {
	if (typeof value !== 'string') return false
	const match = /^127\.0\.0\.1:([1-9][0-9]{3,4})$/.exec(value)
	return !!match && match[0] === value && Number(match[1]) >= 1024 && Number(match[1]) <= 65535
}
export function validClientList(data: unknown): data is ClientList {
	if (!object(data)) return false
	const remote = typeof data.profile === 'string' && isRemoteProfile(data.profile)
	return (
		exactKeys(data, [
			'clients',
			'agent_address',
			'available_scopes',
			...(remote ? ['profile'] : []),
		]) &&
		(remote
			? data.agent_address === REMOTE_AGENT_ADDRESS
			: validAgentAddress(data.agent_address)) &&
		validScopes(data.available_scopes) &&
		(!remote ||
			data.available_scopes.every(
				scope =>
					clientAllowsScope('codex-remote', scope) ||
					(profileHasDrafts(data.profile as string) && clientAllowsScope('codex-drafts', scope)) ||
					(profileHasAudit(data.profile as string) && clientAllowsScope('codex-audit', scope)) ||
					(profileHasAcquisition(data.profile as string) &&
						clientAllowsScope('codex-acquire', scope)) ||
					(profileHasImport(data.profile as string) && clientAllowsScope('codex-import', scope))
			)) &&
		Array.isArray(data.clients) &&
		data.clients.length <= 200 &&
		data.clients.every(validMetadata) &&
		new Set(data.clients.map(row => row.id)).size === data.clients.length
	)
}
export function tokenStatus(row: TokenMetadata, now = Math.floor(Date.now() / 1000)) {
	return row.revoked_at > 0 ? 'revoked' : row.expires_at <= now ? 'expired' : 'valid'
}
// Expired identities still need explicit revocation before replacement.
export const clientNeedsRevocation = (rows: TokenMetadata[], client: string) =>
	rows.some(row => row.client_id === client && row.revoked_at === 0)
export function validIssueInput(input: IssueInput, available: McpScope[], profile?: string) {
	return (
		clientIdsForProfile(profile).includes(input.client_id) &&
		input.confirm === true &&
		integer(input.valid_days, 1) &&
		input.valid_days <= 90 &&
		(!remoteClient(input.client_id) || input.valid_days === REMOTE_VALID_DAYS) &&
		(!draftClient(input.client_id) || input.valid_days === DRAFT_VALID_DAYS) &&
		(!auditClient(input.client_id) || input.valid_days === AUDIT_VALID_DAYS) &&
		(!acquireClient(input.client_id) || input.valid_days === ACQUIRE_VALID_DAYS) &&
		(!importClient(input.client_id) || input.valid_days === IMPORT_VALID_DAYS) &&
		validScopes(input.scopes) &&
		input.scopes.every(scope => clientAllowsScope(input.client_id, scope)) &&
		input.scopes.every(scope => available.includes(scope))
	)
}
export function validRevocation(data: unknown, id: number): boolean {
	return (
		object(data) && exactKeys(data, ['id', 'revoked']) && data.id === id && data.revoked === true
	)
}
export function managementError(error: unknown): 'forbidden' | 'unavailable' {
	if (
		object(error) &&
		(error.code === 403 ||
			error.status === 403 ||
			(object(error.response) && error.response.status === 403))
	)
		return 'forbidden'
	return 'unavailable'
}

// A close/route leave invalidates an outstanding response, including its secret.
// This object is component memory only: never a Pinia/persisted store.
export class OneTimeIssue {
	token = ''
	outcome: 'idle' | 'shown' | 'unrecoverable' = 'idle'
	private revision = 0
	begin() {
		this.clear()
		return this.revision
	}
	clear() {
		this.revision++
		this.token = ''
		this.outcome = 'idle'
	}
	accept(revision: number, data: unknown): boolean {
		if (revision !== this.revision) return false
		if (!object(data) || typeof data.created !== 'boolean') throw new Error('Invalid issuance')
		const { created, token, ...metadata } = data
		if (
			!validMetadata(metadata) ||
			(created && legacySearchCollision(metadata as TokenMetadata)) ||
			(created ? typeof token !== 'string' || !token || token.length > 512 : token !== undefined)
		) {
			throw new Error('Invalid issuance')
		}
		this.token = created ? (token as string) : ''
		this.outcome = created ? 'shown' : 'unrecoverable'
		this.revision++
		return true
	}
}

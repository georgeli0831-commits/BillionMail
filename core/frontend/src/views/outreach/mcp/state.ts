import { WHATSAPP_SCOPES } from '../../whatsapp/scopes.ts'
import { ACQUISITION_SCOPES } from '../../whatsapp/acquisition/scopes.ts'
export const LOCAL_SEARCH_SCOPES = [
	'sourcing_search_config_status',
	'sourcing_search_preview',
] as const
export const SEARCH_CLIENT_IDS = ['codex-search', 'claude-search'] as const
export const MCP_CLIENT_IDS = ['codex-desktop', 'claude-desktop', ...SEARCH_CLIENT_IDS] as const
export const MCP_SCOPES = [
	'suppression_check',
	'suppression_add',
	'get_task_overview',
	'get_api_overview_stats',
	'get_task_send_count_summary',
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
] as const
export type McpScope = (typeof MCP_SCOPES)[number]
export type ClientId = (typeof MCP_CLIENT_IDS)[number]
export const LEGACY_MCP_SCOPES = MCP_SCOPES.filter(
	scope => !(LOCAL_SEARCH_SCOPES as readonly string[]).includes(scope)
)
export const searchClient = (client: string) =>
	(SEARCH_CLIENT_IDS as readonly string[]).includes(client)
const clientAllowsScope = (client: string, scope: McpScope) =>
	searchClient(client) === (LOCAL_SEARCH_SCOPES as readonly string[]).includes(scope)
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
	return (
		object(data) &&
		exactKeys(data, ['clients', 'agent_address', 'available_scopes']) &&
		validAgentAddress(data.agent_address) &&
		validScopes(data.available_scopes) &&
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
export function validIssueInput(input: IssueInput, available: McpScope[]) {
	return (
		(MCP_CLIENT_IDS as readonly string[]).includes(input.client_id) &&
		input.confirm === true &&
		integer(input.valid_days, 1) &&
		input.valid_days <= 90 &&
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

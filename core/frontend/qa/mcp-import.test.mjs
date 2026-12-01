// Okwhip modification, 2026-12-01: controlled import and classification MCP issuance contract.
import test from 'node:test'
import assert from 'node:assert/strict'
import * as state from '../src/views/outreach/mcp/state.ts'

const old = {
	id: 1,
	client_id: 'codex-remote',
	account_id: 7,
	scopes: [...state.REMOTE_READ_SCOPES],
	created_at: 1000,
	expires_at: 1000 + 7 * 86400,
	revoked_at: 0,
	last_used_at: 0,
}
const imp = { ...old, id: 3, client_id: 'codex-import', scopes: [...state.IMPORT_SCOPES], expires_at: 1000 + 86400 }
const importOnly = state.IMPORT_SCOPES.filter(scope => !state.REMOTE_READ_SCOPES.includes(scope))

test('import clients are a separate one-day closed profile', () => {
	const profile = 'production-ssh-readonly-with-acquisition-and-import'
	const parts = state.remoteProfileParts(profile)
	assert.deepEqual([parts.acquisition, parts.import], [true, true])
	assert.equal(state.remoteProfileParts('production-ssh-readonly-with-import-and-acquisition'), null)
	const available = [...state.REMOTE_READ_SCOPES, ...importOnly]
	const list = { profile: 'production-ssh-readonly-with-import', clients: [old, imp], agent_address: state.REMOTE_AGENT_ADDRESS, available_scopes: available }
	assert.equal(state.validClientList(list), true)
	assert.equal(state.validClientList({ ...list, profile: state.REMOTE_PROFILE }), false)
	assert.equal(state.validMetadata({ ...imp, expires_at: imp.expires_at + 1 }), false)
	for (const extra of ['sourcing_companies_update', 'sourcing_companies_approve', 'sourcing_contacts_add', 'sourcing_customs_default', 'suppression_add', 'sourcing_search_preview']) {
		assert.equal(state.validMetadata({ ...imp, scopes: [...imp.scopes, extra] }), false, extra)
	}
	for (const scope of importOnly) assert.equal(state.validMetadata({ ...old, scopes: [...old.scopes, scope] }), false, scope)
	assert.deepEqual([...state.clientIdsForProfile('production-ssh-readonly-with-import')], [...state.REMOTE_CLIENT_IDS, ...state.IMPORT_CLIENT_IDS])
	assert.deepEqual(state.scopesForClient('codex-import', available).sort(), [...state.IMPORT_SCOPES].sort())
	const issue = { client_id: 'claude-import', scopes: [...state.IMPORT_SCOPES], valid_days: 1, confirm: true }
	assert.equal(state.validIssueInput(issue, available, 'production-ssh-readonly-with-import'), true)
	assert.equal(state.validIssueInput({ ...issue, valid_days: 7 }, available, 'production-ssh-readonly-with-import'), false)
})

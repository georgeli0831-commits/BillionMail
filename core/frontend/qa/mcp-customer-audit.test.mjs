// Okwhip modification, 2026-12-01: customer audit MCP issuance contract.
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
const audit = { ...old, id: 2, client_id: 'codex-audit', scopes: [...state.AUDIT_SCOPES], expires_at: 1000 + 86400 }

test('customer audit clients are a separate one-day read-only profile', () => {
	const list = {
		profile: state.AUDIT_REMOTE_PROFILE,
		clients: [old, audit],
		agent_address: state.REMOTE_AGENT_ADDRESS,
		available_scopes: [...state.REMOTE_READ_SCOPES, ...state.AUDIT_SCOPES],
	}
	assert.equal(state.validClientList(list), true)
	assert.equal(state.validClientList({ ...list, profile: state.REMOTE_PROFILE }), false)
	assert.equal(state.validClientList({ ...list, profile: state.DRAFT_AUDIT_REMOTE_PROFILE }), true)
	assert.equal(state.validMetadata({ ...audit, expires_at: audit.expires_at + 1 }), false)
	// Never mixed with the 15 read-only, draft or search scopes, in either direction.
	for (const extra of ['suppression_check', 'email_draft_get', 'sourcing_search_preview']) {
		assert.equal(state.validMetadata({ ...audit, scopes: [...audit.scopes, extra] }), false)
	}
	assert.equal(state.validMetadata({ ...old, scopes: [...old.scopes, 'customer_audit_overview'] }), false)
	assert.equal(state.validMetadata({ ...old, client_id: 'codex-drafts', expires_at: 1000 + 86400, scopes: ['customer_audit_overview'] }), false)
	assert.deepEqual([...state.clientIdsForProfile(state.AUDIT_REMOTE_PROFILE)], [...state.REMOTE_CLIENT_IDS, ...state.AUDIT_CLIENT_IDS])
	assert.deepEqual([...state.clientIdsForProfile(state.REMOTE_PROFILE)], [...state.REMOTE_CLIENT_IDS])
	const available = [...state.REMOTE_READ_SCOPES, ...state.AUDIT_SCOPES]
	assert.deepEqual(state.scopesForClient('codex-audit', available), [...state.AUDIT_SCOPES])
	assert.deepEqual(state.scopesForClient('codex-remote', available), [...state.REMOTE_READ_SCOPES])
	const issue = { client_id: 'codex-audit', scopes: [...state.AUDIT_SCOPES], valid_days: 1, confirm: true }
	assert.equal(state.validIssueInput(issue, available, state.AUDIT_REMOTE_PROFILE), true)
	assert.equal(state.validIssueInput({ ...issue, valid_days: 7 }, available, state.AUDIT_REMOTE_PROFILE), false)
	assert.equal(state.validIssueInput(issue, available, state.DRAFT_REMOTE_PROFILE), false)
})

test('execution scopes are explicit, audit-client only and never preselected', () => {
	assert.equal(state.AUDIT_SCOPES.length, state.AUDIT_READ_SCOPES.length + state.AUDIT_EXEC_SCOPES.length)
	const exec = { ...audit, scopes: ['customer_audit_decide'] }
	assert.equal(state.validMetadata(exec), true)
	assert.equal(state.validMetadata({ ...exec, client_id: 'codex-remote', expires_at: 1000 + 7 * 86400 }), false)
	assert.equal(state.validMetadata({ ...exec, client_id: 'codex-drafts' }), false)
})

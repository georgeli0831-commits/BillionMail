// Okwhip modification, 2026-12-01: controlled acquisition MCP issuance contract.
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
const acquire = {
	...old,
	id: 2,
	client_id: 'codex-acquire',
	scopes: [...state.ACQUIRE_SCOPES],
	expires_at: 1000 + 86400,
}
const acquireOnly = state.ACQUIRE_SCOPES.filter(scope => !state.REMOTE_READ_SCOPES.includes(scope))

test('profile names parse in a fixed order and keep the existing names', () => {
	for (const [profile, parts] of [
		[state.REMOTE_PROFILE, [false, false, false]],
		[state.DRAFT_REMOTE_PROFILE, [true, false, false]],
		[state.AUDIT_REMOTE_PROFILE, [false, true, false]],
		[state.DRAFT_AUDIT_REMOTE_PROFILE, [true, true, false]],
		['production-ssh-readonly-with-acquisition', [false, false, true]],
		['production-ssh-readonly-with-drafts-and-customer-audit-and-acquisition', [true, true, true]],
	]) {
		const got = state.remoteProfileParts(profile)
		assert.deepEqual([got.drafts, got.audit, got.acquisition], parts, profile)
	}
	for (const bad of [
		'production-ssh-readonly-with-',
		'production-ssh-readonly-with-acquisition-and-drafts',
		'production-ssh-readonly-with-drafts-and-drafts',
		'production-ssh-readonly-with-send',
		'other',
		undefined,
	]) {
		assert.equal(state.remoteProfileParts(bad), null, String(bad))
	}
})

test('acquisition clients are a separate one-day closed profile', () => {
	const profile = 'production-ssh-readonly-with-acquisition'
	const available = [...state.REMOTE_READ_SCOPES, ...acquireOnly]
	const list = { profile, clients: [old, acquire], agent_address: state.REMOTE_AGENT_ADDRESS, available_scopes: available }
	assert.equal(state.validClientList(list), true)
	assert.equal(state.validClientList({ ...list, profile: state.REMOTE_PROFILE }), false)
	assert.equal(state.validMetadata({ ...acquire, expires_at: acquire.expires_at + 1 }), false)
	for (const extra of ['sourcing_search_discover', 'whatsapp_acquisition_transfer', 'suppression_add', 'whatsapp_drafts_save', 'email_draft_create', 'customer_audit_overview']) {
		assert.equal(state.validMetadata({ ...acquire, scopes: [...acquire.scopes, extra] }), false, extra)
	}
	// The remote read-only client does not gain the acquisition-only tools.
	for (const scope of acquireOnly) {
		assert.equal(state.validMetadata({ ...old, scopes: [...old.scopes, scope] }), false, scope)
	}
	assert.deepEqual([...state.clientIdsForProfile(profile)], [...state.REMOTE_CLIENT_IDS, ...state.ACQUIRE_CLIENT_IDS])
	assert.deepEqual(state.scopesForClient('codex-acquire', available).sort(), [...state.ACQUIRE_SCOPES].sort())
	assert.deepEqual(state.scopesForClient('codex-remote', available), [...state.REMOTE_READ_SCOPES])
	const issue = { client_id: 'claude-acquire', scopes: [...state.ACQUIRE_SCOPES], valid_days: 1, confirm: true }
	assert.equal(state.validIssueInput(issue, available, profile), true)
	assert.equal(state.validIssueInput({ ...issue, valid_days: 7 }, available, profile), false)
	assert.equal(state.validIssueInput(issue, available, state.AUDIT_REMOTE_PROFILE), false)
})

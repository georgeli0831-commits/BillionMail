import test from 'node:test'
import assert from 'node:assert/strict'
import {
	MCP_SCOPES,
	validClientList,
	validIssueInput,
	validScopes,
} from '../src/views/outreach/mcp/state.ts'
import { ACQUISITION_SCOPES } from '../src/views/whatsapp/acquisition/scopes.ts'

test('owner clients decoder accepts all three new acquisition capabilities without changing an old token', () => {
	const token = {
		id: 1,
		client_id: 'codex-desktop',
		account_id: 7,
		scopes: ['suppression_check'],
		created_at: 1000,
		expires_at: 2000,
		revoked_at: 0,
		last_used_at: 0,
	}
	const response = {
		clients: [token],
		agent_address: '127.0.0.1:18951',
		available_scopes: [...MCP_SCOPES],
	}
	const before = structuredClone(response)
	assert.equal(ACQUISITION_SCOPES.length, 3)
	assert.equal(validClientList(response), true)
	assert.ok(ACQUISITION_SCOPES.every(scope => response.available_scopes.includes(scope)))
	assert.deepEqual(response, before)
	assert.deepEqual(response.clients[0].scopes, ['suppression_check'])
})
test('acquisition privileges require explicit selection and never include owner transfer', () => {
	const base = { client_id: 'claude-desktop', valid_days: 1, confirm: true }
	assert.equal(validIssueInput({ ...base, scopes: [] }, [...MCP_SCOPES]), false)
	assert.equal(validIssueInput({ ...base, scopes: [...ACQUISITION_SCOPES] }, [...MCP_SCOPES]), true)
	assert.equal(validScopes(['whatsapp_acquisition_transfer']), false)
	assert.equal(
		validIssueInput({ ...base, scopes: ['whatsapp_acquisition_transfer'] }, [...MCP_SCOPES]),
		false
	)
})

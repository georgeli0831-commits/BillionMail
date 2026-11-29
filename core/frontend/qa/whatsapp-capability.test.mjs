import test from 'node:test'
import assert from 'node:assert/strict'
import { whatsappCapability } from '../src/views/whatsapp/capabilities.ts'
import { WHATSAPP_SCOPES } from '../src/views/whatsapp/scopes.ts'
import { MCP_SCOPES } from '../src/views/outreach/mcp/state.ts'
test('WhatsApp stays unavailable until all literal server capability flags are present', () => {
	const flags = { okwhip_w1_enabled: true, okwhip_u3_enabled: true, okwhip_u1_enabled: true }
	assert.equal(whatsappCapability(flags), true)
	for (const invalid of [
		null,
		[],
		undefined,
		{},
		{ ...flags, okwhip_w1_enabled: 'true' },
		{ ...flags, okwhip_u1_enabled: false },
		{ ...flags, okwhip_u3_enabled: false },
	])
		assert.equal(whatsappCapability(invalid), false)
})
test('MCP offers manual preparation and optout scopes without owner, sending or credential scopes', () => {
	assert.equal(WHATSAPP_SCOPES.length, 13)
	assert.ok(WHATSAPP_SCOPES.every(scope => MCP_SCOPES.includes(scope)))
	assert.equal(new Set(MCP_SCOPES).size, MCP_SCOPES.length)
	for (const scope of [
		'whatsapp_identities_update',
		'whatsapp_send',
		'whatsapp_unblock',
		'whatsapp_optin',
		'whatsapp_secrets',
	])
		assert.equal(MCP_SCOPES.includes(scope), false)
})

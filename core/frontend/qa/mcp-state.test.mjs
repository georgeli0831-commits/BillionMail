import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createI18n } from 'vue-i18n'
import {
	MCP_SCOPES,
	LEGACY_MCP_SCOPES,
	OneTimeIssue,
	clientNeedsRevocation,
	managementError,
	mcpEnabled,
	tokenStatus,
	validAgentAddress,
	validClientList,
	validIssueInput,
	validMetadata,
	validRevocation,
} from '../src/views/outreach/mcp/state.ts'
import { writeIntent } from '../src/views/outreach/suppressions/state.ts'
const row = {
	id: 1,
	client_id: 'codex-desktop',
	account_id: 7,
	scopes: [...LEGACY_MCP_SCOPES],
	created_at: 1000,
	expires_at: 2000,
	revoked_at: 0,
	last_used_at: 0,
}
const list = { clients: [row], agent_address: '127.0.0.1:18951', available_scopes: [...MCP_SCOPES] }

test('MCP gating requires both literal booleans, never strings or partial flags', () => {
	for (const data of [
		null,
		{},
		{ okwhip_mcp_enabled: true },
		{ okwhip_u1_enabled: true },
		{ okwhip_u1_enabled: true, okwhip_mcp_enabled: 'true' },
		{ okwhip_u1_enabled: 1, okwhip_mcp_enabled: true },
		{ okwhip_u1_enabled: false, okwhip_mcp_enabled: true },
	])
		assert.equal(mcpEnabled(data), false)
	assert.equal(mcpEnabled({ okwhip_u1_enabled: true, okwhip_mcp_enabled: true }), true)
})
test('metadata is exact, contains no token/verifier, and unknown data is not empty', () => {
	assert.equal(validClientList(list), true)
	assert.equal(validClientList({ ...list, clients: [] }), true)
	for (const data of [
		null,
		{},
		{ ...list, clients: null },
		{ ...list, available_scopes: undefined },
		{ ...list, available_scopes: ['send_mail'] },
		{ ...list, available_scopes: [MCP_SCOPES[0], MCP_SCOPES[0]] },
		{ ...list, agent_address: 'https://other.invalid' },
		{ ...list, clients: [row, row] },
		{ ...list, token: 'SYNTHETIC_ONLY' },
	])
		assert.equal(validClientList(data), false)
	for (const data of [
		{ ...row, token: 'SYNTHETIC_ONLY' },
		{ ...row, verifier: 'synthetic-verifier' },
		{ ...row, last_used_at: undefined },
		{ ...row, id: '1' },
		{ ...row, account_id: 0 },
		{ ...row, scopes: ['send_mail'] },
		{ ...row, expires_at: row.created_at },
	])
		assert.equal(validMetadata(data), false)
	assert.equal(row.last_used_at, 0)
	assert.equal(managementError({ response: { status: 403 } }), 'forbidden')
	assert.equal(managementError({ code: 403 }), 'forbidden')
	assert.equal(managementError(new Error('offline')), 'unavailable')
})
test('expired and revoked states differ, and expiry does not permit replacement', () => {
	assert.equal(tokenStatus(row, 1999), 'valid')
	assert.equal(tokenStatus(row, 2000), 'expired')
	assert.equal(tokenStatus({ ...row, revoked_at: 1500 }, 2100), 'revoked')
	assert.equal(clientNeedsRevocation([row], 'codex-desktop'), true)
	assert.equal(clientNeedsRevocation([{ ...row, revoked_at: 1500 }], 'codex-desktop'), false)
	assert.equal(clientNeedsRevocation([row], 'claude-desktop'), false)
})
test('agent addresses accept Go loopback ports and reject noncanonical or foreign destinations', () => {
	for (const address of [
		'127.0.0.1:18951',
		'127.0.0.1:19800',
		'127.0.0.1:1024',
		'127.0.0.1:65535',
	]) {
		assert.equal(validAgentAddress(address), true, address)
		assert.equal(validClientList({ ...list, agent_address: address }), true, address)
	}
	for (const address of [
		undefined,
		null,
		18951,
		'',
		'localhost:18951',
		'0.0.0.0:18951',
		'[::1]:18951',
		'127.0.0.1.invalid:18951',
		'http://127.0.0.1:18951',
		'127.0.0.1:18951/path',
		'127.0.0.1:18951?query',
		'127.0.0.1:18951#fragment',
		'127.0.0.1:1023',
		'127.0.0.1:65536',
		'127.0.0.1:018951',
		'127.0.0.1:+18951',
		'127.0.0.1:18951\n',
		' 127.0.0.1:18951',
		'127.0.0.1:18951 ',
		'127.0.0.1:1e4',
	]) {
		assert.equal(validAgentAddress(address), false, String(address))
		assert.equal(validClientList({ ...list, agent_address: address }), false, String(address))
	}
})
test('issue scope subset, explicit confirmation and validity are bounded', () => {
	const input = {
		client_id: 'claude-desktop',
		scopes: [MCP_SCOPES[0]],
		valid_days: 30,
		confirm: true,
	}
	assert.equal(validIssueInput(input, [...MCP_SCOPES]), true)
	for (const patch of [
		{ valid_days: 0 },
		{ valid_days: 91 },
		{ valid_days: 1.5 },
		{ confirm: false },
		{ scopes: [] },
		{ scopes: ['send_mail'] },
		{ client_id: 'unexpected' },
	])
		assert.equal(validIssueInput({ ...input, ...patch }, [...MCP_SCOPES]), false)
	assert.equal(validIssueInput(input, [MCP_SCOPES[1]]), false)
	assert.equal(validRevocation({ id: 1, revoked: true }, 1), true)
	assert.equal(validRevocation({ id: 1, revoked: false }, 1), false)
	assert.equal(validRevocation({ id: 2, revoked: true }, 1), false)
	assert.equal(validRevocation({ id: 1, revoked: 'true' }, 1), false)
})
test('secret display clears on close, rejects late responses and handles lost first response', () => {
	const secret = new OneTimeIssue()
	const response = { ...row, created: true, token: 'SYNTHETIC_ONLY_NOT_AUTHENTICATING' }
	const first = secret.begin()
	assert.equal(secret.accept(first, response), true)
	assert.equal(secret.outcome, 'shown')
	assert.equal(secret.token, response.token)
	assert.equal(secret.accept(first, response), false)
	secret.clear()
	assert.equal(secret.token, '')
	assert.equal(secret.outcome, 'idle')
	const pending = secret.begin()
	secret.clear()
	assert.equal(secret.accept(pending, response), false)
	assert.equal(secret.token, '')
	assert.equal(secret.accept(secret.begin(), { ...row, created: false }), true)
	assert.equal(secret.token, '')
	assert.equal(secret.outcome, 'unrecoverable')
	for (const data of [
		{ ...row, created: true },
		{ ...row, created: true, token: '' },
		{ ...row, created: false, token: 'SYNTHETIC_ONLY' },
		{ ...row, created: true, token: 'synthetic', verifier: 'synthetic' },
	])
		assert.throws(() => secret.accept(secret.begin(), data))
})
test('uncertain issue/revoke retries reuse keys; changed payload or new modal gets a new key', () => {
	let id = 0
	const create = () => `synthetic-intent-${++id}`
	const issue = {
		client_id: 'claude-desktop',
		scopes: [MCP_SCOPES[0]],
		valid_days: 30,
		confirm: true,
	}
	const first = writeIntent(null, issue, create)
	assert.equal(writeIntent(first, { ...issue }, create), first)
	assert.notEqual(
		writeIntent(first, { ...issue, valid_days: 60 }, create).idempotency_key,
		first.idempotency_key
	)
	assert.notEqual(writeIntent(null, issue, create).idempotency_key, first.idempotency_key)
	const revoke = { id: 1, confirm: true }
	const removal = writeIntent(null, revoke, create)
	assert.equal(writeIntent(removal, revoke, create), removal)
})
test('all original language choices resolve every new owner-page key', () => {
	const packs = Object.fromEntries(
		['zh', 'en', 'ja'].map(language => [
			language,
			JSON.parse(readFileSync(new URL(`../src/i18n/lang/${language}.json`, import.meta.url))),
		])
	)
	const flatten = (value, prefix) =>
		Object.entries(value).flatMap(([key, child]) =>
			typeof child === 'object' ? flatten(child, `${prefix}.${key}`) : [`${prefix}.${key}`]
		)
	const keys = flatten(packs.en.outreach.mcp, 'outreach.mcp')
	for (const locale of ['zh', 'en', 'ja', 'de', 'tr']) {
		const { t } = createI18n({
			legacy: false,
			locale,
			fallbackLocale: 'en',
			messages: packs,
			missingWarn: false,
			fallbackWarn: false,
		}).global
		for (const key of keys) assert.notEqual(t(key), key, `${locale}: ${key}`)
	}
})

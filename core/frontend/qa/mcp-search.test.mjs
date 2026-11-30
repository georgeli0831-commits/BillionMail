import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { parse, compileScript } from 'vue/compiler-sfc'
import * as state from '../src/views/outreach/mcp/state.ts'
import { writeIntent } from '../src/views/outreach/suppressions/state.ts'
import { componentAt } from './local-ai-fixtures.mjs'

const legacy = {
	id: 1,
	client_id: 'codex-desktop',
	account_id: 7,
	scopes: [...state.LEGACY_MCP_SCOPES],
	created_at: 1000,
	expires_at: 2000,
	revoked_at: 0,
	last_used_at: 0,
}
const issue = (client_id, scopes) => ({ client_id, scopes, valid_days: 30, confirm: true })
test('search identities can select only the two new scopes; legacy identities keep their previous scopes', () => {
	assert.deepEqual(state.LOCAL_SEARCH_SCOPES, [
		'sourcing_search_config_status',
		'sourcing_search_preview',
	])
	for (const client of ['codex-search', 'claude-search']) {
		assert.deepEqual(state.scopesForClient(client, [...state.MCP_SCOPES]), [
			...state.LOCAL_SEARCH_SCOPES,
		])
		assert.equal(
			state.validIssueInput(issue(client, [...state.LOCAL_SEARCH_SCOPES]), [...state.MCP_SCOPES]),
			true
		)
		assert.equal(
			state.validIssueInput(issue(client, ['whatsapp_draft_create']), [...state.MCP_SCOPES]),
			false
		)
		assert.equal(
			state.validIssueInput(
				issue(client, [...state.LOCAL_SEARCH_SCOPES, state.LEGACY_MCP_SCOPES[0]]),
				[...state.MCP_SCOPES]
			),
			false
		)
	}
	for (const client of ['codex-desktop', 'claude-desktop']) {
		assert.deepEqual(state.scopesForClient(client, [...state.MCP_SCOPES]), [
			...state.LEGACY_MCP_SCOPES,
		])
		assert.equal(
			state.validIssueInput(issue(client, [...state.LEGACY_MCP_SCOPES]), [...state.MCP_SCOPES]),
			true
		)
		assert.equal(
			state.validIssueInput(issue(client, [...state.LOCAL_SEARCH_SCOPES]), [...state.MCP_SCOPES]),
			false
		)
	}
})

test('metadata rejects a cross-family permission grant and availability is never invented', () => {
	assert.equal(state.validMetadata(legacy), true)
	assert.equal(
		state.validMetadata({
			...legacy,
			client_id: 'codex-search',
			scopes: [...state.LOCAL_SEARCH_SCOPES],
		}),
		true
	)
	const oldSameName = { ...legacy, client_id: 'codex-search' }
	assert.equal(state.validMetadata(oldSameName), true)
	assert.equal(state.legacySearchCollision(oldSameName), true)
	assert.equal(state.clientNeedsRevocation([oldSameName], 'codex-search'), true)
	assert.equal(
		state.validIssueInput(issue('codex-search', [...state.LEGACY_MCP_SCOPES]), [
			...state.MCP_SCOPES,
		]),
		false
	)
	assert.equal(
		state.validMetadata({
			...oldSameName,
			scopes: [...state.LOCAL_SEARCH_SCOPES, state.LEGACY_MCP_SCOPES[0]],
		}),
		false
	)
	const secret = new state.OneTimeIssue()
	assert.throws(() =>
		secret.accept(secret.begin(), { ...oldSameName, created: true, token: 'SYNTHETIC_ONLY' })
	)
	assert.equal(state.validMetadata({ ...legacy, scopes: [...state.LOCAL_SEARCH_SCOPES] }), false)
	assert.deepEqual(state.scopesForClient('codex-search', [...state.LEGACY_MCP_SCOPES]), [])
	assert.equal(
		state.validIssueInput(issue('codex-search', [...state.LOCAL_SEARCH_SCOPES]), [
			...state.LEGACY_MCP_SCOPES,
		]),
		false
	)
})

test('search preset remains an explicit owner action; switching client clears confirmation and cannot mix legacy scopes', async () => {
	let calls = 0
	const component = await componentAt(
		'outreach/mcp/IssueToken.vue',
		{ canWrite: true, clients: [], availableScopes: [...state.MCP_SCOPES] },
		{
			'vue-router': { onBeforeRouteLeave() {} },
			'@/api/modules/outreach/mcp': {
				issueMcpToken: async payload => {
					calls++
					return {
						...legacy,
						client_id: payload.client_id,
						scopes: payload.scopes,
						created: true,
						token: 'SYNTHETIC_NOT_AUTHENTICATING',
					}
				},
			},
			'../suppressions/state': { writeIntent },
			'./state': state,
		},
		{ useI18n: () => ({ t: key => key }), onBeforeUnmount() {} }
	)
	assert.equal(calls, 0)
	component.form.client_id = 'codex-search'
	assert.deepEqual([...component.form.scopes], [...state.LOCAL_SEARCH_SCOPES])
	assert.equal(component.canSubmit.value, false)
	component.confirmed.value = true
	assert.equal(component.canSubmit.value, true)
	component.form.client_id = 'claude-search'
	assert.equal(component.confirmed.value, false)
	assert.equal(calls, 0)
	component.confirmed.value = true
	await component.save()
	assert.equal(calls, 1)
	assert.equal(component.secret.outcome, 'shown')
	component.form.client_id = 'codex-desktop'
	assert.deepEqual([...component.form.scopes], [])
	assert.equal(component.confirmed.value, false)
})

for (const name of ['index', 'IssueToken', 'RevokeToken'])
	test(`MCP ${name} compiles its actual Vue script and template`, async () => {
		const path = `../src/views/outreach/mcp/${name}.vue`
		const parsed = parse(await fs.readFile(new URL(path, import.meta.url), 'utf8'), {
			filename: path,
		})
		assert.deepEqual(parsed.errors, [])
		assert.ok(compileScript(parsed.descriptor, { id: name, inlineTemplate: true }).content)
	})

import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import * as state from '../src/views/outreach/mcp/state.ts'
import { componentAt } from './local-ai-fixtures.mjs'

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
const draft = {
	...old,
	id: 2,
	client_id: 'codex-drafts',
	scopes: [...state.DRAFT_SCOPES],
	expires_at: 1000 + 86400,
}
test('opt-in production metadata can issue draft-only clients without changing the original read-only profile', () => {
	const list = {
		profile: state.DRAFT_REMOTE_PROFILE,
		clients: [old, draft],
		agent_address: state.REMOTE_AGENT_ADDRESS,
		available_scopes: [...state.REMOTE_READ_SCOPES, ...state.DRAFT_SCOPES],
	}
	assert.equal(state.validClientList(list), true)
	assert.equal(state.validClientList({ ...list, profile: state.REMOTE_PROFILE }), false)
	assert.equal(state.validMetadata({ ...draft, expires_at: draft.expires_at + 1 }), false)
	assert.equal(
		state.validMetadata({ ...draft, scopes: [...draft.scopes, 'sourcing_search_preview'] }),
		false
	)
	assert.deepEqual(state.clientIdsForProfile(state.REMOTE_PROFILE), state.REMOTE_CLIENT_IDS)
	const issue = {
		client_id: 'codex-drafts',
		scopes: [...state.DRAFT_SCOPES],
		valid_days: 1,
		confirm: true,
	}
	assert.equal(state.validIssueInput(issue, list.available_scopes, list.profile), true)
	assert.equal(
		state.validIssueInput({ ...issue, valid_days: 7 }, list.available_scopes, list.profile),
		false
	)
	assert.equal(state.validIssueInput(issue, list.available_scopes, state.REMOTE_PROFILE), false)
	assert.equal(
		state.validIssueInput(
			{ ...issue, client_id: 'codex-remote' },
			list.available_scopes,
			list.profile
		),
		false
	)
})
test('switching to draft authoring resets consent, keeps three scopes and fixes the duration to one day', async () => {
	const component = await componentAt(
		'outreach/mcp/IssueToken.vue',
		{
			canWrite: true,
			clients: [],
			availableScopes: [...state.MCP_SCOPES],
			profile: state.DRAFT_REMOTE_PROFILE,
		},
		{
			'vue-router': { onBeforeRouteLeave() {} },
			'@/api/modules/outreach/mcp': { issueMcpToken() {} },
			'../suppressions/state': { writeIntent() {} },
			'./state': state,
		},
		{ useI18n: () => ({ t: key => key }), useMessage: () => ({ success() {}, error() {} }) }
	)
	component.form.client_id = 'codex-drafts'
	assert.deepEqual([...component.form.scopes], [...state.DRAFT_SCOPES])
	assert.equal(component.form.valid_days, 1)
	assert.equal(component.confirmed.value, false)
	component.form.client_id = 'codex-remote'
	assert.deepEqual(
		[...component.form.scopes],
		state.REMOTE_READ_SCOPES.filter(scope => scope !== state.MAIL_HEALTH_SCOPE)
	)
	assert.equal(component.form.valid_days, 7)
})
test('shared HTML preview grants same-origin access but never scripts, forms, popups or top navigation', async () => {
	const source = await readFile(
		new URL('../src/components/base/bt-preview/index.vue', import.meta.url),
		'utf8'
	)
	assert.equal(/sandbox="allow-same-origin"/.test(source), true)
	assert.equal(/allow-(scripts|forms|popups|top-navigation)/.test(source), false)
})

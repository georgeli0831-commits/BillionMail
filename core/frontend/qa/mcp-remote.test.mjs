import test from 'node:test'
import assert from 'node:assert/strict'
import * as state from '../src/views/outreach/mcp/state.ts'
import { writeIntent } from '../src/views/outreach/suppressions/state.ts'
import { componentAt } from './local-ai-fixtures.mjs'

const remote = {
	id: 1,
	client_id: 'codex-remote',
	account_id: 7,
	scopes: [...state.REMOTE_READ_SCOPES],
	created_at: 1000,
	expires_at: 1000 + 7 * 86400,
	revoked_at: 0,
	last_used_at: 0,
}
const list = {
	profile: state.REMOTE_PROFILE,
	clients: [remote],
	agent_address: state.REMOTE_AGENT_ADDRESS,
	available_scopes: [...state.REMOTE_READ_SCOPES],
}

test('production metadata accepts only the fixed profile, socket and read scopes', () => {
	assert.equal(state.validClientList(list), true)
	assert.equal(state.validClientList({ ...list, clients: [] }), true)
	for (const bad of [
		{ ...list, profile: 'other' },
		{ ...list, agent_address: '127.0.0.1:18951' },
		{ ...list, agent_address: 'unix:/tmp/agent.sock' },
		{ ...list, token: 'SYNTHETIC_ONLY' },
		{ ...list, available_scopes: ['suppression_add'] },
		{ ...list, available_scopes: [...state.LOCAL_SEARCH_SCOPES] },
		{ ...list, available_scopes: [...state.REMOTE_READ_SCOPES, 'sourcing_ai_start'] },
	])
		assert.equal(state.validClientList(bad), false)
	const { profile, ...withoutProfile } = list
	assert.equal(profile, state.REMOTE_PROFILE)
	assert.equal(state.validClientList(withoutProfile), false)
	assert.equal(state.validClientList({ ...withoutProfile, agent_address: '127.0.0.1:18951' }), true)
})

test('both remote identities are limited to read scopes and exactly seven issued days', () => {
	assert.deepEqual(
		[...state.clientIdsForProfile(state.REMOTE_PROFILE)],
		[...state.REMOTE_CLIENT_IDS]
	)
	assert.deepEqual([...state.clientIdsForProfile()], [...state.LOCAL_CLIENT_IDS])
	assert.deepEqual([...state.clientIdsForProfile('unknown')], [])
	for (const client_id of state.REMOTE_CLIENT_IDS) {
		const issue = { client_id, scopes: [...state.REMOTE_READ_SCOPES], valid_days: 7, confirm: true }
		assert.equal(state.validIssueInput(issue, [...state.MCP_SCOPES], state.REMOTE_PROFILE), true)
		assert.equal(state.validIssueInput(issue, [...state.MCP_SCOPES]), false)
		assert.equal(state.validMetadata({ ...remote, client_id }), true)
		assert.equal(
			state.validMetadata({ ...remote, client_id, expires_at: remote.expires_at + 1 }),
			false
		)
		assert.equal(state.validMetadata({ ...remote, client_id, scopes: ['suppression_add'] }), false)
		for (const valid_days of [0, 1, 6, 8, 30, 90]) {
			assert.equal(
				state.validIssueInput(
					{ ...issue, valid_days },
					[...state.MCP_SCOPES],
					state.REMOTE_PROFILE
				),
				false
			)
		}
		assert.equal(
			state.validIssueInput(
				{ ...issue, scopes: ['sourcing_import_commit'] },
				[...state.MCP_SCOPES],
				state.REMOTE_PROFILE
			),
			false
		)
		assert.deepEqual(state.scopesForClient(client_id, ['suppression_add', 'suppression_check']), [
			'suppression_check',
		])
	}
	const legacy = {
		client_id: 'codex-desktop',
		scopes: ['suppression_check'],
		valid_days: 30,
		confirm: true,
	}
	assert.equal(state.validIssueInput(legacy, [...state.MCP_SCOPES]), true)
	assert.equal(state.validIssueInput(legacy, [...state.MCP_SCOPES], state.REMOTE_PROFILE), false)
})

async function issueComponent() {
	let calls = 0
	const component = await componentAt(
		'outreach/mcp/IssueToken.vue',
		{
			canWrite: true,
			clients: [],
			availableScopes: ['suppression_check', 'get_task_overview', state.MAIL_HEALTH_SCOPE],
			profile: state.REMOTE_PROFILE,
		},
		{
			'vue-router': { onBeforeRouteLeave() {} },
			'@/api/modules/outreach/mcp': {
				issueMcpToken: async payload => {
					calls++
					return {
						...remote,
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
	return { component, calls: () => calls }
}

test('production issuance starts with only two remote presets and needs owner confirmation', async () => {
	const { component, calls } = await issueComponent()
	assert.equal(component.remotePreset.value, true)
	assert.equal(component.form.client_id, 'codex-remote')
	assert.equal(component.form.valid_days, 7)
	assert.deepEqual([...component.form.scopes], ['suppression_check', 'get_task_overview'])
	assert.deepEqual(
		Array.from(component.clientOptions.value, row => row.value),
		[...state.REMOTE_CLIENT_IDS]
	)
	assert.equal(component.canSubmit.value, false)
	await component.save()
	assert.equal(calls(), 0)
	component.confirmed.value = true
	assert.equal(component.canSubmit.value, true)
	component.form.client_id = 'claude-remote'
	assert.equal(component.confirmed.value, false)
	assert.equal(component.form.valid_days, 7)
	component.confirmed.value = true
	await component.save()
	assert.equal(calls(), 1)
	assert.equal(component.secret.outcome, 'shown')
})

test('mail health is selectable only by explicit opt-in and never added to older credentials', async () => {
	const { component } = await issueComponent()
	const scope = 'get_mail_health_summary'
	const old = { ...remote, scopes: ['get_task_overview'] }
	assert.equal(state.validClientList({ ...list, clients: [old] }), true)
	assert.equal(component.scopeLocked('get_task_overview'), true)
	assert.equal(component.scopeLocked(scope), false)
	assert.equal(component.form.scopes.includes(scope), false)
	component.confirmed.value = true
	component.form.scopes.push(scope)
	assert.equal(component.confirmed.value, false)
	component.confirmed.value = true
	assert.equal(component.canSubmit.value, true)
	assert.equal(state.validIssueInput(component.input.value, old.scopes, list.profile), false)
	component.form.client_id = 'claude-remote'
	assert.equal(component.form.scopes.includes(scope), false)
	assert.equal(component.scopeLocked(scope), false)
	assert.equal(component.confirmed.value, false)
	assert.deepEqual(old.scopes, ['get_task_overview'])
})

test('closing and reopening clears the one-time credential and restores the production preset', async () => {
	const { component } = await issueComponent()
	component.show.value = true
	component.form.client_id = 'claude-remote'
	component.confirmed.value = true
	await component.save()
	assert.equal(component.secret.outcome, 'shown')
	component.show.value = false
	assert.equal(component.secret.token, '')
	component.show.value = true
	assert.equal(component.form.client_id, 'codex-remote')
	assert.equal(component.form.valid_days, 7)
	assert.equal(component.confirmed.value, false)
	assert.equal(component.secret.outcome, 'idle')
})

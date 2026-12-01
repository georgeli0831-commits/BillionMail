// Okwhip modification, 2026-12-01: WhatsApp Cloud API settings, inbox and send UI.
import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
import { moduleAt } from './local-ai-fixtures.mjs'

async function api() {
	const calls = []
	const instance = {
		get: async (url, config) => (calls.push(['get', url, config]), {}),
		post: async (url, body, config) => (calls.push(['post', url, body, config]), {}),
	}
	return { calls, mod: await moduleAt('../api/modules/whatsapp-cloud.ts', { '@/api': { instance } }) }
}

test('cloud writes carry the login header and send is an explicit confirmed call', async () => {
	const { calls, mod } = await api()
	await mod.getCloudSettings()
	await mod.saveCloudSettings({ enabled: false, send_enabled: false, phone_number_id: '', waba_id: '', password: 'p' })
	await mod.getCloudInbox(20, 40)
	await mod.getCloudSent(7)
	await mod.sendCloudDraft(7, 9, 'wa-send-synthetic-key')
	assert.deepEqual(
		calls.map(call => [call[0], call[1]]),
		[
			['get', '/okwhip/whatsapp/cloud/settings'],
			['post', '/okwhip/whatsapp/cloud/settings/save'],
			['get', '/okwhip/whatsapp/cloud/inbox'],
			['get', '/okwhip/whatsapp/cloud/sent'],
			['post', '/okwhip/whatsapp/cloud/send'],
		]
	)
	assert.equal(calls[1][3].headers['X-Okwhip-Login'], '1')
	assert.equal(calls[4][3].headers['X-Okwhip-Login'], '1')
	assert.deepEqual({ ...calls[2][2].params }, { limit: 20, offset: 40 })
	assert.deepEqual({ ...calls[3][2].params }, { identity_id: 7 })
	assert.deepEqual(
		{ ...calls[4][2] },
		{ identity_id: 7, draft_id: 9, confirm: true, idempotency_key: 'wa-send-synthetic-key' }
	)
})

test('settings form never prefills secrets and only sends secrets that were typed', async () => {
	const form = await moduleAt('whatsapp/cloud/form.ts', {})
	const view = {
		enabled: true,
		send_enabled: true,
		phone_number_id: '123456789',
		waba_id: '987654321',
		has_access_token: true,
		has_app_secret: true,
		has_verify_token: true,
		access_token: 'must-not-hydrate',
	}
	const state = form.formFromCloud(view)
	assert.equal(state.accessToken, '')
	assert.equal(state.appSecret, '')
	let payload = form.cloudPayload(state, 'pw')
	assert.equal('access_token' in payload, false)
	assert.equal('app_secret' in payload, false)
	assert.equal(payload.send_enabled, true)
	state.enabled = false
	payload = form.cloudPayload(state, 'pw')
	assert.equal(payload.send_enabled, false, 'sending cannot stay on while the integration is off')
	state.enabled = true
	state.accessToken = '  synthetic-token-value-000000  '
	state.clearAccessToken = true
	payload = form.cloudPayload(state, 'pw')
	assert.equal(payload.access_token, 'synthetic-token-value-000000')
	assert.equal('clear_access_token' in payload, false, 'a new token wins over clearing')
	assert.notEqual(form.newIdempotencyKey(), form.newIdempotencyKey())
	assert.ok(form.newIdempotencyKey().length >= 8)
	assert.equal(form.connectionText({ enabled: true, receive_ready: false, send_ready: false }), '已保存但配置不完整，未启用')
	assert.equal(form.connectionText({ enabled: true, receive_ready: true, send_ready: false }), '接收已启用，真实发送关闭')
})

for (const name of ['cloud/CloudSettings', 'cloud/CloudInbox', 'cloud/CloudSend', 'index']) {
	test(`WhatsApp ${name} compiles with the cloud components`, async () => {
		const url = new URL(`../src/views/whatsapp/${name}.vue`, import.meta.url)
		const filename = fileURLToPath(url),
			source = await fs.readFile(url, 'utf8')
		const parsed = parse(source, { filename })
		assert.deepEqual(parsed.errors, [])
		const result = compileScript(parsed.descriptor, { id: `wa-${name}`, inlineTemplate: true })
		assert.ok(result.content.length > 100)
	})
}

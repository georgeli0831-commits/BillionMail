// Okwhip modification, 2026-12-01: HTTPS email provider settings UI.
import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
import { moduleAt } from './local-ai-fixtures.mjs'

test('provider settings save carries the login header and never reads a key', async () => {
	const calls = []
	const instance = {
		get: async (url, config) => (calls.push(['get', url, config]), {}),
		post: async (url, body, config) => (calls.push(['post', url, body, config]), {}),
	}
	const api = await moduleAt('../api/modules/mail-provider.ts', { '@/api': { instance } })
	await api.getMailProviderSettings()
	await api.saveMailProviderSettings({ enabled: false, domains: [], password: 'p' })
	assert.deepEqual(
		calls.map(call => call[1]),
		['/okwhip/mail/provider/settings', '/okwhip/mail/provider/settings/save']
	)
	assert.equal(calls[1][3].headers['X-Okwhip-Login'], '1')
})

test('form never prefills the key, splits domains and explains that nothing is sent yet', async () => {
	const form = await moduleAt('settings/mail-provider/form.ts', {})
	const view = {
		enabled: true,
		has_api_key: true,
		domains: ['example.com'],
		ready: true,
		broker_ready: false,
		delivery_enabled: false,
		api_key: 'must-not-hydrate',
	}
	const state = form.formFromProvider(view)
	assert.equal(state.apiKey, '')
	state.domains = ' Example.com,\nmail.example.org；x.example.net '
	let payload = form.providerPayload(state, 'pw')
	assert.deepEqual([...payload.domains], ['example.com', 'mail.example.org', 'x.example.net'])
	assert.equal('api_key' in payload, false)
	state.clearAPIKey = true
	assert.equal(form.providerPayload(state, 'pw').clear_api_key, true)
	state.apiKey = '  re_synthetic_only_000000000000  '
	payload = form.providerPayload(state, 'pw')
	assert.equal(payload.api_key, 're_synthetic_only_000000000000')
	assert.equal('clear_api_key' in payload, false)
	const lines = form.providerStatus(view).join('\n')
	assert.match(lines, /未部署/)
	assert.match(lines, /不会真实发出/)
	assert.doesNotMatch(lines, /会真实发出邮件$/m)
	const live = form
		.providerStatus({ ...view, broker_ready: true, https_permitted: true })
		.join('\n')
	assert.match(live, /旧 SMTP 出口仍关闭/)
	assert.match(live, /当前状态：会真实发出邮件/)
	const off = form
		.providerStatus({
			...view,
			enabled: false,
			ready: false,
			broker_ready: true,
			https_permitted: true,
		})
		.join('\n')
	assert.doesNotMatch(off, /当前状态：会真实发出邮件/)
})

test('HTTPS provider settings page compiles', async () => {
	const url = new URL('../src/views/settings/mail-provider/index.vue', import.meta.url)
	const parsed = parse(await fs.readFile(url, 'utf8'), { filename: fileURLToPath(url) })
	assert.deepEqual(parsed.errors, [])
	assert.ok(
		compileScript(parsed.descriptor, { id: 'mail-provider', inlineTemplate: true }).content.length >
			100
	)
})

test('campaign defaults round-trip separately from the secret and require a confirmed sender', async () => {
	const form = await moduleAt('settings/mail-provider/form.ts', {})
	const state = form.formFromProvider({
		enabled: true,
		domains: ['example.com'],
		sender_identities: [
			{
				email: 'sales@example.com',
				display_name: 'Sales',
				reply_to: 'reply@example.com',
				reply_confirmed: true,
			},
			{
				email: 'other@example.com',
				display_name: 'Other',
				reply_to: 'other@example.com',
				reply_confirmed: false,
			},
		],
		default_sender_email: 'sales@example.com',
		postal_address: '100 Synthetic Avenue, Sample City, CA 90001',
	})
	assert.deepEqual(
		form.confirmedSenderOptions(state.senders).map(option => option.value),
		['sales@example.com']
	)
	let payload = form.providerPayload(state, 'pw')
	assert.equal(payload.default_sender_email, 'sales@example.com')
	assert.equal(payload.postal_address, '100 Synthetic Avenue, Sample City, CA 90001')
	assert.equal('api_key' in payload, false)
	state.senders = [state.senders[1]]
	state.postalAddress = ''
	payload = form.providerPayload(state, 'pw')
	assert.equal(payload.default_sender_email, '')
	assert.equal(payload.postal_address, '')
})

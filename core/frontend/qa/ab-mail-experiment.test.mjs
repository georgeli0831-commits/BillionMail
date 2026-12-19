import test from 'node:test'
import assert from 'node:assert/strict'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const recipients = Array.from({ length: 5 }, (_, i) => 'synthetic' + i + '@example.invalid')
const fixture = (overrides = {}) => ({
	id: 42,
	a_only: true,
	expires_at: Math.floor(Date.now() / 1000) + 3600,
	closed_at: 0,
	canary_verified_at: 0,
	canary_provider_id: '',
	b_not_before: 0,
	variants: ['A', 'B'].map(variant => ({
		variant,
		task_id: 0,
		recipients: recipients.map((email, index) => ({
			position: index + 1,
			email,
			state: 'not_queued',
		})),
	})),
	...overrides,
})

async function mount(run, methods = {}) {
	let key = 0
	const page = await componentAt(
		'market/task/components/ABMailExperiment.vue',
		{
			sender: 'sender@example.invalid',
			senderLabel: 'Fixture',
			postalAddress: 'Synthetic',
			templates: [
				{ id: 7, temp_name: 'AB-TEST-A · fixture' },
				{ id: 8, temp_name: 'AB-TEST-B · fixture' },
			],
		},
		{
			'@/api/modules/ab-mail-experiment': {
				getABMailStatus: async () => ({ enabled: true, run }),
				...methods,
			},
		},
		{ crypto: { randomUUID: () => 'synthetic-key-' + ++key } }
	)
	await page.refresh()
	return page
}

test('single A is the default, locks both templates and records only five permissions', async () => {
	let payload
	const page = await mount(undefined, {
		prepareABMail: async value => {
			payload = value
			return fixture()
		},
	})
	assert.equal(page.aOnly.value, true)
	page.addresses.value = recipients.join('\n')
	await page.prepare()
	assert.equal(payload, undefined)
	page.consent.value = true
	await page.prepare()
	assert.equal(payload.a_only, true)
	assert.equal(payload.template_a_id, 7)
	assert.equal(payload.template_b_id, 8)
	assert.equal(payload.confirmed, true)
	assert.match(payload.consent_reference, /只接收 A 版一封，共 5 封/)
	assert.doesNotMatch(payload.consent_reference, /10 封|B 版|2026-12-03/)
	assert.equal(page.visibleVariants.value.length, 1)
	assert.equal(page.addresses.value, '')
})

test('consent and preparation key are scoped to the exact mode and recipients', async () => {
	const calls = []
	const page = await mount(undefined, {
		prepareABMail: async value => {
			calls.push(value)
			throw new Error('timeout')
		},
	})
	page.addresses.value = recipients.join('\n')
	page.consent.value = true
	await page.prepare()
	await page.prepare()
	assert.equal(calls.length, 1)
	await page.refresh()
	await page.prepare()
	assert.equal(calls[0].idempotency_key, calls[1].idempotency_key)
	await page.refresh()
	page.aOnly.value = false
	assert.equal(page.consent.value, false)
	await page.prepare()
	assert.equal(calls.length, 2)
	page.consent.value = true
	await page.prepare()
	assert.notEqual(calls[1].idempotency_key, calls[2].idempotency_key)
	assert.equal(calls[2].a_only, false)
	assert.match(calls[2].consent_reference, /A、B 各一封，共 10 封/)
	await page.refresh()
	page.aOnly.value = true
	assert.equal(page.consent.value, false)
	page.consent.value = true
	page.addresses.value = [...recipients.slice(0, 4), recipients[0].toUpperCase()].join('\n')
	assert.equal(page.consent.value, false)
	page.consent.value = true
	assert.equal(page.canPrepare.value, false)
})

test('single mode rejects B previews and stale B confirmations even if a B receipt exists', async () => {
	const calls = []
	const page = await mount(fixture({ canary_verified_at: 1, b_not_before: 2 }), {
		previewABMail: async (...args) => calls.push(args),
		queueABMail: async (...args) => calls.push(args),
	})
	assert.equal(page.visibleVariants.value.length, 1)
	assert.equal(page.visibleVariants.value[0].variant, 'A')
	await page.readPreview('B')
	page.preview.value = { run_id: 42, variant: 'B', fingerprint: 'unwanted' }
	await page.queue()
	assert.deepEqual(calls, [])
})

test('historical runs without a_only keep two versions, B waits for proof and the server time', async () => {
	const old = fixture()
	delete old.a_only
	const page = await mount(old)
	assert.equal(page.visibleVariants.value.length, 2)
	assert.equal(page.canPreview('B'), false)
	page.run.value.canary_verified_at = 1
	assert.equal(page.canPreview('B'), false)
	page.run.value.b_not_before = page.now.value + 10
	assert.equal(page.canPreview('B'), false)
	page.now.value += 10
	assert.equal(page.canPreview('B'), true)
	page.now.value = page.run.value.expires_at
	assert.equal(page.canPreview('B'), false)
	assert.equal(page.canClose.value, true)
})

test('close needs two distinct actions, blocks uncertain receipts and is irreversible', async () => {
	const calls = []
	const page = await mount(fixture(), {
		closeABMail: async id => {
			calls.push(id)
			return fixture({ closed_at: 9 })
		},
	})
	await page.closeRun()
	for (const state of ['sending', 'unknown']) {
		page.run.value.variants[0].recipients[0].state = state
		assert.equal(page.canClose.value, false)
		page.askClose()
		await page.closeRun()
	}
	page.run.value.variants[0].recipients[0].state = 'accepted'
	page.askClose()
	assert.equal(page.canPreview('A'), false)
	page.cancelClose()
	await page.closeRun()
	page.askClose()
	await page.refresh()
	await page.closeRun()
	assert.deepEqual(calls, [])
	page.askClose()
	await Promise.all([page.closeRun(), page.closeRun()])
	assert.deepEqual(calls, [42])
	assert.equal(page.run.value.closed_at, 9)
	assert.equal(page.receiptLabel('queued'), '测试已关闭，停止投递')
	assert.equal(page.receiptLabel('accepted'), '服务商已接收')
	assert.equal(page.canClose.value, false)
	assert.equal(page.canPreview('A'), false)
})

test('lost closure response requires fresh receipts by ID, never registers a new run', async () => {
	let calls = 0
	let current = fixture()
	const ids = []
	const page = await mount(undefined, {
		getABMailStatus: async (id = 0) => {
			ids.push(id)
			return { enabled: true, run: current }
		},
		closeABMail: async () => {
			calls++
			throw new Error('private error')
		},
	})
	page.askClose()
	await page.closeRun()
	assert.match(page.error.value, /刷新回执/)
	assert.equal(page.canClose.value, false)
	assert.equal(page.confirmingClose.value, false)
	current = undefined
	await page.refresh()
	assert.equal(page.run.value.id, 42)
	assert.equal(page.ready.value, false)
	current = fixture({ closed_at: 99 })
	await page.refresh()
	assert.deepEqual(ids, [0, 42, 42])
	assert.equal(page.run.value.closed_at, 99)
	assert.equal(calls, 1)
})

test('a lost queue response clears the fingerprint and proof before a refresh', async () => {
	let calls = 0
	const page = await mount(fixture(), {
		previewABMail: async (run_id, variant) => ({
			run_id,
			variant,
			recipients,
			fingerprint: 'preview',
		}),
		queueABMail: async () => {
			calls++
			throw new Error('private error')
		},
	})
	await page.readPreview('A')
	page.headers.value = 'temporary'
	await page.queue()
	await page.queue()
	assert.equal(calls, 1)
	assert.equal(page.preview.value, undefined)
	assert.equal(page.headers.value, '')
	assert.equal(page.canPreview('A'), false)
	await page.refresh()
	assert.equal(page.canPreview('A'), true)
})

test('close posts only the confirmed run ID through the authenticated browser client', async () => {
	const api = await moduleAt('../api/modules/ab-mail-experiment.ts', {
		'@/api': { instance: { post: (...args) => args } },
	})
	const [path, body, options] = api.closeABMail(42)
	assert.equal(path, '/okwhip/v1/sourcing/batches/mail_ab_close')
	assert.deepEqual({ ...body }, { run_id: 42, confirmed: true })
	assert.equal(options.headers['X-Okwhip-Login'], '1')
})

test('proof is submitted once for the exact A receipt and cleared even after timeout', async () => {
	const calls = []
	const initial = fixture({ canary_provider_id: 'synthetic-receipt' })
	const page = await mount(initial, {
		confirmABMailProof: async (...args) => {
			calls.push(args)
			if (calls.length === 1) throw new Error('synthetic timeout')
			return { ...initial, canary_verified_at: 1 }
		},
	})
	assert.equal(page.canVerify.value, true)
	page.headers.value = 'synthetic headers'
	await page.verify()
	assert.deepEqual(calls[0], [42, 'synthetic-receipt', 'Gmail 显示原始邮件', 'synthetic headers'])
	assert.equal(page.headers.value, '')
	assert.equal(page.canVerify.value, false)
	await page.refresh()
	page.headers.value = 'synthetic headers'
	await page.verify()
	assert.equal(page.canVerify.value, false)
	assert.equal(page.canPreview('B'), false)
})

test('a partial receipt or a scope change during refresh cannot enable a close or a send', async () => {
	let incoming = fixture()
	const page = await mount(undefined, {
		getABMailStatus: async () => ({ enabled: true, run: incoming }),
	})
	incoming = fixture({ a_only: false })
	await page.refresh()
	assert.equal(page.run.value.a_only, true)
	assert.equal(page.canClose.value, false)
	incoming = fixture()
	incoming.variants[0].recipients.pop()
	await page.refresh()
	assert.equal(page.canClose.value, false)
	assert.equal(page.canPreview('A'), false)
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const sender = {
	email: 'synthetic@okwhiptrade.com',
	name: 'Synthetic Sender',
	limits: [5, 10, 15, 25, 40],
	active: false,
}
const row = {
	line: 'resend',
	mailbox: '',
	paused: 'complaint',
	pause_version: '12.0',
	sent_today: 10,
	daily_limit: 50,
	sent_7d: 32,
	replies_7d: 3,
	unsubscribe_7d: 0,
	bounce_7d: 0,
}
const status = { rows: [row], mailboxes: [sender], key_ready: true, feedback_ready: false }

async function mount(requestHealth, secure = true) {
	return componentAt(
		'overview/components/MailHealth.vue',
		{},
		{
			'@/store': { useUserStore: () => ({ isLogin: true, login: { token: 'synthetic' } }) },
			'naive-ui': { useThemeVars: () => ({}) },
			'./OutreachReview.vue': { default: {} },
			'../mail-health': { ...health, requestHealth },
		},
		{
			window: {
				location: { protocol: secure ? 'https:' : 'http:' },
				isSecureContext: secure,
				setTimeout,
				clearTimeout,
			},
			AbortController,
		}
	)
}

test('mail health uses authenticated same-origin POST without logging or following redirects', async () => {
	const source = await readFile(
		new URL('../src/views/overview/mail-health.ts', import.meta.url),
		'utf8'
	)
	const js = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const calls = []
	const api = {}
	runInNewContext(js, {
		exports: api,
		fetch: async (url, options) => {
			calls.push({ url, options })
			return { ok: true, status: 200, json: async () => ({ success: true, code: 0, data: {} }) }
		},
	})
	const signal = new AbortController().signal
	await assert.rejects(api.requestHealth('status', {}, '', signal), api.NoAccess)
	assert.equal(calls.length, 0)
	for (const action of [
		'status',
		'mailbox',
		'check',
		'sync',
		'event',
		'resume',
		'outreach_preview',
		'outreach_dispatch',
		'amanda_status',
		'amanda_groups',
		'amanda_limit',
		'amanda_preview',
		'amanda_schedule',
		'amanda_dispatch',
	]) {
		await api.requestHealth(action, {}, 'synthetic', signal)
		const { url, options } = calls.at(-1)
		assert.equal(
			url,
			'/api/okwhip/v1/sourcing/batches/mail_' +
				(action.startsWith('outreach_') || action.startsWith('amanda_')
					? action
					: 'health_' + action)
		)
		assert.equal(options.method, 'POST')
		assert.equal(options.headers['X-Okwhip-Login'], '1')
		assert.equal(options.headers.Authorization, 'Bearer synthetic')
		assert.equal(options.credentials, 'same-origin')
		assert.equal(options.mode, 'same-origin')
		assert.equal(options.referrerPolicy, 'strict-origin')
		assert.equal(options.redirect, 'error')
		assert.equal(options.cache, 'no-store')
	}
})

test('unknown responses and missing denominators never become successful delivery statistics', () => {
	assert.throws(() => health.readHealth({ ...status, rows: [{ ...row, sent_today: undefined }] }))
	assert.throws(() => health.readHealth({ ...status, rows: [{ ...row, line: 'other' }] }))
	assert.equal(health.percent(1, 0), '—')
	assert.equal(health.percent(0, 50), '0%')
	assert.equal(health.percent(2, 50), '4%')
	assert.equal(health.percent(1, 32), '3.13%')
})

test('mailbox credentials are write-only, activation is explicit and only two dedicated identities are allowed', () => {
	const malicious = { ...sender, password: 'must-not-hydrate', credential: 'no' }
	assert.equal(health.newMailbox(malicious).password, '')
	assert.equal(
		'password' in health.readHealth({ ...status, mailboxes: [malicious] }).mailboxes[0],
		false
	)
	const form = health.newMailbox()
	assert.equal(form.active, false)
	assert.deepEqual([...form.limits], sender.limits)
	const input = { ...sender, password: 'abcd efgh ijkl mnop', admin_password: 'synthetic' }
	assert.ok(health.mailboxError({ ...input, admin_password: '' }, [], ''))
	assert.equal(health.mailboxError(input, [], ''), '')
	assert.ok(health.mailboxError({ ...input, password: '' }, [], ''))
	assert.equal(health.mailboxError({ ...input, password: '' }, [sender], sender.email), '')
	assert.ok(health.mailboxError(input, [sender], ''))
	assert.ok(health.mailboxError(input, [{ email: 'one' }, { email: 'two' }], ''))
	for (const value of [null, -1, 1.5, 51]) {
		assert.ok(health.mailboxError({ ...input, limits: [5, 10, 15, 25, value] }, [], ''))
	}
	for (const email of [
		'one@okwhipwholesale.com',
		'admin@okwhiptrade.com',
		'user@okwhiptrade.com.evil',
	]) {
		assert.ok(health.mailboxError({ ...input, email }, [], ''))
	}
})

const ali = { ...sender, provider: 'aliyun' }
const mailStatus = { ...status, mailboxes: [ali], alimail_enabled: true }

test('new identities default to locked AliMail, while legacy mailboxes remain on Google', async () => {
	assert.equal(health.newMailbox().provider, 'aliyun')
	assert.equal(health.newMailbox(sender).provider, 'gmail')
	assert.equal(health.readHealth(status).mailboxes[0].provider, 'gmail')
	assert.equal(health.readHealth(status).alimail_enabled, false)
	for (const unsupported of [
		{ ...ali, provider: 'unknown' },
		{ ...ali, active: true },
	])
		assert.throws(() => health.readHealth({ ...status, mailboxes: [unsupported] }))
	const data = { ...ali, password: 'abcd #fGh X123 42.-', admin_password: 'synthetic' }
	assert.equal(health.mailboxError(data, [], ''), '')
	assert.equal(health.mailboxError({ ...data, password: '' }, [ali], ali.email), '')
	for (const password of [
		'',
		'x'.repeat(15),
		'x'.repeat(17),
		'x'.repeat(15) + '\n',
		'a '.repeat(8),
	])
		assert.ok(health.mailboxError({ ...data, password }, [], ''))
	assert.ok(health.mailboxError({ ...data, provider: 'gmail' }, [], ''))
	assert.ok(health.mailboxError(data, [sender], sender.email))
	assert.ok(health.mailboxError({ ...data, active: true }, [], ''))
})

test('switching providers discards both passwords and schedule consent, saving AliMail cannot enable sending', async () => {
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return calls.length ? mailStatus : { ...status, mailboxes: [] }
		calls.push([action, payload])
	})
	await page.refresh()
	page.openBox()
	page.selectProvider('gmail')
	const form = page.boxForm.value
	Object.assign(form, sender, { password: 'discard', admin_password: 'discard', active: true })
	page.selectProvider('aliyun')
	assert.equal(form.password, '')
	assert.equal(form.admin_password, '')
	assert.equal(form.active, false)
	Object.assign(form, { password: 'abCd#fGhX12342.-', admin_password: 'synthetic', active: true })
	await page.saveBox()
	assert.equal(calls.length, 0)
	form.active = false
	const saving = page.saveBox()
	assert.equal(form.password, '')
	assert.equal(form.admin_password, '')
	await saving
	assert.equal(calls.length, 1)
	assert.equal(calls[0][0], 'mailbox')
	assert.equal(calls[0][1].provider, 'aliyun')
	assert.equal(calls[0][1].active, false)
	assert.equal(page.dialog.value, 'boxes')
	page.openBox(page.status.value.mailboxes[0])
	page.selectProvider('gmail')
	assert.equal(page.boxForm.value.provider, 'aliyun')
	assert.equal(page.boxForm.value.password, '')
})

test('AliMail actions only operate on an explicitly selected saved mailbox via secure enabled access', async () => {
	for (const [props, secure] of [
		[mailStatus, false],
		[{ ...mailStatus, key_ready: false }, true],
		[{ ...mailStatus, alimail_enabled: 'true' }, true],
		[{ ...mailStatus, mailboxes: [sender] }, true],
		[{ ...mailStatus, mailboxes: [] }, true],
	]) {
		const calls = []
		const page = await mount(async action => {
			calls.push(action)
			return props
		}, secure)
		await page.refresh()
		page.openBoxes()
		await page.useMailbox('check', ali.email)
		await page.useMailbox('sync', ali.email)
		assert.deepEqual(calls, ['status'])
	}
})

test('connection probe and reply sync send only mailbox address, preserve lock and refresh receipt timestamps', async () => {
	const calls = []
	const matched = { ...pendingWorkspace, state: 'accepted', replied_at: 0 }
	const page = await mount(async (action, payload) => {
		calls.push([action, JSON.parse(JSON.stringify(payload))])
		if (action === 'status') return { ...mailStatus, recent: [matched] }
		if (action === 'check') return { smtp_ok: false, imap_ok: true, error: 'discard' }
		matched.replied_at = 123459
		return { scanned: 50, matched: 1, body: 'discard' }
	})
	await page.refresh()
	await page.useMailbox('check', ali.email)
	page.openBoxes()
	await page.useMailbox('sync', 'other@okwhiptrade.com')
	await page.useMailbox('outreach_dispatch', ali.email)
	await Promise.all([page.useMailbox('check', ali.email), page.useMailbox('check', ali.email)])
	assert.equal(page.operation.value.result.ok, false)
	assert.match(page.operation.value.result.message, /发信连接未通过，收信连接正常/)
	assert.doesNotMatch(JSON.stringify(page.operation.value), /discard/)
	await page.useMailbox('sync', ali.email)
	assert.deepEqual(calls, [
		['status', {}],
		['check', { email: ali.email }],
		['sync', { email: ali.email }],
		['status', {}],
	])
	assert.match(page.operation.value.result.message, /50 封.*新增 1/)
	assert.doesNotMatch(JSON.stringify(page.operation.value), /discard/)
	assert.equal(page.status.value.recent[0].replied_at, matched.replied_at)
	assert.equal(page.status.value.mailboxes[0].active, false)
	page.close()
	assert.equal(page.operation.value, null)
})

test('unknown connection, sync and receipt values never present successes or expose provider errors', async () => {
	for (const result of [null, { smtp_ok: true }, { smtp_ok: 'true', imap_ok: true }])
		assert.throws(() => health.mailboxResult('check', result))
	for (const matched of [-1, 0.5, '1', 51, undefined])
		assert.throws(() => health.mailboxResult('sync', { scanned: 50, matched }))
	assert.throws(() => health.mailboxResult('sync', { scanned: 51, matched: 0 }))
	assert.throws(() =>
		health.readHealth({ ...status, recent: [{ ...pendingWorkspace, replied_at: -1 }] })
	)
	const page = await mount(async action => {
		if (action === 'status') return mailStatus
		if (action === 'sync') throw new health.NoAccess()
		throw new Error('sensitive provider error')
	})
	await page.refresh()
	page.openBoxes()
	await page.useMailbox('check', ali.email)
	assert.ok(page.formError.value)
	assert.doesNotMatch(page.formError.value, /sensitive/)
	await page.useMailbox('sync', ali.email)
	assert.equal(page.hidden.value, true)
	assert.equal(page.operation.value, null)
})

test('a denied status hides controls and a missing key or insecure context disables credential entry', async () => {
	const denied = await mount(async () => {
		throw new health.NoAccess()
	})
	await denied.refresh()
	denied.openBoxes()
	assert.equal(denied.hidden.value, true)
	assert.equal(denied.dialog.value, null)
	for (const secure of [true, false]) {
		const gated = await mount(async () => ({ ...status, key_ready: !secure }), secure)
		await gated.refresh()
		gated.openBoxes()
		gated.openBox()
		assert.equal(gated.dialog.value, 'boxes')
		assert.equal(gated.canEdit.value, false)
	}
})

test('saving clears password before awaiting the response and never echoes a provider error', async () => {
	const page = await mount(async action => {
		if (action === 'status') return status
		throw new Error('sensitive response')
	})
	await page.refresh()
	page.openBox(sender)
	page.boxForm.value.password = 'abcd efgh ijkl mnop'
	page.boxForm.value.admin_password = 'synthetic'
	const pending = page.saveBox()
	assert.equal(page.boxForm.value.admin_password, '')
	assert.equal(page.boxForm.value.password, '')
	await pending
	assert.ok(page.formError.value)
	assert.doesNotMatch(page.formError.value, /sensitive response/)
	page.boxForm.value.password = 'draft'
	page.close()
	assert.equal(page.boxForm.value.password, '')
})

test('resume requires an explicit confirmation for the displayed hold; events send only the specified receipt', async () => {
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return status
		calls.push([action, JSON.parse(JSON.stringify(payload))])
	})
	await page.refresh()
	page.openResume(page.status.value.rows[0])
	assert.equal(calls.length, 0)
	await page.resume()
	assert.deepEqual(calls[0], [
		'resume',
		{ line: 'resend', mailbox: '', reason: 'complaint', pause_version: '12.0' },
	])
	page.openEvent()
	await page.recordEvent()
	assert.equal(calls.length, 1)
	page.feedback.value = {
		line: 'outreach',
		reference: 'fixture-1',
		kind: 'unsubscribe',
		note: 'discard',
	}
	await page.recordEvent()
	assert.deepEqual(calls[1], [
		'event',
		{ line: 'outreach', reference: 'fixture-1', kind: 'unsubscribe', note: '' },
	])
	assert.equal(page.dialog.value, null)
})

test('a bounce warning cannot open resume or hide an independent hold', async () => {
	const warning = '硬退信率超过 2%，请核对收件地址。'
	const mailbox = { ...row, line: 'outreach', mailbox: 'amanda@okwhiptrade.com', paused: '' }
	const actions = []
	const page = await mount(async action => {
		actions.push(action)
		return { ...status, rows: [{ ...mailbox, bounce_warning: warning }] }
	})
	await page.refresh()
	const current = page.status.value.rows[0]
	assert.equal(current.bounce_warning, warning)
	page.openResume(current)
	assert.equal(page.dialog.value, null)
	await page.resume()
	assert.deepEqual(actions, ['status'])
	for (const bounce_warning of [warning, undefined, { broken: true }]) {
		const auth = { ...mailbox, paused: 'SMTP 认证失败', bounce_warning }
		const [checked] = health.readHealth({ ...status, rows: [auth] }).rows
		assert.equal(checked.bounce_warning, typeof bounce_warning === 'string' ? warning : undefined)
		assert.equal(page.authHold(checked), true)
	}
})

test('only complete pause versions can be acknowledged, without rounding either ID', async () => {
	let version
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return { ...status, rows: [{ ...row, pause_version: version }] }
		calls.push(payload.pause_version)
	})
	for (version of [undefined, null, 12.35, '', '0.0', '12', '12.', '0.-3', '1.2.3', '12.0 ']) {
		await page.refresh()
		assert.equal(page.status.value.rows[0].pause_version, undefined)
		page.openResume(page.status.value.rows[0])
		assert.equal(page.dialog.value, null)
		assert.match(page.failure.value, /刷新/)
		await page.resume()
	}
	assert.equal(calls.length, 0)
	const versions = ['12.0', '0.35', '12.35', '9223372036854775807.9007199254740993']
	for (version of versions) {
		await page.refresh()
		page.openResume(page.status.value.rows[0])
		await page.resume()
	}
	assert.deepEqual(calls, versions)
})

test('a new complaint with the same reason invalidates the old confirmation and requires refresh', async () => {
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return status
		calls.push(payload.pause_version)
		throw new Error('stale confirmation')
	})
	await page.refresh()
	page.openResume(page.status.value.rows[0])
	page.status.value.rows[0].pause_version = '13.0'
	await page.resume()
	assert.equal(calls.length, 0)
	assert.match(page.failure.value, /刷新/)
	await page.refresh()
	page.openResume(page.status.value.rows[0])
	await page.resume()
	assert.equal(page.dialog.value, null)
	assert.equal(page.status.value, null)
	assert.match(page.failure.value, /刷新/)
	await page.resume()
	assert.deepEqual(calls, ['12.0'])
})

const preview = {
	state: 'preview',
	reference: '',
	mailbox: sender.email,
	name: sender.name,
	company: 'Fixture Only',
	postal_address: 'Synthetic Only 100',
	fingerprint: 'fixture',
	step: 1,
	daily_limit: 5,
	expires_at: Math.floor(Date.now() / 1000) + 300,
}
async function review(requestHealth) {
	const page = await componentAt(
		'overview/components/OutreachReview.vue',
		{ status: { ...status, mailboxes: [{ ...sender, active: true }] }, disabled: false },
		{
			'@/store': { useUserStore: () => ({ isLogin: true, login: { token: 'synthetic' } }) },
			'../mail-health': { ...health, requestHealth },
		},
		{
			window: { location: { protocol: 'https:' }, isSecureContext: true, setTimeout, clearTimeout },
			AbortController,
		}
	)
	page.visible.value = true
	Object.assign(page.draft.value.candidate, {
		email: 'buyer@fixture.invalid',
		state: 'CA',
		category: 'Kitchen',
		source_url: 'https://fixture.invalid/',
	})
	page.draft.value.candidate.verified = true
	page.draft.value.subject = 'Approved draft'
	page.draft.value.body = 'Synthetic body'
	return page
}

test('review requires an exact verified source, current preview and separate confirmation', async () => {
	const calls = []
	const page = await review(async (action, payload) => {
		calls.push([action, JSON.parse(JSON.stringify(payload))])
		return action === 'outreach_preview' ? preview : { state: 'accepted', reference: 'synthetic-1' }
	})
	await page.submit(true)
	assert.equal(calls.length, 0)
	await page.submit(false)
	assert.equal(calls[0][1].candidate.basis, 'public_business_contact')
	assert.equal(calls[0][1].confirmed, false)
	assert.equal(calls[0][1].fingerprint, '')
	await page.submit(true)
	assert.equal(calls.length, 1)
	page.confirmed.value = true
	page.draft.value.body = 'Updated draft'
	assert.equal(page.preview.value, null)
	assert.equal(page.confirmed.value, false)
	await page.submit(false)
	page.draft.value.candidate.source_url = 'https://fixture.invalid/test'
	assert.equal(page.draft.value.candidate.verified, false)
	await page.submit(false)
	assert.equal(calls.length, 2)
	page.draft.value.candidate.verified = true
	await page.submit(false)
	page.confirmed.value = true
	await Promise.all([page.submit(true), page.submit(true)])
	assert.equal(calls.length, 4)
	assert.deepEqual(calls[3], [
		'outreach_dispatch',
		{ ...calls[2][1], fingerprint: preview.fingerprint, confirmed: true },
	])
	assert.equal(page.receipt.value.state, 'accepted')
})

test('expired, refused and uncertain dispatches never retry', async () => {
	const expired = await review(async () => ({ ...preview, expires_at: 1 }))
	await expired.submit(false)
	assert.equal(expired.preview.value, null)
	for (const [error, state] of [
		[new Error('network'), 'unknown'],
		[new health.ReviewRefused('storage', { state: 'unknown', reference: 'pending-1' }), 'unknown'],
		[
			new health.ReviewRefused('declined', { state: 'rejected', reference: 'rejected-1' }),
			'rejected',
		],
	]) {
		let dispatches = 0
		const page = await review(async action => {
			if (action === 'outreach_preview') return preview
			dispatches++
			throw error
		})
		await page.submit(false)
		page.confirmed.value = true
		await page.submit(true)
		assert.equal(page.receipt.value.state, state)
		await page.submit(true)
		assert.equal(dispatches, 1)
	}
})

test('recent receipts remain admin-local, unresolved attempts cannot be selected or submitted', async () => {
	const receipt = {
		line: 'outreach',
		reference: 'fixture-1',
		mailbox: sender.email,
		recipient: 'buyer@example.invalid',
		state: 'accepted',
		sent_at: 123456,
	}
	const unknown = { ...receipt, reference: 'fixture-2', state: 'unknown', sent_at: 0 }
	const recent = [{ ...receipt, credential: 'not part of receipt' }, unknown]
	assert.equal(health.readHealth(status).recent.length, 0)
	assert.equal(health.readHealth({ ...status, recent: Array(21).fill(receipt) }).recent.length, 20)
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return { ...status, recent }
		calls.push(JSON.parse(JSON.stringify(payload)))
	})
	await page.refresh()
	assert.equal('credential' in page.status.value.recent[0], false)
	page.openEvent()
	page.pickReceipt(unknown)
	assert.equal(page.feedback.value.reference, '')
	page.feedback.value = {
		line: 'outreach',
		reference: unknown.reference,
		note: 'old',
		kind: 'complaint',
	}
	await page.recordEvent()
	assert.equal(calls.length, 0)
	page.pickReceipt(receipt)
	assert.equal(page.feedback.value.reference, receipt.reference)
	assert.equal(page.feedback.value.note, '')
	await page.recordEvent()
	assert.deepEqual(calls, [{ line: 'outreach', reference: 'fixture-1', kind: 'reply', note: '' }])
	page.clearSession()
	assert.equal(page.status.value, null)
})

test('a lost dispatch response preserves the reference from the reviewed preview', async () => {
	const page = await review(async action => {
		if (action === 'outreach_preview') return { ...preview, reference: 'test-preflight-reference' }
		throw new Error('connection interrupted')
	})
	await page.submit(false)
	page.confirmed.value = true
	await page.submit(true)
	assert.equal(page.receipt.value.state, 'unknown')
	assert.equal(page.receipt.value.reference, 'test-preflight-reference')
})

const pendingWorkspace = {
	line: 'outreach',
	reference: 'ws-001',
	mailbox: sender.email,
	recipient: 'buyer@example.invalid',
	state: 'unknown',
	sent_at: 123456,
}
const pendingResend = {
	line: 'resend',
	reference: 'rs-001',
	mailbox: '',
	recipient: '',
	state: 'complaint',
	sent_at: 123456,
}

test('pending receipts have provider-specific actions and never accept a cross-provider decision', () => {
	assert.equal(health.readHealth(status).pending.length, 0)
	assert.throws(() => health.readHealth({ ...status, pending: 'invalid' }))
	const pending = [{ ...pendingWorkspace, password: 'discard' }, pendingResend]
	assert.equal('password' in health.readHealth({ ...status, pending }).pending[0], false)
	for (const item of [
		{ ...pendingWorkspace, state: 'accepted' },
		{ ...pendingWorkspace, state: 'complaint' },
		{ ...pendingWorkspace, mailbox: '' },
		{ ...pendingResend, reference: '' },
		{ ...pendingResend, recipient: pendingWorkspace.recipient },
		{ ...pendingResend, state: 'sending' },
	]) {
		assert.equal(health.reviewActions(item).length, 0)
	}
})

test('each pending decision requires a separate confirmation and only posts a receipt event once', async () => {
	const calls = []
	let item
	const page = await mount(async (action, payload) => {
		if (action === 'status') return { ...status, pending: [item] }
		calls.push([action, JSON.parse(JSON.stringify(payload))])
	})
	for (const [receipt, kind] of [
		[pendingWorkspace, 'verified_sent'],
		[{ ...pendingWorkspace, state: 'sending' }, 'verified_unsent'],
		[pendingResend, 'reviewed_complaint'],
		[{ ...pendingResend, state: 'hard_bounce' }, 'reviewed_hard_bounce'],
		[{ ...pendingResend, state: 'soft_bounce' }, 'reviewed_soft_bounce'],
	]) {
		item = receipt
		await page.refresh()
		page.openPending()
		const displayed = page.status.value.pending[0]
		page.prepareReview(displayed, kind)
		assert.equal(page.confirmed.value, false)
		assert.equal(page.checking.value.kind, kind)
		await page.confirmReview()
		page.close()
		assert.equal(page.checking.value, null)
		assert.equal(calls.length, 0)
		page.openPending()
		page.prepareReview(displayed, kind)
		page.confirmed.value = true
		await Promise.all([page.confirmReview(), page.confirmReview()])
		assert.deepEqual(calls.splice(0), [
			['event', { line: item.line, reference: item.reference, kind, note: '' }],
		])
		assert.equal(page.dialog.value, null)
		assert.equal(page.confirmed.value, false)
	}
})

test('pending decisions cannot use the ordinary feedback form, survive changed data or retry after disconnect', async () => {
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return { ...status, pending: [pendingWorkspace] }
		calls.push(payload.kind)
		throw new Error('network')
	})
	await page.refresh()
	page.openEvent()
	page.feedback.value = { line: 'outreach', reference: 'ws-001', kind: 'reply', note: '' }
	await page.recordEvent()
	page.feedback.value = { line: 'outreach', reference: 'ws-002', kind: 'verified_sent', note: '' }
	await page.recordEvent()
	page.close()
	page.openPending()
	const item = page.status.value.pending[0]
	page.prepareReview(item, 'reviewed_complaint')
	assert.equal(page.checking.value, null)
	page.prepareReview(item, 'verified_sent')
	page.confirmed.value = true
	item.state = 'accepted'
	await page.confirmReview()
	assert.match(page.failure.value, /刷新/)
	assert.equal(calls.length, 0)
	await page.refresh()
	page.openPending()
	page.prepareReview(page.status.value.pending[0], 'verified_sent')
	page.confirmed.value = true
	await page.confirmReview()
	await page.confirmReview()
	assert.deepEqual(calls, ['verified_sent'])
	assert.equal(page.status.value, null)
	assert.match(page.failure.value, /刷新/)
})

test('SMTP authentication holds require fresh credentials and explicit reactivation instead of a generic resume', async () => {
	const failed = {
		...row,
		line: 'outreach',
		mailbox: sender.email,
		paused: 'SMTP 认证失败，请更新凭据并重新启用',
		pause_version: undefined,
	}
	const calls = []
	const page = await mount(async (action, payload) => {
		if (action === 'status') return { ...status, rows: [failed] }
		calls.push(action)
		assert.equal(payload.active, true)
		assert.ok(payload.admin_password)
		assert.ok(payload.password)
	})
	await page.refresh()
	page.openResume(failed)
	assert.equal(page.dialog.value, 'mailbox')
	await page.resume()
	page.boxForm.value.admin_password = 'synthetic'
	await page.saveBox()
	page.boxForm.value.active = true
	await page.saveBox()
	assert.equal(calls.length, 0)
	page.boxForm.value.password = 'abcd efgh ijkl mnop'
	await page.saveBox()
	assert.deepEqual(calls, ['mailbox'])
})

test('Amanda retries safe reads once and never replays writes or send attempts', async () => {
	const source = await readFile(
		new URL('../src/views/overview/mail-health.ts', import.meta.url),
		'utf8'
	)
	const js = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	let calls = 0
	let status = 503
	let code = 0
	const api = {}
	runInNewContext(js, {
		exports: api,
		TypeError,
		setTimeout: fn => fn(),
		fetch: async () => {
			calls++
			if (!status) throw new TypeError()
			return { ok: status === 200, status, json: async () => ({ success: false, code }) }
		},
	})
	async function failed(action, op, times, expectedCode) {
		calls = 0
		const signal = new AbortController().signal
		await assert.rejects(api.requestHealth(action, { action: op }, 'synthetic', signal), err =>
			expectedCode
				? err instanceof api.NoAccess && err.status === expectedCode
				: !(err instanceof api.NoAccess)
		)
		assert.equal(calls, times, action)
	}
	for (status of [0, 502, 503, 504]) {
		await failed('amanda_status', undefined, 2)
		await failed('amanda_groups', 'shortcuts', 2)
		await failed('amanda_schedule', 'create', 1)
		await failed('amanda_schedule', 'cancel', 1)
		for (const action of ['amanda_compose_draft', 'amanda_batch_draft']) {
			await failed(action, 'get', 2)
			await failed(action, 'save', 1)
		}
		for (const action of [
			'amanda_dispatch',
			'amanda_reply_dispatch',
			'outreach_dispatch',
			'amanda_preview',
			'amanda_groups',
			'amanda_limit',
			'amanda_preferences',
			'amanda_inbox',
			'sync',
		]) {
			await failed(action, 'update', 1)
		}
	}
	for (code of [401, 403, 404]) {
		status = code
		await failed('amanda_status', undefined, 1, code)
		status = 200
		await failed('amanda_status', undefined, 1, code)
	}
})

test('each paced status read makes one fetch, classifying only temporary transport failures', async () => {
	const source = await readFile(new URL('../src/views/overview/mail-health.ts', import.meta.url), 'utf8')
	const js = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const api = {}
	let calls = 0
	let problem
	runInNewContext(js, {
		exports: api,
		TypeError,
		setTimeout: fn => fn(),
		fetch: async () => {
			calls++
			if (problem === 'offline') throw new TypeError('Network failure')
			if (typeof problem === 'number') return { ok: false, status: problem }
			return {
				ok: true, status: 200,
				json: async () => {
					if (problem === 'interrupted body') throw new TypeError('Connection lost')
					if (problem === 'not JSON') throw new SyntaxError('Bad response')
					return { success: false, code: 1006 }
				},
			}
		},
	})
	const signal = new AbortController().signal
	const temporary = ['offline', 'interrupted body', 408, 500, 502, 503, 504, 520, 521, 522, 523, 524]
	for (problem of [...temporary, 400, 401, 403, 404, 429, 'not JSON', 'refused']) {
		calls = 0
		await assert.rejects(
			api.requestHealth('amanda_status', { review_id: 0 }, 'fixture', signal, 'paced-status'),
			err => (err instanceof api.StatusReadUnavailable) === temporary.includes(problem)
		)
		assert.equal(calls, 1, String(problem))
	}
	problem = 503
	for (const action of ['amanda_dispatch', 'amanda_batch_draft', 'amanda_schedule']) {
		calls = 0
		await assert.rejects(
			api.requestHealth(action, { action: 'mark' }, 'fixture', signal, 'paced-status'),
			err => !(err instanceof api.StatusReadUnavailable)
		)
		assert.equal(calls, 1, action)
	}
})

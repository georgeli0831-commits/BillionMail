import test from 'node:test'
import assert from 'node:assert/strict'
import { RECIPIENT_LIMIT } from '../src/views/market/task/sheet-recipients.ts'
import { nextTick, reactive } from 'vue'
import * as vue from 'vue'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const helpers = await moduleAt('market/task/amanda.ts', {})
const recipients = ['a@example.invalid', 'b@example.invalid', 'c@example.invalid']
const settings = {
	sender: 'amanda@okwhiptrade.com',
	reply_to: 'amanda@okwhiptrade.com',
	display_name: 'Amanda | OK Whip',
	company: 'Fixture Co',
	postal_address: 'Fixture address',
	enabled: true,
	block_reason: '',
	daily_limit: 5,
	remaining: 3,
	receipts: [],
}
const receipt = (recipient, state = 'accepted', n = 1) => ({
	recipient,
	state,
	reference: 'ws-' + String(n).padStart(32, '0'),
})
function prepare(input, extra = {}) {
	const expires_at = Math.floor(Date.now() / 1000) + 600
	return {
		...settings,
		...input,
		footer: 'Fixture Co · Fixture address · Unsubscribe',
		expires_at,
		fingerprint: expires_at + '.' + 'a'.repeat(64),
		...extra,
	}
}

async function mount({ status = {}, preview, dispatch, limit, otherCampaign = false } = {}) {
	const calls = []
	const requestHealth = async (action, input, token, signal) => {
		assert.equal(token, 'fixture')
		assert.equal(signal.aborted, false)
		calls.push({ action, input: JSON.parse(JSON.stringify(input)) })
		if (action === 'amanda_status') return { ...settings, ...status }
		if (action === 'amanda_limit') return limit(input)
		if (action === 'amanda_preview') return preview ? preview(input) : prepare(input, status)
		if (action === 'amanda_dispatch')
			return dispatch
				? dispatch(input)
				: receipt(input.recipients[input.index], 'accepted', input.index + 1)
		throw new Error('Unexpected route')
	}
	const props = reactive({
		reviewId: 8,
		expectedRecipients: [...recipients],
		disabled: false,
		otherCampaign,
	})
	let unmount
	const busy = []
	const page = await componentAt(
		'market/task/components/AmandaCompose.vue',
		props,
		{
			vue: {
				...vue,
				onMounted() {},
				onUnmounted(fn) {
					unmount = fn
				},
			},
			'@/store': { useUserStore: () => ({ isLogin: true, login: { token: 'fixture' } }) },
			'@/views/overview/mail-health': { ...health, requestHealth },
			'../amanda': helpers,
			'../sheet-recipients': { RECIPIENT_LIMIT },
		},
		{
			window: { setTimeout, clearTimeout },
			AbortController,
			TextEncoder,
		},
		{
			expose() {},
			emit(name, value) {
				if (name === 'busy') busy.push(value)
			},
		}
	)
	await page.refresh()
	page.body.value = '  Requested\r\ninformation.  '
	page.subject.value = '  Requested specifications  '
	page.selected.value = [...recipients]
	return {
		page,
		props,
		busy,
		calls,
		unmount,
		dispatches: () => calls.filter(item => item.action === 'amanda_dispatch'),
	}
}
async function review(page) {
	page.requested.value = true
	await page.preview()
	assert.ok(page.prepared.value)
	page.approved.value = true
	page.confirm()
}

test('a direct Amanda review requires specific purpose, preview, approval, then a separate final action', async () => {
	const { page, busy, calls, dispatches } = await mount()
	await page.preview()
	assert.deepEqual(calls, [{ action: 'amanda_status', input: { review_id: 8 } }])
	page.requested.value = true
	page.selected.value = [recipients[2], recipients[0]]
	assert.equal(page.requested.value, false)
	page.requested.value = true
	await page.preview()
	assert.equal(page.locked.value, true)
	assert.equal(busy.at(-1), true)
	page.confirm()
	await page.send()
	assert.equal(page.confirming.value, false)
	page.approved.value = true
	await page.send()
	assert.equal(dispatches().length, 0)
	page.confirm()
	assert.equal(dispatches().length, 0)
	await Promise.all([page.send(), page.send()])
	assert.deepEqual(
		calls.map(row => row.action),
		['amanda_status', 'amanda_preview', 'amanda_dispatch', 'amanda_dispatch']
	)
	assert.deepEqual(calls[1].input, {
		review_id: 8,
		recipients: [recipients[2], recipients[0]],
		requested: true,
		subject: 'Requested specifications',
		body: 'Requested\ninformation.',
	})
	for (const [index, row] of dispatches().entries()) {
		assert.equal(row.input.index, index)
		assert.equal(row.input.confirmed, true)
		assert.match(row.input.fingerprint, /^\d{10}\.[a-f0-9]{64}$/)
		assert.deepEqual(row.input.recipients, calls[1].input.recipients)
	}
	assert.equal(page.attempts.value.length, 2)
	assert.equal(page.needsRefresh.value, true)
	assert.equal(busy.at(-1), false)
	assert.equal(page.prepared.value, null)
	await page.send()
	await page.refresh()
	assert.equal(dispatches().length, 2)
	assert.equal(page.selected.value.length, 0)
	assert.deepEqual([...page.withinLimit.value], [recipients[1]])
})

test('disabled or over quota replies remain previewable but cannot dispatch', async () => {
	for (const status of [
		{ enabled: false },
		{ block_reason: '客户发送未开放' },
		{ remaining: 2 },
		{ company: '' },
		{ postal_address: '' },
	]) {
		const { page, dispatches } = await mount({ status })
		await review(page)
		assert.ok(page.reason.value)
		await page.send()
		assert.equal(dispatches().length, 0)
	}
	const { page } = await mount({ status: { remaining: 1, receipts: [receipt(recipients[0])] } })
	assert.deepEqual([...page.withinLimit.value], [recipients[1]])
	page.requested.value = true
	assert.equal(page.canPreview.value, false)
})

test('a different sender, reply mailbox, entity, exact addresses or content, stale or malformed preview never reaches confirmation', async () => {
	for (const replacement of [
		{ sender: 'wrong@example.invalid' },
		{ reply_to: 'wrong@example.invalid' },
		{ display_name: 'Wrong' },
		{ review_id: 9 },
		{ recipients: [...recipients].reverse() },
		{ recipients: [recipients[0]] },
		{ subject: 'other' },
		{ body: 'other' },
		{ company: 'Different' },
		{ postal_address: 'Different' },
		{ footer: '' },
		{ expires_at: 3 },
		{ fingerprint: 'expired' },
		{ receipts: [receipt(recipients[2])] },
	]) {
		const { page, calls } = await mount({ preview: input => prepare(input, replacement) })
		page.requested.value = true
		await page.preview()
		assert.equal(page.prepared.value, null)
		assert.ok(page.message.value)
		assert.equal(calls.length, 2)
	}
})
test('only new eligible addresses and a valid body can be reviewed', async () => {
	const { page, props } = await mount()
	for (const value of [[], [recipients[0], recipients[0]], ['new@example.invalid']]) {
		page.selected.value = value
		page.requested.value = true
		assert.equal(page.canPreview.value, false)
	}
	page.selected.value = [...recipients]
	page.requested.value = true
	page.body.value = '备'.repeat(10667)
	assert.equal(page.canPreview.value, false)
	page.body.value = 'a'.repeat(32000)
	assert.equal(page.canPreview.value, true)
	page.subject.value = 's'.repeat(161)
	assert.equal(page.canPreview.value, false)
	page.subject.value = 's'.repeat(160)
	assert.equal(page.canPreview.value, true)
	props.otherCampaign = true
	assert.equal(page.canPreview.value, false)
	await nextTick()
	assert.equal(page.requested.value, false)
})
test('changes on the final screen invalidate approval', async () => {
	for (const change of [
		page => {
			page.subject.value = 'changed'
		},
		page => {
			page.prepared.value.expires_at = 1
		},
		page => {
			page.selected.value = [...recipients].reverse()
		},
		(page, props) => {
			props.reviewId = 9
		},
		(page, props) => {
			props.disabled = true
		},
	]) {
		const { page, props, dispatches } = await mount()
		await review(page)
		change(page, props)
		await page.send()
		assert.equal(dispatches().length, 0)
	}
})
test('a rejected, pending, unknown, malformed, or missing reply stops serial delivery and requires manual verification', async () => {
	for (const reply of [
		() => receipt(recipients[1], 'rejected'),
		() => receipt(recipients[1], 'unknown'),
		() => receipt(recipients[1], 'sending'),
		() => receipt(recipients[0]),
		() => ({ recipient: recipients[1], state: 'accepted' }),
		() => {
			throw new Error('network unavailable')
		},
	]) {
		const { page, dispatches } = await mount({
			dispatch: input => (input.index === 0 ? receipt(recipients[0]) : reply()),
		})
		await review(page)
		await page.send()
		await page.send()
		assert.equal(dispatches().length, 2)
		assert.equal(page.attempts.value.length, 2)
		assert.match(page.message.value, /未提交 1 封/)
		assert.equal(page.needsRefresh.value, true)
		await page.refresh()
		assert.equal(page.blocked.value.has(recipients[1]), true)
		assert.equal(dispatches().length, 2)
	}
})

test('stop, leaving the form or changing review prevents subsequent requests while a reply is pending', async () => {
	for (const stop of [
		({ page }) => {
			page.stopping.value = true
		},
		({ props }) => {
			props.disabled = true
		},
		({ props }) => {
			props.reviewId = 0
		},
		({ unmount }) => unmount(),
	]) {
		const pending = Promise.withResolvers()
		const mounted = await mount({ dispatch: () => pending.promise })
		const { page, dispatches } = mounted
		await review(page)
		const sending = page.send()
		assert.equal(page.stage.value, 'sending')
		assert.equal(dispatches().length, 1)
		stop(mounted)
		pending.resolve(receipt(recipients[0]))
		await sending
		assert.equal(dispatches().length, 1)
	}
})

test('both bulk links open Amanda without fetching marketing settings, even when Resend is down', async () => {
	for (const mode of ['bulk', 'amanda']) {
		let mounted
		let loads = 0
		const page = await componentAt(
			'market/task/components/HttpsCompose.vue',
			{},
			{
				vue: {
					...vue,
					onMounted(fn) {
						mounted = fn
					},
				},
				'vue-router': { useRoute: () => ({ query: { mode } }), useRouter: () => ({}) },
				'@/api/modules/mail-provider': {
					getMailProviderSettings() {
						loads++
						throw new Error('offline')
					},
				},
				'@/api/modules/ab-mail-experiment': {},
				'@/api/modules/market/task': {},
				'@/api/modules/market/template': {},
				'@/store': { useGlobalStore: () => ({}) },
				'../compose-defaults': {},
				'./BulkComposer.vue': {},
				'./BatchTestCompose.vue': {},
				'./ABMailExperiment.vue': {},
			}
		)
		mounted()
		assert.equal(page.mode.value, 'amanda')
		assert.equal(loads, 0)
		page.amandaBusy.value = true
		assert.equal(page.canLeave(), false)
		page.amandaBusy.value = false
		assert.equal(page.canLeave(), true)
		page.mode.value = 'bulk'
		await nextTick()
		assert.equal(loads, 1)
		assert.ok(page.loadError.value)
		page.mode.value = 'amanda'
		await nextTick()
		assert.equal(loads, 1)
		assert.equal(page.mode.value, 'amanda')
	}
})

test('only the owner may open settings and older responses stay read-only', async () => {
	for (const status of [
		{},
		{ can_set_limit: false, custom_limit: 5 },
		{ can_set_limit: true },
		{ custom_limit: 0 },
	]) {
		const { page, calls } = await mount({ status })
		assert.equal(page.canSetLimit.value, false)
		page.openLimit()
		page.limitText.value = '2000'
		page.limitConfirmed.value = true
		await page.saveLimit()
		assert.equal(page.editingLimit.value, false)
		assert.equal(calls.length, 1)
	}
	for (const invalid of [
		{ daily_limit: 2001 },
		{ custom_limit: 2001 },
		{ custom_limit: -1 },
		{ custom_limit: null },
		{ custom_limit: 1.25 },
		{ can_set_limit: 'true' },
	]) {
		assert.throws(() => helpers.readStatus({ ...settings, ...invalid }, recipients))
	}
})
test('a saved limit requires explicit confirmation, updates only the cap, and reloads the locked mailbox without sending', async () => {
	const status = {
		can_set_limit: true,
		custom_limit: 0,
		enabled: false,
		block_reason: '客户发送锁定',
	}
	const { page, calls, busy, dispatches } = await mount({
		status,
		limit: ({ daily_limit }) => {
			status.custom_limit = daily_limit
			status.daily_limit = daily_limit || 5
			status.remaining = Math.max(0, status.daily_limit - 2)
			return true
		},
	})
	page.openLimit()
	assert.equal(page.limitText.value, '0')
	assert.equal(busy.at(-1), true)
	page.limitConfirmed.value = true
	await page.saveLimit()
	assert.equal(calls.length, 1)
	page.cancelLimit()
	assert.equal(busy.at(-1), false)
	for (const target of [2000, 1, 0]) {
		page.openLimit()
		const count = calls.length
		page.limitText.value = '7'
		page.limitConfirmed.value = true
		page.limitText.value = String(target)
		assert.equal(page.limitConfirmed.value, false)
		await page.saveLimit()
		assert.equal(calls.length, count)
		page.limitConfirmed.value = true
		await Promise.all([page.saveLimit(), page.saveLimit(), page.preview()])
		assert.deepEqual(calls.slice(count), [
			{ action: 'amanda_limit', input: { daily_limit: target, confirmed: true } },
			{ action: 'amanda_status', input: { review_id: 8 } },
		])
		assert.equal(page.status.value.custom_limit, target)
		assert.equal(page.message.value, page.savedNotice)
		assert.equal(page.reason.value, '客户发送锁定')
		assert.equal(page.editingLimit.value, false)
		assert.equal(page.selected.value.length, 0)
		assert.equal(dispatches().length, 0)
	}
})
test('malformed or unverified limits never apply optimistically and are not retried', async () => {
	const settings = { can_set_limit: true, custom_limit: 52, daily_limit: 52 }
	const { page, calls } = await mount({
		status: settings,
		limit: () => {
			throw new Error('network')
		},
	})
	page.openLimit()
	assert.equal(page.limitText.value, '52')
	for (const value of ['', '1e3', '+1', '-1', ' 17 ', '05', '10.2', '2001', 'Infinity', 'NaN']) {
		page.limitText.value = value
		page.limitConfirmed.value = true
		assert.equal(page.targetLimit.value, null)
		await page.saveLimit()
	}
	assert.equal(calls.length, 1)
	page.limitText.value = '180'
	page.limitConfirmed.value = true
	await page.saveLimit()
	await page.saveLimit()
	assert.deepEqual(
		calls.map(row => row.action),
		['amanda_status', 'amanda_limit', 'amanda_status']
	)
	assert.equal(page.status.value.custom_limit, 52)
	assert.match(page.message.value, /未能确认/)
})
test('a larger daily limit cannot widen a group, skip purpose confirmation or permit edits during review or delivery', async () => {
	const pending = Promise.withResolvers()
	const { page, props, calls } = await mount({
		status: { can_set_limit: true, custom_limit: 2000, daily_limit: 2000, remaining: 1950 },
		dispatch: () => pending.promise,
	})
	assert.equal(page.canPreview.value, false)
	await review(page)
	page.openLimit()
	assert.equal(page.editingLimit.value, false)
	const sending = page.send()
	page.openLimit()
	assert.equal(page.editingLimit.value, false)
	page.stopping.value = true
	pending.resolve(receipt(recipients[0]))
	await sending
	page.openLimit()
	assert.equal(page.editingLimit.value, false)
	assert.equal(
		calls.some(row => row.action === 'amanda_limit'),
		false
	)
	props.expectedRecipients = Array.from({ length: 51 }, (_, i) => 'p' + i + '@example.invalid')
	await nextTick()
	await new Promise(resolve => setImmediate(resolve))
	page.selected.value = [...props.expectedRecipients]
	page.requested.value = true
	assert.equal(page.withinLimit.value.length, 50)
	assert.equal(page.canPreview.value, false)
})

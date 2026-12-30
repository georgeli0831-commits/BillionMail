import test from 'node:test'
import * as scheduling from '../src/views/market/task/amanda-schedule.ts'
import * as helpers from '../src/views/market/task/amanda.ts'
import * as history from '../src/views/market/task/send-history.ts'
import * as mailGroups from '../src/views/mail-groups/groups.ts'
import * as mailDesign from '../src/views/mail-design/design.ts'
import * as mergeCopy from '../src/views/market/task/merge-copy.ts'
import assert from 'node:assert/strict'
import { nextTick, reactive } from 'vue'
import * as vue from 'vue'
import * as sheet from '../src/views/market/task/sheet-recipients.ts'
import { createMemoryHistory, createRouter } from 'vue-router'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const batchDraft = await moduleAt('market/task/batch-draft.ts', {
	'./amanda': helpers,
	'../../mail-groups/groups.ts': mailGroups,
	'../../mail-design/design.ts': mailDesign,
})
const recipients = ['a@example.invalid', 'b@example.invalid', 'c@example.invalid']
const settings = {
	sender: 'amanda@okwhiptrade.com',
	reply_to: 'amanda@okwhiptrade.com',
	display_name: 'Amanda | OK Whip',
	company: 'Fixture Co',
	postal_address: 'Fixture address',
	enabled: true,
	can_set_limit: true,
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
		...(input.tracking ? { tracked_slots: [3] } : {}),
		footer: 'Fixture Co · Fixture address · Unsubscribe',
		expires_at,
		fingerprint: expires_at + '.' + 'a'.repeat(64),
		...extra,
	}
}

async function mount({
	status = {},
	globalStatus,
	preview,
	dispatch,
	schedule,
	limit,
	otherCampaign = false,
	clock = Date,
	timer = setTimeout,
	server = new Map(),
	withoutSelection = false,
	draftRequest,
} = {}) {
	const calls = []
	const draftCalls = []
	const requestHealth = async (action, input, token, signal, policy) => {
		assert.equal(token, 'fixture')
		assert.equal(signal.aborted, false)
		if (action === 'amanda_batch_draft') {
			const {action, review_ids, version, draft, recipient} = JSON.parse(JSON.stringify(input))
			draftCalls.push(JSON.parse(JSON.stringify(input)))
			if (draftRequest) return draftRequest(input)
			if (action === 'list') return {recent:[...server.values()].map(({review_ids,updated_at})=>({review_ids,updated_at}))}
			const key = review_ids.join(',')
			const row = server.get(key) ?? { review_ids, version:0, eligible:[...props.expectedRecipients] }
			if (action === 'get') return structuredClone(row)
			assert.equal(version, row.version)
			if (action === 'save') row.draft = draft
			else {
				assert.equal(action,'mark')
				assert.ok(row.draft.recipients.includes(recipient))
				assert.ok(!row.attempted?.includes(recipient))
				;(row.attempted ??= []).push(recipient)
			}
			row.version++
			row.updated_at = 1733333333
			server.set(key,row)
			return {version:row.version,review_ids,updated_at:row.updated_at}
		}
		calls.push({ action, input: JSON.parse(JSON.stringify(input)) })
		if (action === 'amanda_status') {
			if (!input.review_id && typeof globalStatus === 'function')
				return { ...settings, ...(await globalStatus(signal, policy)) }
			if (!input.review_id && globalStatus) return { ...settings, ...globalStatus }
			return { ...settings, ...status }
		}
		if (action === 'amanda_limit') return limit(input)
		if (action === 'amanda_schedule') return schedule(input)
		if (action === 'amanda_preview') return preview ? preview(input) : prepare(input, status)
		if (action === 'amanda_dispatch')
			return dispatch
				? dispatch(input)
				: receipt(input.recipients[input.index], 'accepted', input.index + 1)
		throw new Error('Unexpected route')
	}
	const props = reactive({
		reviewId: withoutSelection ? undefined : 8,
		expectedRecipients: withoutSelection ? [] : [...recipients],
		disabled: false,
		otherCampaign,
	})
	let unmount
	const busy = []
	const page = await componentAt(
		'market/task/components/AmandaCompose.vue',
		props,
		{
			'vue-router': { useRoute: () => ({query: {}}), onBeforeRouteLeave() {} },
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
			'../send-history': history,
			'../amanda-schedule': scheduling,
			'./AmandaSchedules.vue': {},
			'./AmandaPace.vue': {},
			'./AmandaBounceNotice.vue': {},
			'./AmandaEngagement.vue': {},
			'./AmandaExperiment.vue': {},
			'../batch-draft': batchDraft,
			'./ComposeDraft.vue': {},
            './AmandaTextEditor.vue': {},
			'@/views/mail-design/DesignPreview.vue': {},
            '../merge-copy': mergeCopy,
            './AmandaWriter.vue': {},
		},
		{
			window: { setTimeout:timer, clearTimeout },
			Date: clock,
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
	if (!withoutSelection) {
		page.restoreShared({subject:'  Requested specifications  ',body:'  Requested\r\ninformation.  '})
	}
	await page.refresh()
	if (!withoutSelection && !page.restored.value) {
		page.body.value = '  Requested\r\ninformation.  '
		page.subject.value = '  Requested specifications  '
		page.selected.value = [...recipients]
	}
	return {
		page,
		props,
		busy,
		calls,
		draftCalls,
		unmount,
		dispatches: () => calls.filter(item => item.action === 'amanda_dispatch'),
	}
}
async function review(page) {
	page.batchReviewed.value = true
	await page.preview()
	assert.ok(page.prepared.value)
	page.approved.value = true
	page.confirm()
}

test('only the locally expanded and approved copies can reach the selected recipient',async()=>{
 const {page,props,dispatches}=await mount()
 props.contacts={[recipients[0]]:{contact:'Alex',company:'West'},[recipients[1]]:{contact:'Bo',company:'East'}}
 page.applyAI({subject:'A question for {{company}}',body:'Hi {{contact}},\n\nCan we send details to {{company}}?'})
 assert.equal(page.input.value.personalized[0].subject,'A question for West')
 assert.match(page.input.value.personalized[1].body,/Hi Bo,/)
 assert.match(page.input.value.personalized[2].body,/Hi there,/)
 assert.equal(dispatches().length,0)
 page.cursor.value=1
 page.batchReviewed.value=true
 page.revise('subject','Revised only for East')
 assert.equal(page.batchReviewed.value,false)
 assert.equal(page.input.value.personalized[0].subject,'A question for West')
 assert.equal(page.input.value.personalized[1].subject,'Revised only for East')
 await review(page)
 assert.equal(dispatches().length,0)
 await page.send()
 assert.equal(dispatches().length,3)
 for (const {input} of dispatches()){
   const row=input.personalized[input.index]
   assert.equal(row.recipient,recipients[input.index])
   assert.ok(!row.body.includes('{{'))
 }
})
test('missing or reordered rendered rows, oversized copies, stale approvals and unsafe fields cannot slip through',async()=>{
 const {page,props,dispatches}=await mount({preview:input=>prepare(input,{personalized:[...input.personalized].reverse()})})
 props.contacts={[recipients[0]]:{contact:'someone@hidden.invalid',company:'Evil\r\nBcc: trap'}}
 page.applyAI({subject:'For {{company}}',body:'Hi {{contact}},\n\nA question.'})
 assert.equal(page.input.value.personalized[0].subject,'For your team')
 assert.match(page.input.value.personalized[0].body,/Hi there,/)
 page.batchReviewed.value=true
 await page.preview()
 assert.equal(page.prepared.value,null)
 assert.equal(helpers.copiesMatch(undefined,page.input.value.personalized,recipients),false)
 page.revise('body','Unresolved {{contact}}')
 assert.equal(page.canPreview.value,false)
 page.undoCopy()
 assert.equal(page.copyError.value,'')
 page.revise('subject','bad\nTo: bogus')
 page.batchReviewed.value=true
 assert.equal(page.canPreview.value,false)
 assert.ok(page.copyError.value)
 props.reviewId=9
 await nextTick()
 assert.equal(page.overridesCount.value,0)
 assert.equal(dispatches().length,0)
})

test('a direct Amanda review requires batch review, preview, approval, then a separate final action', async () => {
	const { page, busy, calls, dispatches } = await mount()
	await page.preview()
	assert.deepEqual(calls, [{ action: 'amanda_status', input: { review_id: 8 } }])
	page.batchReviewed.value = true
	page.selected.value = [recipients[2], recipients[0]]
	assert.equal(page.batchReviewed.value, false)
	page.batchReviewed.value = true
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
		batch_reviewed: true,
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
	page.batchReviewed.value = true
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
		page.batchReviewed.value = true
		await page.preview()
		assert.equal(page.prepared.value, null)
		assert.ok(page.message.value)
		assert.equal(calls.length, 2)
	}
})
test('only eligible, unique addresses and a valid body can be reviewed', async () => {
	const { page, props } = await mount()
	for (const value of [[], [recipients[0], recipients[0]], ['new@example.invalid']]) {
		page.selected.value = value
		page.batchReviewed.value = true
		assert.equal(page.canPreview.value, false)
	}
	page.selected.value = [...recipients]
	page.batchReviewed.value = true
	page.body.value = '备'.repeat(10667)
	assert.equal(page.canPreview.value, false)
	page.body.value = 'a'.repeat(32000)
	assert.equal(page.batchReviewed.value, false)
	page.batchReviewed.value = true
	assert.equal(page.canPreview.value, true)
	page.subject.value = 's'.repeat(161)
	assert.equal(page.canPreview.value, false)
	page.subject.value = 's'.repeat(160)
	assert.equal(page.batchReviewed.value, false)
	page.batchReviewed.value = true
	assert.equal(page.canPreview.value, true)
	props.otherCampaign = true
	assert.equal(page.canPreview.value, false)
	await nextTick()
	assert.equal(page.batchReviewed.value, false)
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
		await new Promise(resolve => setImmediate(resolve))
		assert.equal(dispatches().length, 1)
		stop(mounted)
		pending.resolve(receipt(recipients[0]))
		await sending
		assert.equal(dispatches().length, 1)
	}
})

test('marketing sidebar goes directly to compose and preserves history, old tasks and template routes', async () => {
	const routes = (
		await moduleAt('../router/modules/market.ts', { '@/router/constant': { Layout: {} } })
	).default
	const stub = ({ children, ...record }) => ({
		...record,
		component: {},
		children: children?.map(stub),
	})
	const router = createRouter({ history: createMemoryHistory(), routes: [stub(routes)] })
	await router.push({ name: routes.children[0].name })
	assert.equal(router.currentRoute.value.fullPath, '/market')
	for (const [url, name] of [
		['/market/task', 'MarketTask'],
		['/market', 'Market'],
		['/market?mode=amanda', 'Market'],
		['/market/task/edit?mode=ab', 'MarketTaskEdit'],
		['/market/task/edit?task_id=5&type=edit', 'MarketTaskEdit'],
		['/market/task/edit?task_id=5', 'MarketTaskEdit'],
		['/market/task/analytics/5', 'MarketTaskAnalytics'],
		['/market/template', 'MarketTemplate'],
	]) {
		await router.push(url)
		assert.equal(router.currentRoute.value.name, name)
		assert.equal(router.currentRoute.value.fullPath, url)
	}
})

async function composeFixture(mode, online = false) {
	const user = reactive({ login: { token: 'fixture' }, isLogin: true })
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
			'vue-router': {
				useRoute: () => ({ name: 'Market', query: mode ? { mode } : {} }),
				useRouter: () => ({}),
			},
			'@/api/modules/mail-provider': {
				getMailProviderSettings() {
					loads++
					if (online) return {}
					throw new Error('offline')
				},
			},
			'@/api/modules/ab-mail-experiment': { getABMailStatus: async () => ({ enabled: true }) },
			'@/api/modules/market/task': {},
			'@/api/modules/market/template': { getTemplateAll: async () => [] },
			'@/store': { useGlobalStore: () => ({}), useUserStore: () => user },
			'../compose-defaults': { selectSender: () => null },
			'../sheet-recipients': sheet,
			'@/views/mail-groups/QuickGroups.vue': {},
			'@/views/mail-groups/GroupManager.vue': {},
			'./BulkComposer.vue': {},
			'./AmandaEntry.vue': {},
			'./ComposeDraft.vue': {},
			'./BatchTestCompose.vue': {},
			'./ABMailExperiment.vue': {},
		}
	)
	mounted()
	await new Promise(resolve => setImmediate(resolve))
	return { page, user, loads: () => loads }
}

test('single test is the default, and selecting from a group requires an explicit recipient change', async () => {
	const { page, user } = await composeFixture(undefined, true)
	assert.equal(page.mode.value, 'single')
	assert.equal(page.recipient.value, '')
	page.pickTestRecipient([recipients[0]])
	assert.equal(page.recipient.value, '')
	assert.equal(page.pendingRecipient.value, recipients[0])
	page.fillRecipient()
	assert.equal(page.recipient.value, recipients[0])
	assert.equal(page.prepared.value, null)
	page.pickTestRecipient(recipients)
	assert.match(page.pickError.value, /Amanda/)
	page.fillRecipient()
	assert.equal(page.recipient.value, recipients[0])
	page.pickTestRecipient([recipients[1]])
	assert.equal(page.recipient.value, recipients[0])
	page.clearPick()
	page.fillRecipient()
	assert.equal(page.recipient.value, recipients[0])
	page.pickTestRecipient([recipients[1]])
	page.recipient.value = 'manual@example.invalid'
	page.fillRecipient()
	assert.equal(page.recipient.value, 'manual@example.invalid')
	page.pickTestRecipient([recipients[1]])
	user.login.token = 'other'
	assert.equal(page.pendingRecipient.value, '')
	page.pickTestRecipient([recipients[1]])
	page.mode.value = 'amanda'
	assert.equal(page.pendingRecipient.value, '')
	assert.equal(page.groupsDisabled.value, true)
	assert.equal((await composeFixture('ab', true)).page.mode.value, 'ab')
})

test('both bulk links open Amanda without fetching marketing settings, even when Resend is down', async () => {
	for (const mode of ['bulk', 'amanda']) {
		const { page, loads } = await composeFixture(mode)
		assert.equal(page.mode.value, 'amanda')
		assert.equal(loads(), 0)
		page.amandaBusy.value = true
		assert.equal(page.canLeave(), false)
		page.amandaBusy.value = false
		assert.equal(page.canLeave(), true)
		page.mode.value = 'bulk'
		await nextTick()
		assert.equal(loads(), 1)
		assert.ok(page.loadError.value)
		page.mode.value = 'amanda'
		await nextTick()
		assert.equal(loads(), 1)
		assert.equal(page.mode.value, 'amanda')
	}
})

test('only the owner may open settings and older responses stay read-only', async () => {
	for (const status of [
		{},
		{ can_set_limit: false, custom_limit: 5 },
		{ can_set_limit: true },
		{ can_set_limit: undefined, custom_limit: 0 },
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
test('a larger daily limit cannot widen a single stored review, skip batch review or permit edits during review or delivery', async () => {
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
	page.batchReviewed.value = true
	// A single stored review with 51 addresses is inconsistent. Fail closed.
	assert.equal(page.withinLimit.value.length, 0)
	assert.equal(page.canPreview.value, false)
})

async function loadLists({ props }, count) {
	props.expectedRecipients = Array.from(
		{ length: count },
		(_, i) => 'item-' + i + '@example.invalid'
	)
	props.reviewIds = Array.from({ length: Math.ceil(count / 50) }, (_, i) => 8 + i)
	await nextTick()
	await new Promise(resolve => setImmediate(resolve))
}

test('owner can choose the exact batch size, skipping receipts but never silently dropping excess rows', async () => {
	const mounted = await mount({
		status: {
			remaining: 45,
			daily_limit: 50,
			custom_limit: 50,
			can_set_limit: true,
			receipts: [receipt('item-0@example.invalid')],
		},
	})
	const { page, props, calls, dispatches } = mounted
	await loadLists(mounted, 700)
	assert.equal(page.selected.value.length, 699)
	assert.equal(page.withinLimit.value.length, 45)
	assert.match(page.reason.value, /699.*45/)
	assert.deepEqual(calls.at(-1).input, { review_id: 8, review_ids: [...props.reviewIds] })
	await review(page)
	await page.send()
	assert.equal(dispatches().length, 0)
	page.edit()
	for (const number of ['1.5', '0', '-1', '+1', '046', '1e1', ' 1', '46', '700', '1001']) {
		page.countText.value = number
		assert.equal(page.targetCount.value, null)
		page.selectCount()
		assert.equal(page.selected.value.length, 699)
		assert.equal(page.canPreview.value, false)
	}
	page.countText.value = '31'
	page.selectCount()
	assert.deepEqual([...page.selected.value], [...props.expectedRecipients].slice(1, 32))
	assert.equal(page.reason.value, '')
	page.selectFirst(0)
	assert.equal(page.selected.value.length, 0)
	page.selectFirst(45)
	assert.equal(page.selected.value.length, 45)
	assert.equal(page.batchReviewed.value, false)
	assert.equal(
		calls.some(row => row.action === 'amanda_limit'),
		false
	)
	assert.equal(dispatches().length, 0)
})

test('one ordered batch can span fourteen saved lists, with no per-address grant or customer request claim', async () => {
	const mounted = await mount({ status: { daily_limit: 700, remaining: 700, custom_limit: 700 } })
	const { page, calls, props, dispatches } = mounted
	await loadLists(mounted, 700)
	assert.equal(page.selected.value.length, 700)
	assert.equal(page.canPreview.value, false)
	await review(page)
	assert.equal(dispatches().length, 0)
	assert.equal(calls.at(-1).action, 'amanda_preview')
	assert.deepEqual(calls.at(-1).input.review_ids, [...props.reviewIds])
	assert.equal(calls.at(-1).input.batch_reviewed, true)
	assert.equal(Object.hasOwn(calls.at(-1).input, 'requested'), false)
	await page.send()
	const rows = dispatches()
	assert.equal(rows.length, 700)
	assert.deepEqual(
		rows.map(row => row.input.recipients[row.input.index]),
		[...props.expectedRecipients]
	)
	for (const { input } of rows) {
		assert.equal(input.confirmed, true)
		assert.equal(input.batch_reviewed, true)
		assert.equal(input.review_id, 8)
		assert.deepEqual(input.review_ids, [...props.reviewIds])
		assert.equal(Object.hasOwn(input, 'requested'), false)
	}
	assert.equal(page.attempts.value.length, 700)
	assert.equal(page.needsRefresh.value, true)
})

test('owner changes to any list, invalid ids or a partial, reordered preview invalidate the entire approval', async () => {
	const status = { remaining: 1000, daily_limit: 1000 }
	for (const review_ids of [undefined, [], [8], [8, 10, 9], [9, 8, 10], [8, 8, 8], [8, -3, 10]]) {
		const mounted = await mount({
			status,
			preview: input => prepare(input, { ...status, review_ids }),
		})
		await loadLists(mounted, 101)
		const { page, dispatches } = mounted
		page.batchReviewed.value = true
		await page.preview()
		assert.equal(page.prepared.value, null)
		assert.equal(dispatches().length, 0)
	}
	const mounted = await mount({ status })
	const { page, props, dispatches } = mounted
	await loadLists(mounted, 1000)
	assert.equal(page.withinLimit.value.length, 1000)
	await review(page)
	props.reviewIds[19]++
	await page.send()
	assert.equal(dispatches().length, 0)
	await loadLists(mounted, 1001)
	assert.equal(page.capacity.value, 0)
	assert.equal(page.canPreview.value, false)
	assert.equal(helpers.parseBatchCount('1001', 2000), null)
	assert.equal(helpers.parseBatchCount('1000', 1000), 1000)
})

test('first approval lasts ten minutes, then each receipt grants one hour from the next server-permitted time', async () => {
	const start = Math.floor(Date.now() / 1000)
	let time = start * 1000
	const stamps = []
	const { page, dispatches, draftCalls } = await mount({
		status: { ...pacing, interval_seconds: 180 },
		clock: { now: () => time },
		timer(callback, delay) {
			if (!stamps.length || delay > 500) return setTimeout(callback, delay)
			// Simulate sleeping through the interval. First wake one second before
			// the server-based deadline, then exactly at the new one.
			time += (245 + (stamps.length === 1 ? 3599 : 3600)) * 1000
			queueMicrotask(callback)
		},
		dispatch(input) {
			stamps.push(time)
			return {
				...receipt(input.recipients[input.index], 'accepted', input.index + 1),
				interval_seconds: 180,
				next_send_at: time / 1000 + 245,
			}
		},
	})
	await review(page)
	await page.send()
	assert.equal(dispatches().length, 2)
	assert.equal(draftCalls.filter(c => c.action === 'mark').length, 2)
	assert.match(page.message.value, /发送中断超时/)
	assert.match(page.message.value, /未提交 1 封/)
	let elapsed = 0
	const later = await mount({ clock: { now: () => Date.now() + elapsed } })
	await review(later.page)
	elapsed = 601_000
	await later.page.send()
	assert.equal(later.dispatches().length, 0)
})

test('a paced receipt without a next permitted time never extends approval or marks another address', async () => {
	const { page, dispatches, draftCalls } = await mount({ status: { ...pacing } })
	await review(page)
	await page.send()
	assert.equal(dispatches().length, 1)
	assert.equal(draftCalls.filter(c => c.action === 'mark').length, 1)
	assert.match(page.message.value, /无法核实下一封可发送时间/)
})

test('Mac loses acknowledgement on the third message. A tablet restores only unsent copies and requires fresh approval', async () => {
	const server = new Map()
	const mac = await mount({
		server,
		status: {remaining:5},
		dispatch(input) {
			if (input.index === 2) throw new Error('offline')
			return receipt(input.recipients[input.index], 'accepted', input.index + 1)
		},
	})
	await loadLists(mac, 55)
	const addresses = [...mac.props.expectedRecipients].slice(0, 5)
	mac.page.selected.value = addresses
	mac.page.applyAI({ subject: 'Details', body: 'Please review our catalogue.' })
	mac.page.cursor.value = 3
	mac.page.revise('body', 'Only for the fourth recipient.')
	await review(mac.page)
	await mac.page.send()
	assert.equal(mac.dispatches().length, 3)
	assert.deepEqual(mac.draftCalls.filter(d => d.action === 'mark').map(d => d.recipient), addresses.slice(0,3))
	assert.doesNotMatch(JSON.stringify(mac.draftCalls), /"confirmed"|"fingerprint"|"batch_reviewed"/)
	mac.unmount()
	const tablet = await mount({ server, withoutSelection: true })
	await tablet.page.listDrafts()
	const combined = tablet.page.recent.value.find(row => row.review_ids.length === 2)
	assert.deepEqual([...combined.review_ids], [8,9])
	tablet.page.openDraft(combined)
	await new Promise(resolve => setImmediate(resolve))
	assert.deepEqual([...tablet.page.selected.value], addresses.slice(3))
	assert.equal(tablet.page.input.value.personalized[0].body, 'Only for the fourth recipient.')
	for (const email of addresses.slice(0,3)) assert.ok(tablet.page.blocked.value.has(email))
	assert.equal(tablet.page.batchReviewed.value, false)
	assert.equal(tablet.page.prepared.value, null)
	assert.equal(tablet.page.approved.value, false)
	await tablet.page.send()
	assert.equal(tablet.dispatches().length, 0)
	await review(tablet.page)
	assert.equal(tablet.dispatches().length, 0)
	await tablet.page.send()
	assert.deepEqual(tablet.dispatches().map(d=>d.input.recipients[d.input.index]), addresses.slice(3))
})

test('the draft version must be acknowledged before any submission, even after a valid preview', async () => {
	const server = new Map()
	const mac = await mount({server})
	await review(mac.page)
	const saved = server.get('8')
	saved.version++
	await mac.page.send()
	assert.equal(mac.dispatches().length,0)
	assert.equal(mac.page.draftProblem.value,true)
})

test('leaving without preview flushes encrypted draft edits and never dispatches', async () => {
	const server = new Map()
	const mac = await mount({server})
	mac.page.applyAI({subject:'Sample',body:'A sample.'})
	mac.page.cursor.value = 1
	mac.page.revise('subject', 'Edited for buyer B')
	mac.unmount()
	await new Promise(resolve => setImmediate(resolve))
	const tablet = await mount({server})
	assert.equal(tablet.page.input.value.personalized[1].subject, 'Edited for buyer B')
	assert.equal(tablet.page.batchReviewed.value, false)
	assert.equal(mac.dispatches().length + tablet.dispatches().length,0)
})

test('switching review IDs clears list text, selected overrides and every approval before a fresh read', async () => {
	const server = new Map()
	const {page,props,dispatches} = await mount({server})
	page.applyAI({subject:'Old list only',body:'An old draft'})
	page.revise('body','Private edit')
	await review(page)
	props.reviewId = 10
	await nextTick()
	await new Promise(resolve => setImmediate(resolve))
	assert.equal(page.prepared.value,null)
	assert.equal(page.batchReviewed.value,false)
	assert.equal(page.approved.value,false)
	assert.equal(page.confirming.value,false)
	assert.equal(page.overridesCount.value,0)
	assert.equal(page.subject.value.trim(),'Requested specifications')
	assert.doesNotMatch(page.body.value,/Private|old/)
	await page.send()
	assert.equal(dispatches().length,0)
	props.reviewId = 8
	await nextTick()
	await new Promise(resolve=>setImmediate(resolve))
	assert.equal(page.subject.value,'Old list only')
	assert.equal(page.input.value.personalized[0].body,'Private edit')
	assert.equal(page.batchReviewed.value,false)
	await page.send()
	assert.equal(dispatches().length,0)
})

test('restored selection excludes unresolved and malformed receipts even without local markers',async()=>{
	const server = new Map()
	const first = await mount({server})
	first.unmount()
	await new Promise(resolve=>setImmediate(resolve))
	const restored = await mount({server,status:{receipts:recipients.map((r,i)=>receipt(r,['accepted','sending','unknown'][i],i+1))}})
	assert.equal(restored.page.restored.value,true)
	assert.deepEqual([...restored.page.selected.value],[])
	assert.equal(restored.page.available.value.length,0)
	await restored.page.send()
	assert.equal(restored.dispatches().length,0)
})

const layout = {
	theme: 'forest',
	blocks: [
		{ kind: 'heading', text: 'Product details' },
		{ kind: 'letter' },
		{ kind: 'image', src: 'https://www.example.com/guide.png', text: 'Guide' },
		{ kind: 'whatsapp', text: 'Contact us', href: 'https://wa.me/12025550123?text=Hello' },
	],
}

test('a shared layout wraps individual text, survives a new device and never restores approval', async () => {
	const server = new Map()
	const first = await mount({ server })
	first.page.batchReviewed.value = true
	first.page.design.value = structuredClone(layout)
	assert.equal(first.page.batchReviewed.value, false)
	first.page.applyAI({ subject: 'Sample', body: 'Hello' })
	first.page.cursor.value = 1
	first.page.revise('body', 'Text only for the second customer')
	await review(first.page)
	assert.equal(first.page.confirming.value, true)
	assert.deepEqual(first.calls.at(-1).input.design, layout)
	assert.ok(first.calls.at(-1).input.personalized.every(row => !('design' in row)))
	assert.equal(first.dispatches().length, 0)
	first.unmount()
	const second = await mount({ server })
	assert.ok(mailDesign.sameDesign(second.page.design.value, layout))
	assert.equal(second.page.copies.value[1].body, 'Text only for the second customer')
	assert.equal(second.page.batchReviewed.value, false)
	assert.equal(second.page.confirming.value, false)
	await review(second.page)
	second.page.edit()
	second.page.batchReviewed.value = true
	second.page.design.value = undefined
	assert.equal(second.page.batchReviewed.value, false)
	assert.equal(second.page.prepared.value, null)
	assert.equal('design' in second.page.input.value, false)
	assert.equal(second.page.copies.value[1].body, 'Text only for the second customer')
	assert.equal(second.dispatches().length, 0)
	second.unmount()
})

test('the exact reviewed layout is required all the way through the simulated endpoint', async () => {
	const { page, dispatches } = await mount()
	page.design.value = structuredClone(layout)
	await review(page)
	page.design.value.blocks[3].href = 'https://wa.me/12025550124'
	assert.equal(page.confirming.value, false)
	assert.equal(page.prepared.value, null)
	await page.send()
	assert.equal(dispatches().length, 0)
	await review(page)
	await page.send()
	assert.equal(dispatches().length, 3)
	for (const call of dispatches())
		assert.equal(call.input.design.blocks[3].href, 'https://wa.me/12025550124')
})

test('a missing, injected, reordered or changed design fails review, invalid drafts cannot be reopened', async () => {
	const changed = structuredClone(layout)
	changed.blocks[3].href = 'https://wa.me/12025550124'
	const reversed = { ...layout, blocks: [...layout.blocks].reverse() }
	for (const design of [undefined, null, reversed, changed, { ...layout, theme: 'navy' }]) {
		const { page, dispatches } = await mount({
			preview: input => prepare(input, { design }),
		})
		page.design.value = structuredClone(layout)
		page.batchReviewed.value = true
		await page.preview()
		assert.equal(page.prepared.value, null)
		assert.equal(dispatches().length, 0)
	}
	const { page } = await mount({ preview: input => prepare(input, { design: layout }) })
	page.batchReviewed.value = true
	await page.preview()
	assert.equal(page.prepared.value, null)
	const row = {
		review_ids: [8],
		eligible: recipients,
		updated_at: 123456,
		version: 1,
		draft: { ...page.draftText(), design: { ...layout, blocks: [{ kind: 'video' }] } },
	}
	assert.throws(() => batchDraft.readBatch(row, [8]))
})

test('budget for the confirmed wire request includes the layout only once and counts UTF-8', () => {
	const input = { design: layout, recipients, body: 'A'.repeat(300_000) }
	assert.equal(helpers.fitsDesignRequest(input), true)
	assert.equal(helpers.fitsDesignRequest({ ...input, body: '字'.repeat(150_000) }), false)
	assert.equal(helpers.fitsDesignRequest({ ...input, personalized: ['A'.repeat(700_000)] }), true)
	assert.equal(helpers.fitsDesignRequest({ ...input, personalized: ['A'.repeat(750_000)] }), false)
})

test('a linked template is offered once, requires action and can wrap an existing draft', async () => {
	const props = reactive({ subject: 'My draft', body: 'My text', selected: 0, overrides: 0, disabled: true })
	const route = reactive({ query: { mode: 'amanda', design: '82' } })
	const updates = []
	const fields = mailDesign.serialize({ subject: 'New subject', body: 'New text', design: layout })
	const sample = body => mailDesign.serialize({ subject: 'Test', body, design: layout })
	const picker = await componentAt(
		'market/task/components/AmandaTextEditor.vue',
		props,
		{
			vue: { ...vue, onBeforeUnmount() {} },
			'vue-router': {
				useRoute: () => route,
				useRouter: () => ({ replace: next => (route.query = next.query) }),
			},
			'@/store': { useUserStore: () => ({ isLogin: true, login: { token: 'fixture' } }) },
			'@/views/mail-design/design': mailDesign,
			'@/views/mail-design/DesignPreview.vue': {},
			'@/api/modules/market/template': {
				getTemplateAll: async () => [
					{ ...fields, id: 82, temp_name: 'Layout' },
					{ ...fields, id: 83, temp_name: 'Incomplete', drag_data: '' },
					{ ...sample('Hi there,\n\nNew text'), id: 84, temp_name: 'Generic' },
					{ ...sample('Hi {{contact}},\n\nNew text'), id: 85, temp_name: 'Personal' },
					{ ...sample('Hello, this is a sentence.'), id: 86, temp_name: 'Sentence' },
				],
			},
			'../merge-copy': mergeCopy,
		},
		{},
		{ expose() {}, emit: (name, value) => updates.push([name, value]) }
	)
	assert.equal(picker.choosing.value, false)
	props.disabled = false
	await new Promise(resolve => setImmediate(resolve))
	assert.equal(route.query.design, undefined)
	assert.equal(picker.chosen.value, 82)
	assert.equal(picker.proposal.value.body, 'New text')
	assert.equal(updates.length, 0)
	picker.chosen.value = 84
	assert.equal(picker.proposal.value.body, 'Dear {{contact}},\n\nNew text')
	picker.addressCustomer.value = false
	assert.equal(picker.proposal.value.body, 'Hi there,\n\nNew text')
	picker.chosen.value = 85
	picker.addressCustomer.value = true
	assert.equal(picker.proposal.value.body, 'Hi {{contact}},\n\nNew text')
	picker.chosen.value = 86
	assert.equal(picker.addressCustomer.value, false)
	assert.equal(picker.proposal.value.body, 'Hello, this is a sentence.')
	picker.addressCustomer.value = true
	assert.equal(picker.proposal.value.body, 'Dear {{contact}},\n\nHello, this is a sentence.')
	picker.chosen.value = 83
	assert.equal(picker.proposal.value, undefined)
	picker.accept()
	assert.equal(updates.length, 0)
	picker.chosen.value = 82
	picker.useLayout()
	assert.deepEqual(updates, [['update:design', layout]])
	picker.removeLayout()
	assert.deepEqual(updates.at(-1), ['update:design', undefined])
	props.subject = ''
	props.body = 'Hi {{contact}},\n\nKeep this opening.'
	picker.fillBasics()
	assert.deepEqual(updates.slice(2), [['update:subject', 'A quick question for {{company}}']])
})

test('shared draft restores and compares the exact layout and refuses a dropped button', async () => {
	const props = reactive({ subject: '', body: '', channel: 'amanda', frozen: false })
	const source = {
		version: 1, updated_at: 123456, channel: 'amanda', subject: 'Hello',
		name: '', template_id: 0, body_mode: 'plain', include_logo: false,
		body: 'Shared', design: layout,
	}
	let dropButton = false
	const page = await componentAt(
		'market/task/components/ComposeDraft.vue',
		props,
		{
			vue: { ...vue, onMounted() {}, onBeforeUnmount() {} },
			'vue-router': { onBeforeRouteLeave() {} },
			'@/store': { useUserStore: () => ({ isLogin: true, login: { token: 'fixture' } }) },
			'@/views/mail-design/design': mailDesign,
			'@/views/overview/mail-health': {
				...health,
				async requestHealth(action, input) {
					assert.equal(action, 'amanda_compose_draft')
					if (input.action === 'get') return structuredClone(source)
					assert.equal(input.action, 'save')
					assert.ok(mailDesign.sameDesign(input.design, layout))
					return {
						...source, ...input, version: input.version + 1,
						design: dropButton ? { ...layout, blocks: layout.blocks.slice(0, -1) } : structuredClone(layout),
					}
				},
			},
		},
		{ window: { setTimeout, clearTimeout }, AbortController },
		{ expose() {}, emit: (_, value) => Object.assign(props, value) }
	)
	await page.run(false)
	assert.ok(mailDesign.sameDesign(props.design, layout))
	assert.equal(page.problem.value, '')
	props.body = 'Edited'
	await page.flush()
	assert.equal(page.problem.value, '')
	dropButton = true
	props.body = 'Edited again'
	await page.flush()
	assert.match(page.problem.value, /尚未保存/)
	assert.ok(mailDesign.sameDesign(props.design, layout))
})

test('template candidates can be inspected without replacing a letter, saving or approving it', async () => {
	const { page, draftCalls, calls, dispatches } = await mount({ withoutSelection: true })
	page.subject.value = 'Keep my subject'
	page.body.value = 'Original text'
	page.textEditor.value = {
		chosen: 9,
		proposal: { subject: 'For {{company}}', body: 'Dear {{contact}},\n\nDetails', design: layout },
	}
	const before = JSON.stringify([page.shared.value, page.selected.value, calls, draftCalls])
	page.previewRecipient(recipients[0], { contact: 'Alice', company: 'Bridge' })
	assert.equal(page.sample.value.pending, true)
	assert.equal(page.sample.value.contact, 'Alice')
	assert.equal(page.sample.value.subject, 'For Bridge')
	assert.equal(page.sample.value.body, 'Dear Alice,\n\nDetails')
	assert.ok(mailDesign.sameDesign(page.sample.value.design, layout))
	assert.equal(page.sampleMedia.value, false)
	await page.saveDraft()
	assert.equal(JSON.stringify([page.shared.value, page.selected.value, calls, draftCalls]), before)
	assert.equal(dispatches().length, 0)
})

test('reopened owner profiles re-link exact rendered letters but preserve edits and snapshots', async () => {
	const server = new Map()
	const { props, page, dispatches } = await mount({ server })
	const profiles = recipients.map((email, i) => ({ email, contact: 'Buyer' + i, company: 'Co' + i }))
	props.contacts = Object.fromEntries(profiles.map(p => [p.email, p]))
	page.subject.value = 'For {{company}}'
	page.body.value = 'Dear {{contact}},\n\nHello'
	page.cursor.value = 1
	page.revise('body', 'For one person only')
	await page.saveDraft()
	assert.match(page.savedMessage.value, /草稿已保存/)
	assert.equal(dispatches().length, 0)
	server.get('8').profiles = profiles.slice(0, 2)
	const reopened = await mount({ server, withoutSelection: true })
	await reopened.page.listDrafts()
	await reopened.page.openDraft(reopened.page.recent.value[0])
	await new Promise(resolve => setImmediate(resolve))
	const current = reopened.page
	assert.equal(current.overridesCount.value, 2)
	current.subject.value = 'Update for {{company}}'
	current.body.value = 'Dear {{contact}},\n\nNew text'
	assert.equal(current.copies.value[0].subject, 'Update for Co0')
	assert.equal(current.copies.value[0].body, 'Dear Buyer0,\n\nNew text')
	assert.equal(current.copies.value[1].body, 'For one person only')
	assert.equal(current.copies.value[2].body, 'Dear Buyer2,\n\nHello')
	current.previewRecipient(recipients[0])
	assert.equal(current.sample.value.company, 'Co0')
	assert.equal(current.sample.value.subject, current.copies.value[0].subject)
	await current.saveDraft()
	assert.equal(current.batchReviewed.value, false)
	assert.equal(reopened.dispatches().length, 0)
	const invalid = { ...server.get('8'), profiles: [{...profiles[0], email: 'unknown@example.invalid'}] }
	assert.throws(() => batchDraft.readBatch(invalid, [8]))
})

test('a list opened after editing is saved even before making another edit', async () => {
	const server = new Map()
	const { props, page, dispatches } = await mount({ server, withoutSelection: true })
	props.contacts = { [recipients[0]]: { contact: 'Alice', company: 'Bridge' } }
	page.subject.value = 'For {{company}}'
	page.body.value = 'Dear {{contact}},\n\nHello'
	props.reviewId = 8
	props.expectedRecipients = recipients
	await nextTick()
	await new Promise(resolve => setImmediate(resolve))
	assert.equal(page.ready.value, false)
	await page.editor.flush()
	assert.equal(server.get('8').draft.copies[0].body, 'Dear Alice,\n\nHello')
	assert.deepEqual(server.get('8').draft.recipients, recipients)
	assert.equal(dispatches().length, 0)
})

function tomorrow() {
	return {
		scheduled: true,
		zone: 'Asia/Shanghai',
		day: new Date(Date.now() + 2 * 86400000).toISOString().slice(0, 10),
		time: '21:30',
	}
}

test('wall-clock minutes map to the selected zone, rejecting missing or ambiguous DST minutes', () => {
	const at = (zone, day, time) => scheduling.resolveTime({ scheduled: true, zone, day, time })
	assert.equal(
		at('Asia/Shanghai', '2027-01-06', '23:30').at,
		Date.parse('2027-01-06T15:30Z') / 1000
	)
	assert.equal(
		at('America/New_York', '2027-01-06', '10:30').at,
		Date.parse('2027-01-06T15:30Z') / 1000
	)
	assert.equal(
		at('America/Los_Angeles', '2027-06-05', '10:30').at,
		Date.parse('2027-06-05T17:30Z') / 1000
	)
	assert.equal(
		at('America/Phoenix', '2027-06-05', '10:30').at,
		Date.parse('2027-06-05T17:30Z') / 1000
	)
	assert.match(at('America/New_York', '2027-03-14', '02:30').error, /跳过/)
	assert.match(at('America/New_York', '2027-11-07', '01:30').error, /两次/)
	assert.ok(at('Asia/Shanghai', '2027-02-29', '21:00').error)
	assert.ok(at('America/Nowhere', '2027-01-01', '21:00').error)
	const instant = Date.parse('2027-01-06T17:30Z') / 1000
	const lines = scheduling.times(instant, 'America/Los_Angeles')
	assert.match(lines[0], /2027-01-06 周三 09:30/)
	assert.match(lines[1], /2027-01-07 周四 01:30/)
	assert.equal(scheduling.validSendAt(instant + 59, instant), false)
	assert.equal(scheduling.validSendAt(instant + 60, instant), true)
	assert.equal(scheduling.validSendAt(instant + 30 * 86400, instant), true)
	assert.equal(scheduling.validSendAt(instant + 30 * 86400 + 1, instant), false)
})

test('a reviewed later UTC day with no remaining quota today only creates one signed schedule', async () => {
	const { page, calls, draftCalls, dispatches } = await mount({
		status: { remaining: 0, enabled: false, block_reason: '今日额度不足' },
		preview: input => prepare(input, { remaining: 5 }),
		schedule: ({ draft }) => ({
			id: 1,
			items: [
				{
					id: 1,
					subject: draft.subject,
					send_at: draft.send_at,
					total: 3,
					accepted: 0,
					state: 'pending',
					reason: '',
				},
			],
		}),
	})
	page.timing.value = tomorrow()
	assert.equal(page.allowance.value, 5)
	await review(page)
	assert.equal(page.confirming.value, true)
	await page.send()
	assert.equal(calls.at(-1).action, 'amanda_preview')
	await Promise.all([page.schedule(), page.schedule()])
	const scheduled = calls.filter(r => r.action === 'amanda_schedule')
	assert.equal(scheduled.length, 1)
	const row = scheduled[0].input
	assert.equal(row.action, 'create')
	assert.equal(row.confirmed, true)
	assert.deepEqual(row.draft, calls.find(r => r.action === 'amanda_preview').input)
	assert.equal(row.draft.send_at, scheduling.resolveTime(tomorrow()).at)
	assert.ok(row.fingerprint)
	assert.equal(dispatches().length, 0)
	assert.ok(!draftCalls.some(call => call.action === 'mark'))
	assert.match(page.message.value, /已保存/)
})

test('changing the reviewed time, stale previews and an altered response cannot silently dispatch', async () => {
	const { page, calls } = await mount()
	page.timing.value = { ...tomorrow(), day: '' }
	page.batchReviewed.value = true
	await page.preview()
	assert.equal(page.prepared.value, null)
	page.timing.value = tomorrow()
	await review(page)
	page.timing.value.time = '22:30'
	assert.equal(page.prepared.value, null)
	assert.equal(page.batchReviewed.value, false)
	await page.schedule()
	await page.send()
	assert.equal(calls.at(-1).action, 'amanda_preview')
	const other = await mount({ preview: d => prepare(d, { send_at: d.send_at + 60 }) })
	other.page.timing.value = tomorrow()
	other.page.batchReviewed.value = true
	await other.page.preview()
	assert.equal(other.page.prepared.value, null)
	const failed = await mount({
		schedule: () => {
			throw new Error('connection lost')
		},
	})
	failed.page.timing.value = tomorrow()
	await review(failed.page)
	await failed.page.schedule()
	await failed.page.schedule()
	assert.match(failed.page.message.value, /勿重复/)
	assert.equal(failed.calls.filter(row => row.action === 'amanda_schedule').length, 1)
	assert.equal(failed.dispatches().length, 0)
})

test('the send button cannot handle a scheduled review even if the time expires while reading', async () => {
	let elapsed = 0
	const { page, calls } = await mount({ clock: { now: () => Date.now() + elapsed } })
	page.timing.value = tomorrow()
	await review(page)
	elapsed = 601000
	await page.schedule()
	await page.send()
	assert.equal(page.prepared.value, null)
	assert.equal(calls.at(-1).action, 'amanda_preview')
	assert.match(page.message.value, /过期/)
})

test('only a valid schedule list can display a pending cancellation control', () => {
	const row = {
		id: 8,
		subject: 'test',
		state: 'pending',
		accepted: 0,
		total: 1,
		send_at: 1800000000,
		reason: '',
	}
	assert.deepEqual(scheduling.readSchedules({ items: [row] }), [row])
	const extended = { ...row, stop_at: row.send_at + 8 * 3600 }
	assert.deepEqual(scheduling.readSchedules({ items: [extended] }), [extended])
	for (const items of [
		[row, row],
		[{ ...row, accepted: 2 }],
		[{ ...row, stop_at: row.send_at }],
		[{ ...row, stop_at: 253402300800 }],
		[{ ...row, id: 0 }],
		[{ ...row, state: 'unknown' }],
		null,
	]) {
		assert.throws(() => scheduling.readSchedules({ items }))
	}
})

test('an accepted delivery is a reminder: allow reselect, review and explicitly resend only the selected address', async () => {
	const [a,b,c] = recipients
	const stamp = 1_720_000_000
	const old = { ...receipt(a), sent_at: stamp }
	const status = { receipts: [old, { ...receipt(a, 'accepted', 2), sent_at: stamp + 3600 }, receipt(b, 'unknown', 3)] }
	const { page, dispatches } = await mount({
		status,
		preview: input => prepare(input, { ...status, last_sent_at: [stamp + 3600] }),
	})
	assert.equal(page.blocked.value.has(a),false)
	assert.equal(page.blocked.value.has(b),true)
	assert.deepEqual([...page.available.value], [a,c])
	page.selectFirst(2)
	assert.deepEqual([...page.selected.value], [a,c])
	page.selected.value = [a]
	assert.equal(page.repeatCount.value,1)
	assert.equal(page.prior.value.get(a),history.sentLabel(stamp + 3600,false,status.receipts[1]))
	await review(page)
	assert.ok(page.confirming.value)
	assert.equal(dispatches().length,0)
	await page.send()
	assert.equal(dispatches().length,1)
	assert.deepEqual(dispatches()[0].input.recipients,[a])
	assert.equal('last_sent_at' in dispatches()[0].input, false)
	await page.send()
	assert.equal(dispatches().length,1)
})

test('a newer lost response stays blocked despite a prior positive receipt after reopening the same draft', async () => {
	const server = new Map()
	const first = await mount({server})
	first.unmount()
	await new Promise(resolve=>setImmediate(resolve))
	const old = { ...receipt(recipients[0]), sent_at: 1_720_000_000 }
	const draft = server.get('8')
	draft.attempted = [recipients[0]]
	draft.pending = [recipients[1]]
	draft.last_sent_at = [old.sent_at,old.sent_at,0]
	const restored = await mount({ server, status:{ receipts:[old] } })
	assert.equal(restored.page.blocked.value.has(recipients[0]),true)
	assert.equal(restored.page.blocked.value.has(recipients[1]),true)
	assert.deepEqual([...restored.page.selected.value], recipients.slice(2))
	restored.page.selectFirst(1)
	assert.deepEqual([...restored.page.selected.value], recipients.slice(2))
	assert.throws(()=>batchDraft.readBatch({...draft,pending:['alien@example.invalid']},[8]))
})

test('preview reminders follow selected order, validate times and reject unresolved mixed history', async () => {
	const stamp = 1_720_000_000
	const { page } = await mount({preview: input => prepare(input, {last_sent_at:[stamp,0]})})
	page.selected.value = [recipients[2],recipients[0]]
	await review(page)
	assert.equal(page.repeatCount.value,1)
	assert.equal(page.prior.value.get(recipients[2]),history.sentLabel(stamp))
	assert.equal(page.prior.value.has(recipients[0]),false)
	for(const last_sent_at of [[0],[-1,0],[1.5,0],[null,0],[253402300800,0],{},null]){
		assert.throws(()=>helpers.readPreview(
			{...page.prepared.value,last_sent_at},page.input.value,recipients,settings,Date.now()/1000
		))
		assert.throws(()=>batchDraft.readBatch({review_ids:[8],version:0,eligible:recipients.slice(0,2),last_sent_at},[8]))
	}
	for(const bad of ['sending','unknown','rejected']){
		const receipts = [{...receipt(recipients[2]),sent_at:stamp},receipt(recipients[2],bad,2)]
		assert.throws(()=>helpers.readPreview(
			{...page.prepared.value,receipts},page.input.value,recipients,settings,Date.now()/1000
		))
	}
})

test('after an interrupted send, a confirmed address can be checked again but is not silently resumed', async () => {
	const server = new Map()
	const status = { receipts: [] }
	const {page,dispatches} = await mount({
		server,status,dispatch(input) {
			if (input.index === 1) throw new Error('offline')
			const accepted = {...receipt(input.recipients[0]),sent_at: 1720000000}
			status.receipts.push(accepted)
			server.get('8').attempted = []
			return accepted
		},
	})
	await review(page)
	await page.send()
	await page.refresh()
	assert.equal(page.refreshedAttempts.value,true)
	assert.deepEqual([...page.selected.value],[recipients[2]])
	assert.equal(page.prior.value.has(recipients[0]),true)
	assert.equal(page.blocked.value.has(recipients[1]),true)
	page.selectFirst(2)
	assert.deepEqual([...page.selected.value],[recipients[0],recipients[2]])
	assert.equal(page.batchReviewed.value,false)
	await page.send()
	assert.equal(dispatches().length,2)
})

test('tracking belongs only to the reviewed design and is not saved for another batch', async () => {
	const status = { tracking_available: true }
	const { page, dispatches, draftCalls } = await mount({ status })
	assert.equal(page.tracking.value, false)
	assert.equal('tracking' in page.input.value, false)
	page.tracking.value = true
	assert.equal('tracking' in page.input.value, false)
	page.design.value = structuredClone(layout)
	assert.equal(page.tracking.value, false)
	page.batchReviewed.value = true
	page.tracking.value = true
	assert.equal(page.batchReviewed.value, false)
	await review(page)
	assert.equal(page.prepared.value.tracking, true)
	assert.equal(page.destinations.value[0].tracked, true)
	assert.equal('tracked_slots' in page.input.value, false)
	page.tracking.value = false
	assert.equal(page.prepared.value, null)
	assert.equal(page.confirming.value, false)
	await page.send()
	assert.equal(dispatches().length, 0)
	page.tracking.value = true
	page.selected.value = [...recipients].slice(0, 2)
	assert.equal(page.tracking.value, false)
	page.tracking.value = true
	await review(page)
	await page.send()
	assert.equal(dispatches().length, 2)
	assert.ok(dispatches().every(call => call.input.tracking === true))
	assert.equal(page.tracking.value, false)
	assert.ok(draftCalls.every(call => !('tracking' in (call.draft ?? {}))))
})

test('preview cannot silently add, drop, or change tracking or availability', async () => {
	for (const [asked, tracking, tracking_available] of [
		[true, false, true],
		[true, undefined, true],
		[false, true, true],
		[true, true, false],
		[true, true, undefined],
		[false, 'false', true],
		[false, null, true],
	]) {
		const { page, dispatches } = await mount({
			status: { tracking_available: true },
			preview: input => prepare(input, { tracking, tracking_available }),
		})
		page.design.value = structuredClone(layout)
		page.tracking.value = asked
		page.batchReviewed.value = true
		await page.preview()
		assert.equal(page.prepared.value, null)
		assert.equal(dispatches().length, 0)
	}
	const { page } = await mount()
	page.design.value = structuredClone(layout)
	page.tracking.value = true
	assert.equal('tracking' in page.input.value, false)
})

test('a tracked schedule uses the exact approved draft once and clears the opt-in', async () => {
	const { page, calls, dispatches } = await mount({
		status: { tracking_available: true },
		schedule: ({ draft }) => ({
			id: 9,
			items: [{
				id: 9, subject: draft.subject, send_at: draft.send_at, total: 3,
				accepted: 0, state: 'pending', reason: '',
			}],
		}),
	})
	page.design.value = structuredClone(layout)
	page.timing.value = tomorrow()
	page.tracking.value = true
	await review(page)
	await page.schedule()
	const scheduled = calls.find(call => call.action === 'amanda_schedule')
	assert.equal(scheduled.input.draft.tracking, true)
	assert.deepEqual(scheduled.input.draft, calls.find(call => call.action === 'amanda_preview').input)
	assert.match(page.message.value, /已保存/)
	assert.equal(page.tracking.value, false)
	assert.equal(dispatches().length, 0)
})

test('the server identifies exact design blocks covered by click tracking', async () => {
	for (const tracked_slots of [undefined, null, [0], [2], [4], [-1], ['3'], [3, 3], []]) {
		const { page, dispatches } = await mount({
			status: { tracking_available: true },
			preview: input => prepare(input, { tracked_slots, tracking_available: true }),
		})
		page.design.value = structuredClone(layout)
		page.tracking.value = true
		page.batchReviewed.value = true
		await page.preview()
		if (Array.isArray(tracked_slots) && !tracked_slots.length) {
			assert.ok(page.prepared.value)
			assert.equal(page.destinations.value[0].tracked, false)
		} else assert.equal(page.prepared.value, null)
		assert.equal(dispatches().length, 0)
	}
})

const directStatus = { directmail_from: 'amanda@dm.okwhiptrade.com', directmail_ready: true }

test('unconfigured DirectMail can preview but cannot send or fall back to Amanda', async () => {
	const status = { ...directStatus, directmail_ready: false }
	const { page, dispatches } = await mount({
		status,
		preview: input => prepare(input, { ...status, enabled: false, block_reason: '仅预览' }),
	})
	assert.equal(page.input.value.channel, undefined)
	page.direct.value = true
	page.batchReviewed.value = true
	await page.preview()
	assert.equal(page.prepared.value.channel, 'directmail')
	assert.equal(page.reason.value, '仅预览')
	page.approved.value = true
	page.confirm()
	await page.send()
	assert.equal(dispatches().length, 0)
})

test('review binds the actual sending identity, recipient variants and exact deadline', async () => {
	const { page, calls, dispatches } = await mount({
		status: directStatus,
		schedule: ({ draft }) => ({
			id: 9,
			items: [{
				id: 9, subject: draft.subject, send_at: draft.send_at, stop_at: draft.stop_at,
				channel: draft.channel, total: 3, accepted: 0, state: 'pending', reason: '',
			}],
		}),
	})
	page.direct.value = true
	page.timing.value = tomorrow()
	page.stopTime.value = '22:15'
	page.experiment.value = { copies: page.baseCopies.value, variants: ['A','B','B'] }
	await review(page)
	assert.equal(page.confirming.value, true)
	const input = calls.find(call => call.action === 'amanda_preview').input
	assert.equal(input.channel, 'directmail')
	assert.equal(input.stop_at - input.send_at, 2700)
	assert.deepEqual(input.variants, ['A','B','B'])
	for (const extra of [{ channel: undefined }, { directmail_from: settings.sender },
		{ stop_at: input.stop_at + 60 }, { variants: ['B','A','B'] }, { directmail_ready: false }]) {
		assert.throws(() => helpers.readPreview(prepare(input, { ...directStatus, ...extra }), input,
			recipients, { ...settings, ...directStatus }, Date.now()/1000))
	}
	await page.schedule()
	assert.deepEqual(calls.find(c => c.action === 'amanda_schedule').input.draft, input)
	assert.equal(dispatches().length, 0)
})

test('deadline supports local midnight and long windows, rejecting DST gaps, folds and equal times', () => {
	const timing = { ...tomorrow(), time: '23:45' }
	assert.equal(scheduling.resolveStop(timing, '00:15').at - scheduling.resolveTime(timing).at, 1800)
	assert.equal(scheduling.resolveStop(timing, '03:46').at - scheduling.resolveTime(timing).at, 14460)
	assert.ok(scheduling.resolveStop(timing, '23:45').error)
	const ny = { ...timing, time:'00:30', zone:'America/New_York' }
	assert.match(scheduling.resolveStop({ ...ny, day:'2026-03-08' }, '02:30').error, /夏令时/)
	assert.match(scheduling.resolveStop({ ...ny, day:'2026-11-01' }, '01:30').error, /夏令时/)
})

test('scheduled batches without a cutoff have no time cap, explicit cutoffs warn only when needed', async () => {
	for (const [stopTime, seconds, warning] of [['', 0, false], ['04:30', 25200, false], ['02:00', 16200, true]]) {
		const mounted = await mount({
			status: { ...pacing, interval_seconds: 180, remaining: 100, daily_limit: 100 },
			schedule: ({ draft }) => ({
				id: 9,
				items: [{
					id: 9, subject: draft.subject, send_at: draft.send_at, stop_at: draft.stop_at,
					total: 100, accepted: 0, state: 'pending', reason: '',
				}],
			}),
		})
		const { page, calls, dispatches } = mounted
		await loadLists(mounted, 100)
		page.timing.value = tomorrow()
		page.stopTime.value = stopTime
		await review(page)
		assert.equal(page.minimumSeconds.value, 99 * 180)
		assert.equal(page.exceedsWindow.value, warning)
		const input = calls.find(c => c.action === 'amanda_preview').input
		if (seconds) assert.equal(input.stop_at - input.send_at, seconds)
		else assert.equal('stop_at' in input, false)
		await page.schedule()
		assert.deepEqual(calls.find(c => c.action === 'amanda_schedule').input.draft, input)
		assert.equal(dispatches().length, 0)
	}
})

test('DirectMail safely reselects subscribers, resets approval and refuses invalid positions', async () => {
	const { page, calls, dispatches } = await mount({
		status: directStatus,
		preview: input => prepare(input, { ...directStatus, enabled: false, block_reason: '请核对', missing_subscriptions: [1] }),
	})
	page.direct.value = true
	page.batchReviewed.value = true
	await page.preview()
	const input = calls.find(c => c.action === 'amanda_preview').input
	for (const invalid of [[], [3], [-1], [1,1], [1,0], ['1']]) {
		assert.throws(() => helpers.readPreview(prepare(input, { ...directStatus, enabled:false,
			missing_subscriptions:invalid }), input, recipients, { ...settings,...directStatus }, Date.now()/1000))
	}
	page.keepSubscribers()
	assert.deepEqual([...page.selected.value], [recipients[0], recipients[2]])
	assert.equal(page.direct.value, true)
	assert.equal(page.prepared.value, null)
	assert.equal(page.batchReviewed.value, false)
	assert.equal(dispatches().length, 0)
})

const pacing = {
	interval_seconds: 60,
	next_send_at: 0,
	batch_paused: false,
	pause_version: 0,
	pause_reason: '',
}
const pausing = {
	...pacing,
	batch_paused: true,
	pause_version: 17,
	pause_reason: '阿里限制发信频率',
}

test('pace and pause are separate confirmed operations; stale versions, out-of-range inputs and lost acknowledgements cannot unlock a batch', async () => {
	const status = { ...pausing }
	const edits = []
	const { page, dispatches } = await mount({
		status,
		limit(input) {
			edits.push(input)
			if (input.resume) throw new Error('offline')
			status.interval_seconds = input.interval_seconds
			return true
		},
	})
	assert.equal(page.reason.value, pausing.pause_reason)
	for (const interval_seconds of [9, 601, 10.1, '10', NaN, 60]) await page.changePace({ interval_seconds })
	await page.changePace({ resume: true, pause_version: 15 })
	assert.equal(edits.length, 0)
	await page.changePace({ interval_seconds: 120 })
	assert.equal(page.status.value.daily_limit, settings.daily_limit)
	assert.equal(page.status.value.interval_seconds, 120)
	assert.equal(page.reason.value, pausing.pause_reason)
	await page.changePace({ resume: true, pause_version: 17 })
	assert.equal(page.status.value.batch_paused, true)
	assert.match(page.message.value, /未确认/)
	assert.deepEqual(JSON.parse(JSON.stringify(edits)), [
		{interval_seconds:120, confirmed:true},
		{resume:true, pause_version:17, confirmed:true},
	])
	await review(page)
	assert.equal(page.confirming.value, false)
	assert.equal(dispatches().length, 0)
	for (const bad of [{ interval_seconds: 0 }, { interval_seconds: '60' }, { next_send_at: -1 }, { batch_paused: 1 }, { pause_version: '17' }]) {
		assert.throws(() => helpers.readStatus({ ...settings, ...pacing, ...bad }, []))
	}
})

test('reserved wait never starts a scheduled or manual batch on its own', async () => {
	const { page,dispatches } = await mount({ status:{ ...pacing, next_send_at: Math.floor(Date.now()/1000)+40 } })
	await review(page)
	assert.ok(page.initialWait.value > 0)
	await page.send()
	assert.equal(dispatches().length,0)
})

test('manual loop waits after each acceptance, rechecks a new pause before marking another recipient, and stops without retries', async () => {
	for(const mode of ['countdown','pause','stop','exit']) {
		let time = Date.now()
		let session
		const status = { ...pacing, interval_seconds: 10 }
		const stamps = []
		class Frozen extends Date { static now() { return time } }
		const timer = (callback, delay) => {
			if (!stamps.length || delay > 500) return setTimeout(callback,delay)
			time += delay
			if (mode === 'stop') session.page.stopping.value = true
			if (mode === 'exit') session.unmount()
			queueMicrotask(callback)
		}
		session = await mount({
			status,clock:Frozen,timer,
			dispatch(input) {
				stamps.push(time)
				if (mode === 'pause') Object.assign(status, pausing)
				return { ...receipt(input.recipients[input.index]), interval_seconds: 10, next_send_at:Math.ceil(time / 1000)+10 }
			}
		})
		await review(session.page)
		await session.page.send()
		assert.equal(stamps.length,mode === 'countdown' ? 3 : 1)
		for(let i = 1; i < stamps.length; i++) assert.ok(stamps[i] >= (Math.ceil(stamps[i-1]/1000)+10)*1000)
		assert.equal(session.draftCalls.filter(call => call.action==='mark').length,stamps.length)
		if(mode === 'pause') assert.match(session.page.message.value,/限制发信频率/)
	}
})

test('ordinary bounce notices refresh during a reviewed batch without consuming extra requests or bypassing provider holds', async () => {
	for (const reason of ['invalid_address', 'invalid_domain', 'needs_review', 'hard_bounce', 'soft_bounce']) {
		assert.equal(helpers.ordinaryBounce({ ...receipt(recipients[0]), bounce_reason: reason }), true)
	}
	for (const reason of ['ali_frequency', 'ali_spam', 'policy_rejection', 'unknown']) {
		assert.equal(helpers.ordinaryBounce({ ...receipt(recipients[0]), bounce_reason: reason }), false)
	}
	let time = Date.now()
	const stamps = []
	const counts = []
	const status = { ...pacing, interval_seconds: 180, daily_limit: 100, bounce_24h: 1 }
	const { page, calls, dispatches } = await mount({
		status,
		preview: input => prepare(input, { ...status, bounce_24h: 2 }),
		clock: { now: () => time },
		timer(callback, delay) {
			if (!stamps.length || delay > 500) return setTimeout(callback, delay)
			time += delay
			queueMicrotask(callback)
		},
		dispatch(input) {
			stamps.push(time)
			counts.push(page.status.value.bounce_24h)
			status.bounce_24h = 3
			return {
				...receipt(input.recipients[input.index], 'accepted', input.index + 1),
				interval_seconds: 180,
				next_send_at: Math.ceil(time / 1000) + 180,
				bounce_reason: input.index === 0 ? 'hard_bounce' : 'ali_spam',
			}
		},
	})
	assert.equal(page.reason.value, '')
	await page.send()
	assert.equal(dispatches().length, 0)
	await review(page)
	await page.send()
	assert.deepEqual(counts, [2, 3])
	assert.ok(stamps[1] - stamps[0] >= 180_000)
	assert.equal(calls.filter(c => c.action === 'amanda_status').length, 2)
	assert.match(page.message.value, /反垃圾拦截.*未提交 1 封/)
})

test('only an unambiguous Amanda rejection may continue', () => {
	const rejected = { ...receipt(recipients[0], 'rejected'), failure_reason: 'recipient_rejected' }
	assert.equal(helpers.matchesReceipt(rejected, recipients[0]), true)
	assert.match(helpers.receiptLabel(rejected), /收件地址被拒收/)
	assert.equal(helpers.ordinaryRejection(rejected), true)
	for (const bad of [
		{ channel: 'directmail' }, { state: 'unknown' }, { failure_reason: 'transport' },
		{ failure_reason: 'ali_frequency' }, { failure_reason: 'auth_failed' }, { bounce_reason: 'ali_spam' },
		{ sent_at: 1 }, { replied_at: 1 }, { bounced_at: 1 },
		{ bounce_reason: 'invalid_address' }, { failure_reason: undefined }, { failure_reason: 'rejected' },
	]) assert.equal(helpers.ordinaryRejection({ ...rejected, ...bad }), false)
})

test('ordinary refusals have no batch cutoff, every submission has a prior mark, and lost results never retry', async () => {
	const eligible = Array.from({ length: 102 }, (_, i) => 'fixture-' + i + '@example.invalid')
	for (const lost of [false, true]) {
		const summary = { review_ids: [8, 9, 10], updated_at: 1733333333 }
		const draft = { recipients: eligible, subject: 'Request', body: 'Details', individual: false, copies: [] }
		const record = { ...summary, version: 12, eligible, draft }
		const server = new Map([['8,9,10', record]])
		const status = { ...pacing, interval_seconds: 180, daily_limit: 102, remaining: 102, bounce_24h: 115 }
		let time = Date.now()
		const stamps = []
		const premarked = []
		const { page, dispatches, draftCalls, calls } = await mount({
			server, status, withoutSelection: true, clock: { now: () => time },
			timer(callback, delay) {
				if (delay > 500 || !stamps.length) return setTimeout(callback, delay)
				time += delay
				queueMicrotask(callback)
			},
			dispatch(input) {
				const i = input.index
				premarked.push(record.attempted?.at(-1))
				stamps.push(time)
				if (i === 100 && lost) throw new Error('offline')
				const rejected = i < 101
				return {
					...receipt(eligible[i], rejected ? 'rejected' : 'accepted', i + 1),
					...(rejected ? { failure_reason: 'recipient_rejected' } : {}),
					interval_seconds: 180, next_send_at: Math.ceil(time / 1000) + 180,
				}
			},
		})
		await page.openDraft(summary)
		await review(page)
		const statusReads = calls.filter(c => c.action === 'amanda_status').length
		await page.send()
		const submitted = lost ? 101 : 102
		const attempted = eligible.slice(0, submitted)
		assert.deepEqual(premarked, attempted)
		assert.deepEqual(draftCalls.filter(c => c.action === 'mark').map(c => c.recipient), attempted)
		assert.deepEqual(dispatches().map(c => c.input.recipients[c.input.index]), attempted)
		assert.equal(calls.filter(c => c.action === 'amanda_status').length - statusReads, submitted - 1)
		assert.ok(stamps.slice(1).every((stamp, i) => stamp - stamps[i] >= 180_000))
		assert.equal(page.skippedCount.value, 0)
		assert.equal(page.rejectedCount.value, lost ? 100 : 101)
		if (lost) assert.match(page.message.value, /未能确认最后一封.*未提交 1 封/)
		else assert.match(page.message.value, /已受理 1 封，已拒收 101 封，未提交 0 封/)
		await page.refresh()
		assert.equal(page.checkpoint.value.attempted, submitted)
		assert.deepEqual([...page.checkpoint.value.remaining], eligible.slice(submitted))
		await page.send()
		assert.equal(dispatches().length, submitted)
	}
})

test('rejection never skips pacing or overrides a hold, conflicting signals, or DirectMail', async () => {
	for (const mode of ['no timing', 'policy', 'directmail', 'hold']) {
		let time = Date.now()
		const status = { ...pacing, ...directStatus, interval_seconds: 180 }
		if (mode === 'no timing') delete status.interval_seconds
		const { page, dispatches, draftCalls } = await mount({
			status,
			clock: { now: () => time },
			timer(callback, delay) {
				if (delay > 500) return setTimeout(callback, delay)
				time += delay
				queueMicrotask(callback)
			},
			dispatch(input) {
				if (mode === 'hold') Object.assign(status, pausing)
				return {
					...receipt(input.recipients[input.index], 'rejected'),
					failure_reason: 'recipient_rejected',
					...(mode === 'policy' ? { bounce_reason: 'ali_spam' } : {}),
					...(mode === 'no timing' ? {} : { next_send_at: Math.ceil(time / 1000) + 180 }),
				}
			},
		})
		page.direct.value = mode === 'directmail'
		await review(page)
		await page.send()
		assert.equal(dispatches().length, 1)
		assert.equal(draftCalls.filter(c => c.action === 'mark').length, 1)
		assert.match(page.message.value, mode === 'hold' ? /限制发信频率/ : mode === 'no timing' ? /发送间隔/ : /拒收/)
	}
})

test('only a confirmed invalid destination can be skipped, with full cooldown and a fresh guard before marking the next address', async () => {
	for (const pause of [false, true]) {
		let time = Date.now()
		const stamps = []
		const status = { ...pacing, interval_seconds: 180 }
		const { page, calls, draftCalls } = await mount({
			status,
			clock: { now: () => time },
			timer(callback, delay) {
				if (!stamps.length || delay > 500) return setTimeout(callback, delay)
				time += delay
				queueMicrotask(callback)
			},
			dispatch(input) {
				stamps.push(time)
				if (input.index === 1 && pause) Object.assign(status, pausing)
				const email = input.recipients[input.index]
				const row = input.index === 1
					? { ...receipt(email, 'rejected', 2), failure_reason: 'invalid_address' }
					: receipt(email, 'accepted', input.index + 1)
				return { ...row, interval_seconds: 180, next_send_at: Math.ceil(time / 1000) + 180 }
			},
		})
		await review(page)
		await page.send()
		assert.equal(stamps.length, pause ? 2 : 3)
		assert.equal(page.skippedCount.value, 1)
		assert.equal(page.acceptedCount.value, pause ? 1 : 2)
		assert.equal(calls.filter(c => c.action === 'amanda_status').length, 3)
		assert.equal(draftCalls.filter(c => c.action === 'mark').length, stamps.length)
		assert.ok(time >= stamps[0] + 360_000)
		if (pause) assert.match(page.message.value, /限制发信频率/)
		else assert.match(page.message.value, /已受理 2 封，已跳过无效地址 1 个，未提交 0 封/)
	}
})

test('failures stay distinguishable after refresh, unsafe classifications never continue', async () => {
	for (const [reason, label] of [
		['ali_frequency', /限制发信频率/],
		['ali_spam', /反垃圾/],
		['transport', /连接或传输失败/],
		['auth_failed', /登录失败/],
		['configuration', /配置或内容/],
		['unknown', /结果不明/],
		['rejected', /拒收/],
		[undefined, /未记录具体原因/],
	]) {
		const row = {
			...receipt(recipients[0], reason === 'unknown' ? 'unknown' : 'rejected'),
			failure_reason: reason,
		}
		const status = { receipts: [] }
		const { page, dispatches } = await mount({
			status,
			dispatch() {
				status.receipts.push(row)
				return row
			},
		})
		await review(page)
		await page.send()
		assert.equal(dispatches().length, 1)
		assert.match(page.message.value, label)
		await page.refresh()
		assert.match(page.blocked.value.get(row.recipient), label)
		assert.equal(dispatches().length, 1)
	}
	const r = receipt(recipients[0], 'rejected')
	for (const bad of [
		{ tracking: 'true' },
		{ channel: 'other' },
		{ failure_reason: 'provider text' },
		{ failure_reason: 'invalid_address', state: 'accepted' },
		{ failure_reason: 'invalid_address', state: 'unknown' },
		{ failure_reason: 'invalid_address', state: 'sending' },
		{ failure_reason: 'recipient_rejected', state: 'accepted' },
		{ failure_reason: 'recipient_rejected', state: 'unknown' },
	]) assert.equal(helpers.matchesReceipt({ ...r, ...bad }, r.recipient), false)
	assert.equal(helpers.skipInvalid({ ...r, failure_reason: 'invalid_address', bounce_reason: 'ali_spam' }), false)
})

test('saved 100-person draft with 9 acceptances and 1 rejection reopens safely on another device, resume never repeats the 10', async () => {
	const eligible = Array.from({ length: 100 }, (_, n) => 'item-' + n + '@example.invalid')
	const copies = eligible.map((recipient, i) => ({ recipient, subject: 'Subject ' + i, body: 'Letter ' + i }))
	const draft = {
		recipients: eligible, subject: 'Enquiry', body: 'Reply', design: layout, individual: true, copies,
	}
	const summary = { review_ids: [8, 9], updated_at: 1733333333 }
	const server = new Map([['8,9', { ...summary, version: 12, eligible, attempted: [eligible[9]], draft }]])
	const status = {
		tracking_available: true, daily_limit: 100, remaining: 90,
		receipts: eligible.slice(0, 10).map((email, i) => ({
			...receipt(email, i === 9 ? 'rejected' : 'accepted', i + 1),
			tracking: true,
			...(i === 9 ? {} : { sent_at: 1733333000 + i }),
			...(i === 2 ? { bounce_reason: 'invalid_address' } : {}),
		})),
	}
	let time = Date.now()
	const stamps = []
	const { page, dispatches, calls } = await mount({
		server, status, withoutSelection: true,
		globalStatus: { ...pacing, interval_seconds: 180 },
		clock: { now: () => time },
		timer(callback, delay) {
			if (delay > 500 || !stamps.length) return setTimeout(callback, delay)
			time += delay
			queueMicrotask(callback)
		},
		preview(input) {
			const expires_at = Math.floor(time / 1000) + 600
			return prepare(input, {
				...status, interval_seconds: 180, expires_at, fingerprint: expires_at + '.' + 'a'.repeat(64),
			})
		},
		dispatch(input) {
			stamps.push(time)
			const row = {
				...receipt(input.recipients[input.index], 'accepted', 10 + stamps.length),
				tracking: true, interval_seconds: 180, sent_at: Math.floor(time / 1000),
				next_send_at: Math.ceil(time / 1000) + 180,
			}
			status.receipts.push(row)
			return row
		},
	})
	await page.openDraft(summary)
	for (let i = 0; i < 2; i++) {
		await page.refresh()
		assert.deepEqual([...page.selected.value], eligible.slice(10))
		assert.equal(page.checkpoint.value.attempted, 10)
		assert.equal(page.tracking.value, false)
	}
	await page.selectUnsubmitted()
	assert.equal(page.tracking.value, true)
	assert.equal(page.input.value.resume_only, true)
	assert.deepEqual([...page.available.value], eligible.slice(10))
	assert.equal(page.batchReviewed.value, false)
	assert.equal(page.approved.value, false)
	await page.send()
	assert.equal(dispatches().length, 0)
	await review(page)
	assert.equal(page.prepared.value.personalized[0].body, 'Letter 10')
	assert.equal(page.prepared.value.design.blocks[3].href, layout.blocks[3].href)
	assert.equal(page.exceedsWindow.value, false)
	await page.send()
	assert.equal(stamps.length, 90)
	assert.ok(stamps.at(-1) - stamps[0] >= 267 * 60_000)
	assert.equal(calls.filter(c => c.action === 'amanda_preview').length, 1)
	assert.ok(stamps.slice(1).every((stamp, i) => stamp - stamps[i] >= 180_000))
	const sent = dispatches().map(({ input }) => input.recipients[input.index])
	assert.deepEqual(sent, eligible.slice(10))
	assert.ok(dispatches().every(({ input }) => input.resume_only && input.tracking && input.confirmed))
	assert.equal(page.checkpoint.value.remaining.length, 0)
})

test('resume reconciles the stopped tab before selecting and never expands the original selection', async () => {
	const status = { receipts: [] }
	const server = new Map()
	const { page, dispatches } = await mount({
		status, server,
		dispatch(input) {
			const row = { ...receipt(input.recipients[input.index], 'rejected'), failure_reason: 'transport' }
			status.receipts.push(row)
			return row
		},
	})
	page.selected.value = [recipients[2], recipients[0]]
	await review(page)
	await page.send()
	assert.equal(page.needsRefresh.value, true)
	await page.selectUnsubmitted()
	assert.equal(page.needsRefresh.value, false)
	assert.equal(page.input.value.resume_only, true)
	assert.deepEqual([...page.selected.value], [recipients[0]])
	assert.deepEqual([...page.withinLimit.value], [recipients[0]])
	assert.equal(page.batchReviewed.value, false)
	await page.send()
	assert.equal(dispatches().length, 1)
	await page.refresh()
	server.get('8').draft.recipients = [...recipients]
	await page.refresh()
	assert.equal(page.input.value.resume_only, true)
	assert.deepEqual([...page.selected.value], [recipients[0]])
	assert.deepEqual([...page.withinLimit.value], [recipients[0]])
	page.leaveResume()
	assert.equal('resume_only' in page.input.value, false)
	assert.ok(page.available.value.includes(recipients[1]))
})

test('new attempts between interruption and refresh require a new selection, and cannot reappear in the preview', async () => {
	const status = { receipts: [] }
	const { page, dispatches } = await mount({ status, dispatch: () => receipt(recipients[0], 'unknown') })
	await review(page)
	await page.send()
	const seen = { ...receipt(recipients[1]), sent_at: 1733333000 }
	status.receipts.push(seen)
	await page.selectUnsubmitted()
	assert.match(page.message.value, /重新核对续发人数/)
	assert.equal(page.resumeOnly.value, false)
	await page.selectUnsubmitted()
	assert.deepEqual([...page.selected.value], [recipients[2]])
	assert.equal(dispatches().length, 1)
	const input = { ...page.input.value, batch_reviewed: true }
	for (const extra of [
		{ resume_only: undefined },
		{ resume_only: false },
		{ receipts: [{ ...seen, recipient: recipients[2] }], last_sent_at: [seen.sent_at] },
	]) {
		assert.throws(() => helpers.readPreview(prepare(input, extra), input, recipients, settings, Date.now()/1000))
	}
})

test('DirectMail resume is signed into a scheduled draft without changing channel', async () => {
	const status = { ...directStatus, receipts: [] }
	const { page, calls, dispatches } = await mount({
		status,
		dispatch(input) {
			const row = { ...receipt(input.recipients[input.index], 'rejected'), channel: 'directmail' }
			status.receipts.push(row)
			return row
		},
		schedule({draft}) {
			return {
				id: 3, items: [{
					id: 3, subject: draft.subject, send_at: draft.send_at, total: 2,
					channel: draft.channel, accepted: 0, state: 'pending', reason: '',
				}],
			}
		},
	})
	page.direct.value = true
	await review(page)
	await page.send()
	await page.refresh()
	page.direct.value = false
	await page.selectUnsubmitted()
	assert.equal(page.direct.value, true)
	page.timing.value = tomorrow()
	await review(page)
	await page.schedule()
	const payload = calls.find(c => c.action === 'amanda_schedule').input.draft
	assert.equal(payload.resume_only, true)
	assert.equal(payload.channel, 'directmail')
	assert.deepEqual(payload.recipients, recipients.slice(1))
	assert.equal(dispatches().length, 1)
})

// Inter-envelope failures must never replay a recipient mark or a dispatch.
async function runPacedScenario(mode) {
	let time = Math.floor(Date.now() / 1000) * 1000
	const start = time
	const reads = []
	let session
	let expire
	const status = { ...pacing, interval_seconds: 180 }
	session = await mount({
		status,
		clock: { now: () => time },
		timer(callback, delay) {
			if (!session?.dispatches().length || delay > 500) {
				if (delay === 20000) expire = callback
				return setTimeout(callback, delay)
			}
			time += delay
			if (reads.length && session.page.retryNumber.value) {
				if (mode === 'stop') session.page.stopping.value = true
				if (mode === 'leave') session.unmount()
				if (mode === 'expired') time += 3600000
			}
			queueMicrotask(callback)
		},
		globalStatus(signal, policy) {
			reads.push({ seconds: (time - start) / 1000, policy })
			if (mode === 'forbidden') throw new health.NoAccess(403)
			if (mode === 'malformed') return { ...status, interval_seconds: -1 }
			if (mode === 'timeout' && reads.length === 1) {
				time += 20000
				expire()
				signal.throwIfAborted()
			}
			if (mode === 'exhausted' || reads.length <= (mode === 'recover' ? 3 : 1))
				throw new health.StatusReadUnavailable()
			if (mode === 'pause') return pausing
			if (mode === 'quota') return { ...status, remaining: 0 }
			return status
		},
		dispatch(input) {
			return {
				...receipt(input.recipients[input.index], 'accepted', input.index + 1),
				interval_seconds: 180,
				next_send_at: time / 1000 + 180,
			}
		},
	})
	await review(session.page)
	await session.page.send()
	const sent = session.dispatches().map(call => call.input.index)
	const marks = session.draftCalls.filter(call => call.action === 'mark').map(call => call.recipient)
	assert.deepEqual(marks, sent.map(i => recipients[i]), mode)
	return { reads, sent, page: session.page }
}

test('paced status recovery delays only reads and preserves each 180-second interval', async () => {
	for (const [mode, expected] of [
		['recover', [180, 185, 200, 230, 410]],
		['timeout', [180, 205, 385]],
	]) {
		const { reads, sent, page } = await runPacedScenario(mode)
		assert.deepEqual(reads.map(read => read.seconds), expected, mode)
		assert.ok(reads.every(read => read.policy === 'paced-status'))
		assert.deepEqual(sent, [0, 1, 2])
		assert.equal(page.retryNumber.value, 0)
	}
})

test('a failed or cancelled status check leaves the next address untouched', async () => {
	for (const [mode, n, wording] of [
		['exhausted', 4, /重试 3 次/],
		['stop', 1, /已按要求停止/],
		['expired', 1, /发送中断超时/],
		['leave', 1],
		['forbidden', 1, /当前账号/],
		['malformed', 1, /无法核实/],
		['pause', 2, /限制发信频率/],
		['quota', 2, /额度/],
	]) {
		const { reads, sent, page } = await runPacedScenario(mode)
		assert.deepEqual(sent, [0], mode)
		assert.equal(reads.length, n, mode)
		if (wording) {
			assert.match(page.message.value, wording, mode)
			assert.match(page.message.value, /未提交 2 封/, mode)
		}
	}
})

import test from 'node:test'
import * as amanda from '../src/views/market/task/amanda.ts'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import * as groups from '../src/views/mail-groups/groups.ts'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const model = await moduleAt('mail-replies/thread.ts', { '../market/task/amanda': amanda })
const thread = {
	id: 'ws-' + 'c'.repeat(32),
	recipient: 'first@example.invalid',
	subject: 'Re: Catalog',
	can_reply: true,
	block_reason: '',
	updated_at: 1700000000,
	messages: [{ id: '1', at: 1700000000, direction: 'in', body: 'A question.', state: 'received' }],
}
const other = { ...thread, id: 'ws-' + 'd'.repeat(32), recipient: 'other@example.invalid' }
const settings = {
	threads: [thread, other],
	remaining: 45,
	daily_limit: 50,
	scanned: 0,
	synced: 0,
}
function prepared(input) {
	const expires_at = Math.floor(Date.now() / 1000) + 600
	return {
		...input,
		recipient: thread.recipient,
		subject: thread.subject,
		footer: 'Fixture',
		sender: amanda.mailbox,
		expires_at,
		fingerprint: expires_at + '.' + 'a'.repeat(64),
	}
}
function groupResult(input, recipients = [thread.recipient]) {
	return {
		groups: [{ id: 17, name: '展会', count: recipients.length, version: 1 }],
		group_id: input.group_id ?? 0,
		recipients: input.group_id ? recipients : [],
	}
}
const status = {
	unread: 2,
	revision: 'a',
	last_sync: 1700000000,
	sync_error: false,
	auto_sync: true,
	ai_enabled: true,
}
async function fixture({ list, preview, dispatch, group = groupResult, read, confirm } = {}) {
	const user = vue.reactive({ isLogin: true, login: { token: 'fixture' } })
	const calls = []
	const groupCalls = []
	const inbox = vue.shallowRef({ ...status })
	const inboxCalls = []
	let unmount, leave
	const page = await componentAt(
		'mail-replies/index.vue',
		{},
		{
			vue: {
				...vue,
				onMounted() {},
				onUnmounted(fn) {
					unmount = fn
				},
			},
			'vue-router': {
				onBeforeRouteLeave(fn) {
					leave = fn
				},
			},
			'@/store': { useUserStore: () => user, useGlobalStore: () => ({ isCollapse: false }) },
			'../market/task/amanda': amanda,
			'@/views/mail-groups/GroupManager.vue': {},
			'@/views/mail-groups/QuickGroups.vue': {},
			'../market/task/components/AmandaWriter.vue': {},
			'@/views/mail-groups/groups': groups,
			'./thread': model,
			'./ReplySettings.vue': {},
			'./inbox': {
				inbox,
				async refreshInbox(input) {
					inboxCalls.push(input ? JSON.parse(JSON.stringify(input)) : 'status')
					return read ? read(input) : true
				},
			},
			'@/views/overview/mail-health': {
				...health,
				requestHealth: async (action, input, token, signal) => {
					assert.equal(token, 'fixture')
					assert.equal(signal.aborted, false)
					if (action === 'amanda_groups') {
						groupCalls.push(JSON.parse(JSON.stringify(input)))
						return group(input)
					}
					calls.push([action, JSON.parse(JSON.stringify(input))])
					if (action === 'amanda_threads') return list ? list(input) : settings
					if (action === 'amanda_reply_preview') return preview ? preview(input) : prepared(input)
					if (action === 'amanda_reply_dispatch') return dispatch(input)
					throw new Error('Unknown action')
				},
			},
		},
		{ window: { setTimeout, clearTimeout, confirm }, TextEncoder, AbortController }
	)
	await page.load(false)
	return { calls, groupCalls, page, user, unmount, leave, inbox, inboxCalls }
}
const settle = () => new Promise(resolve => setImmediate(resolve))

const prefs = await moduleAt('mail-replies/preferences.ts', {})
const manual = { mode: 'manual', version: 0, presets: [], selected: 0, instruction: '' }
const greeting = { name: 'Greeting', body: 'Hello' }
async function preferencesFixture(save) {
	const user = vue.reactive({ isLogin: true, login: { token: 'test' } })
	const requests = []
	const inbox = vue.shallowRef({ ...status })
	const page = await componentAt(
		'mail-replies/ReplySettings.vue',
		{ disabled: false },
		{
			vue: { ...vue, onBeforeUnmount() {} },
			'./preferences': prefs,
			'./inbox': { inbox, refreshInbox() {} },
			'@/store': { useUserStore: () => user },
			'@/views/overview/mail-health': {
				...health,
				requestHealth: async (action, input) => {
					assert.equal(action, 'amanda_preferences')
					if (input.action === 'get') return manual
					requests.push(JSON.parse(JSON.stringify(input)))
					return save ? save(input) : { ...input, version: 1 }
				},
			},
		},
		{ window: { setTimeout, clearTimeout }, AbortController }
	)
	await settle()
	await page.open()
	return { page, requests, user, inbox }
}
test('settings validate limits, unique names, selected index and availability', () => {
	for (const patch of [
		{ version: -1 },
		{ mode: 'invalid' },
		{ presets: null },
		{ mode: 'preset' },
		{ selected: 1 },
		{ presets: [greeting, { name: 'GREETING', body: 'hello' }] },
		{ presets: [{ name: 'x'.repeat(31), body: 'hi' }] },
		{ presets: [{ name: 'a', body: 'x'.repeat(2001) }] },
		{ presets: Array.from({ length: 11 }, (_, i) => ({ name: String(i), body: 'x' })) },
		{ instruction: 'a'.repeat(1001) },
	])
		assert.throws(() => prefs.readPreferences({ ...manual, ...patch }))
	assert.equal(prefs.availability('manual'), '')
	assert.match(prefs.availability('preset', { ...status, auto_sync: false }), /自动同步/)
	assert.equal(prefs.availability('ai', { ...status, ai_enabled: false }), 'AI 回复未启用')
})
test('manual mode remains usable when AI is disabled, even with a stale suggestion', async () => {
	const { page, requests, inbox } = await preferencesFixture()
	inbox.value = { ...status, ai_enabled: false }
	assert.equal(page.modes.value.join(','), 'manual,preset')
	assert.equal(page.form.value.mode, 'manual')
	page.form.value.mode = 'ai'
	await page.submit()
	assert.equal(requests.length, 0)
	page.form.value.mode = 'manual'
	await page.submit()
	assert.equal(requests[0].mode, 'manual')
	const editor = await fixture({
		list: () => ({
			...settings,
			threads: [{ ...thread, draft: 'Old AI text', draft_state: 'ready' }],
		}),
	})
	editor.inbox.value = { ...status, ai_enabled: false }
	assert.equal(editor.page.draft.value, '')
	editor.page.draft.value = 'Manual response'
	assert.equal(editor.page.canPreview.value, true)
})
test('automatic modes require two confirmations, editing invalidates review, logout discards a delayed save', async () => {
	for (const mode of ['preset', 'ai']) {
		const pending = Promise.withResolvers()
		const { page, requests, user } = await preferencesFixture(() => pending.promise)
		assert.equal(page.form.value.mode, 'manual')
		page.add()
		Object.assign(page.preset.value, greeting)
		page.form.value.mode = mode
		await page.submit()
		assert.equal(requests.length, 0)
		page.form.value.instruction = 'Be concise'
		await page.submit()
		assert.equal(requests.length, 0)
		const task = page.submit()
		await page.submit()
		assert.deepEqual(requests, [
			{
				...manual,
				mode,
				action: 'save',
				confirmed: true,
				presets: [greeting],
				instruction: 'Be concise',
			},
		])
		user.isLogin = false
		pending.resolve({ ...requests[0], version: 1 })
		await task
		assert.equal(page.current.value, undefined)
		assert.equal(page.form.value, undefined)
	}
})
test('inserting a preset requires explicit replacement and stays scoped to the same customer', async () => {
	const { page, calls } = await fixture()
	page.preferences.value = { ...manual, presets: [greeting] }
	page.draft.value = 'old'
	page.selectPreset({ target: { value: '0' } })
	assert.equal(page.draft.value, 'old')
	assert.equal(page.canPreview.value, false)
	page.choose(other.id)
	page.replaceDraft()
	assert.equal(page.draft.value, '')
	page.choose(thread.id)
	page.selectPreset({ target: { value: '0' } })
	page.replaceDraft()
	assert.equal(page.draft.value, 'Hello')
	assert.equal(calls.length, 1)
})

test('only explicit selection marks the displayed incoming high-water ID and never auto-reads new mail', async () => {
	const last = '9007199254740993'
	const message = (id, direction = 'in') => ({ ...thread.messages[0], direction, id })
	const row = {
		...thread,
		unread: 2,
		messages: [message(last), message('9007199254740992'), message('9007199254740994', 'out')],
	}
	const { page, inboxCalls, inbox, calls } = await fixture({
		list: () => ({ ...settings, threads: [row, other] }),
	})
	assert.equal(page.active.value.id, thread.id)
	assert.deepEqual(inboxCalls, [])
	await page.choose(thread.id)
	assert.deepEqual(inboxCalls, [{ thread_id: thread.id, through_id: last }])
	await settle()
	inbox.value = { ...status, revision: 'new' }
	await settle()
	assert.equal(inboxCalls.length, 1)
	assert.ok(calls.every(([kind, args]) => kind === 'amanda_threads' && args.sync === false))
	const failed = await fixture({ list: () => ({ ...settings, threads: [row] }), read: () => false })
	await failed.page.markRead()
	assert.match(failed.page.problem.value, /未能标记已读/)
	assert.equal(failed.page.active.value.unread, 2)
})

test('ready drafts appear only for the latest inbound message and never overwrite manual edits', async () => {
	let row = { ...thread, draft: 'not ready', draft_state: 'pending' }
	const { page, inbox, calls, inboxCalls, user } = await fixture({
		list: () => ({ ...settings, threads: [row, other] }),
	})
	assert.equal(page.draft.value, '')
	assert.match(page.draftHint.value, /正在拟写/)
	row = { ...row, draft: 'AI generated', draft_state: 'ready' }
	inbox.value = { ...status, revision: 'b' }
	await settle()
	assert.equal(page.draft.value, 'AI generated')
	page.discardSuggestion()
	await page.load(false)
	assert.equal(page.draft.value, '')
	assert.equal(page.canPreview.value, false)
	row = {
		...row,
		draft: 'New suggestion',
		messages: [...row.messages, { ...row.messages[0], id: '13' }],
	}
	inbox.value = { ...status, revision: 'c' }
	await settle()
	assert.equal(page.draft.value, 'New suggestion')
	page.draft.value = 'My own text'
	row = {
		...row,
		draft: 'Another suggestion',
		messages: [...row.messages, { ...row.messages[0], id: '14' }],
	}
	inbox.value = { ...status, revision: 'd' }
	await settle()
	assert.equal(page.draft.value, 'My own text')
	page.choose(other.id)
	assert.equal(page.draft.value, '')
	page.choose(thread.id)
	assert.equal(page.draft.value, 'My own text')
	assert.deepEqual(inboxCalls, [])
	assert.ok(calls.every(([kind, args]) => kind === 'amanda_threads' && !args.sync))
	user.isLogin = false
	assert.equal(page.draft.value, '')
	assert.equal(page.dismissed.value.size, 0)
})

test('an inbox change during preview requires a new review, preserves text and never dispatches', async () => {
	let row = { ...thread, draft: 'Suggested text', draft_state: 'ready' }
	const { page, inbox, calls } = await fixture({ list: () => ({ ...settings, threads: [row] }) })
	await page.preview()
	row = { ...row, draft: 'New suggestion' }
	inbox.value = { ...status, revision: 'b' }
	await settle()
	await page.send()
	assert.equal(page.prepared.value.body, 'Suggested text')
	assert.equal(calls.length, 2)
	assert.equal(page.needsRefresh.value, true)
	page.edit()
	await settle()
	assert.equal(page.draft.value, 'Suggested text')
	assert.equal(page.prepared.value, undefined)
	assert.equal(page.canPreview.value, true)
	assert.equal(page.active.value.draft, 'New suggestion')
	assert.ok(calls.every(([a]) => a !== 'amanda_reply_dispatch'))
})

test('malformed draft metadata fails closed and an older automatic refresh cannot replace a newer one', async () => {
	for (const extra of [{ unread: -1 }, { draft: 42 }, { draft_state: 'sent' }]) {
		assert.throws(() => model.readThreads({ ...settings, threads: [{ ...thread, ...extra }] }))
	}
	const pending = Promise.withResolvers()
	let count = 0
	const { page, inbox } = await fixture({
		list: () => (++count === 2 ? pending.promise : settings),
	})
	inbox.value = { ...status, revision: 'second' }
	await settle()
	inbox.value = { ...status, revision: 'third' }
	await settle()
	pending.resolve({ ...settings, remaining: 0 })
	await settle()
	assert.equal(page.list.value.remaining, settings.remaining)
	assert.equal(count, 3)
})

test('only explicit visible, unique customers can be grouped and clicks never read a thread', async () => {
	const repeated = {
		...thread,
		id: 'ws-' + 'a'.repeat(32),
		recipient: thread.recipient.toUpperCase(),
	}
	const { page, calls, inboxCalls, unmount } = await fixture({
		list: () => ({ ...settings, threads: [thread, other, repeated] }),
	})
	assert.equal(page.filtered.value.length, 3)
	assert.equal(page.groupRecipients.value.length, 0)
	page.draft.value = 'preserve this reply'
	const opened = []
	page.groupManager.value = { openFor: email => opened.push(email) }
	page.toggleCustomer(thread.recipient)
	page.groupOne(other.recipient)
	page.groupOne('not-in-results@example.invalid')
	assert.deepEqual(opened, [other.recipient])
	assert.equal(page.groupRecipients.value.join(), thread.recipient)
	assert.equal(page.allChecked.value, false)
	page.toggleAllCustomers()
	assert.equal(page.allChecked.value, true)
	assert.equal(page.groupRecipients.value.join(), [thread.recipient, other.recipient].join())
	page.search.value = 'first'
	assert.equal(page.groupRecipients.value.join(), thread.recipient)
	page.search.value = ''
	assert.equal(page.allChecked.value, false)
	assert.equal(page.groupRecipients.value.join(), thread.recipient)
	page.toggleCustomer(repeated.recipient)
	assert.equal(page.groupRecipients.value.length, 0)
	page.toggleAllCustomers()
	page.toggleAllCustomers()
	assert.equal(page.groupRecipients.value.length, 0)
	page.toggleCustomer(other.recipient)
	assert.equal(page.selectedId.value, thread.id)
	assert.equal(page.draft.value, 'preserve this reply')
	assert.deepEqual(inboxCalls, [])
	assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
	await page.preview()
	page.toggleAllCustomers()
	page.toggleCustomer(other.recipient)
	page.groupOne(thread.recipient)
	assert.equal(page.groupRecipients.value.join(), other.recipient)
	assert.deepEqual(opened, [other.recipient])
	unmount()
	assert.equal(page.checkedCustomers.value.size, 0)
})

test('group filter and search intersect without switching drafts, syncing or sending', async () => {
	let addresses = ['FIRST@example.invalid']
	const { page, groupCalls, calls } = await fixture({
		group: input => groupResult(input, addresses),
	})
	assert.deepEqual(groupCalls, [{ action: 'list' }])
	page.draft.value = 'draft for first'
	await page.refreshGroups(17)
	assert.equal(page.groupRecipients.value.length, 0)
	page.toggleCustomer(thread.recipient)
	assert.equal(page.filtered.value.length, 1)
	assert.equal(page.groupRecipients.value.join(), thread.recipient)
	page.search.value = 'other'
	assert.equal(page.filtered.value.length, 0)
	assert.equal(page.groupRecipients.value.length, 0)
	page.search.value = ''
	addresses = [other.recipient]
	await page.refreshGroups()
	assert.deepEqual(groupCalls.slice(-2), [{ action: 'list' }, { action: 'members', group_id: 17 }])
	assert.equal(page.filtered.value[0].id, other.id)
	assert.equal(page.groupRecipients.value.length, 0)
	assert.equal(page.canPreview.value, false)
	page.choose(other.id)
	assert.equal(page.draft.value, '')
	await page.refreshGroups(0)
	assert.equal(page.filtered.value.length, 2)
	page.choose(thread.id)
	assert.equal(page.draft.value, 'draft for first')
	assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
	await page.preview()
	await page.refreshGroups(17)
	assert.equal(page.groupId.value, 0)
	assert.equal(page.prepared.value.recipient, thread.recipient)
})

test('a missing or mismatched group never leaks another group, stale responses are discarded', async () => {
	const pending = Promise.withResolvers()
	let mode = 'wrong'
	const { page, user } = await fixture({
		group: input => {
			if (mode === 'deleted') return { groups: [], group_id: 0, recipients: [] }
			if (input.group_id && mode === 'wrong') return groupResult({})
			if (input.group_id && mode === 'pending') return pending.promise
			return groupResult(input)
		},
	})
	await page.refreshGroups(17)
	assert.match(page.groupProblem.value, /无法读取客户分组/)
	assert.equal(page.filtered.value.length, 0)
	mode = 'deleted'
	await page.refreshGroups()
	assert.match(page.groupProblem.value, /分组已删除/)
	assert.equal(page.groupId.value, 0)
	mode = 'pending'
	await page.refreshGroups()
	const loading = page.refreshGroups(17)
	user.isLogin = false
	pending.resolve(groupResult({ group_id: 17 }))
	await loading
	assert.equal(page.groups.value.length, 0)
	assert.equal(page.members.value.size, 0)
	assert.equal(page.active.value, undefined)
})

test('rapid group edits refresh the latest membership and never cancel a reply', async () => {
	const pending = Promise.withResolvers()
	let delay = false
	let addresses = [thread.recipient]
	const { page, calls } = await fixture({
		group: input => (delay ? pending.promise : groupResult(input, addresses)),
	})
	await page.refreshGroups(17)
	page.draft.value = 'keep draft'
	delay = true
	const stale = page.refreshGroups()
	assert.equal(page.stage.value, 'updatingGroups')
	assert.equal(page.canPreview.value, false)
	delay = false
	addresses = [other.recipient]
	await page.refreshGroups()
	pending.resolve(groupResult({}))
	await stale
	assert.equal(page.filtered.value[0].recipient, other.recipient)
	assert.equal(page.active.value, undefined)
	assert.equal(page.stage.value, 'idle')
	assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
	await page.refreshGroups(0)
	await page.preview()
	await page.refreshGroups()
	assert.equal(page.prepared.value.body, 'keep draft')
})

test('opening or refreshing reads local threads, sync is explicit, drafts never cross recipients or sign-ins', async () => {
	const { page, user, calls } = await fixture()
	assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
	page.draft.value = 'First message'
	page.choose(other.id)
	assert.equal(page.draft.value, '')
	page.draft.value = 'Other message'
	page.choose(thread.id)
	assert.equal(page.draft.value, 'First message')
	await page.load(true)
	assert.deepEqual(calls.at(-1), ['amanda_threads', { sync: true }])
	user.isLogin = false
	assert.equal(page.drafts.value.size, 0)
	assert.equal(page.active.value, undefined)
	assert.equal(page.list.value, undefined)
})

test('reply approval binds recipient, thread, fixed subject, sender, body, expiry and footer', async () => {
	for (const changed of [
		{ recipient: other.recipient },
		{ sender: 'wrong@example.invalid' },
		{ thread_id: other.id },
		{ body: 'unexpected' },
		{ subject: 'changed' },
		{ footer: '' },
		{ expires_at: 1 },
		{ fingerprint: 'bad' },
	]) {
		const { page, calls } = await fixture({
			preview: input => ({ ...prepared(input), ...changed }),
		})
		page.draft.value = '  Reply\r\nText. '
		await page.preview()
		await page.send()
		assert.equal(page.prepared.value, undefined)
		assert.deepEqual(calls.at(-1), [
			'amanda_reply_preview',
			{ thread_id: thread.id, body: 'Reply\nText.' },
		])
	}
})

test('changed draft or session invalidates the preview, stale responses cannot re-enable sending', async () => {
	const { page, calls } = await fixture()
	page.draft.value = 'draft'
	await page.preview()
	page.draft.value = 'new text'
	await page.send()
	assert.equal(calls.length, 2)
	assert.equal(page.prepared.value, undefined)

	const pending = Promise.withResolvers()
	const later = await fixture({ preview: () => pending.promise })
	later.page.draft.value = 'draft'
	const task = later.page.preview()
	later.unmount()
	pending.resolve(prepared({ thread_id: thread.id, body: 'draft' }))
	await task
	assert.equal(later.page.prepared.value, undefined)
	assert.equal(later.page.list.value, undefined)
})

test('only a fresh, explicitly approved reply dispatches once and refreshes local records', async () => {
	const pending = Promise.withResolvers()
	const { page, calls, leave } = await fixture({ dispatch: () => pending.promise })
	page.draft.value = 'reply'
	await page.send()
	await page.preview()
	assert.equal(calls.length, 2)
	page.choose(other.id)
	assert.equal(page.active.value.id, thread.id)
	const sent = page.send()
	assert.equal(leave(), false)
	await page.send()
	await page.load(true)
	assert.equal(calls.length, 3)
	assert.deepEqual(calls.at(-1), [
		'amanda_reply_dispatch',
		{
			thread_id: thread.id,
			body: 'reply',
			fingerprint: page.prepared.value.fingerprint,
			confirmed: true,
		},
	])
	pending.resolve({
		recipient: thread.recipient,
		state: 'accepted',
		reference: 'ws-' + 'f'.repeat(32),
	})
	await sent
	await page.send()
	assert.equal(calls.length, 4)
	assert.deepEqual(calls.at(-1), ['amanda_threads', { sync: false }])
	assert.equal(leave(), true)
	assert.equal(page.draft.value, '')
	assert.match(page.notice.value, /已受理/)
})

test('ambiguous or mismatched receipts never retry or continue a conversation automatically', async () => {
	for (const dispatch of [
		() => {
			throw new Error('network')
		},
		() => ({ recipient: other.recipient, state: 'accepted', reference: 'ws-' + '1'.repeat(32) }),
		() => ({ recipient: thread.recipient, state: 'unknown', reference: 'ws-' + '1'.repeat(32) }),
	]) {
		const { page, calls } = await fixture({ dispatch })
		page.draft.value = 'reply'
		await page.preview()
		await page.send()
		page.draft.value = 'again'
		await page.preview()
		await page.send()
		assert.match(page.reason.value, /待核实/)
		assert.equal(calls.filter(([a]) => a === 'amanda_reply_dispatch').length, 1)
	}
})

test('disabled, uncertain, over-quota and malformed conversations fail closed', async () => {
	for (const patch of [
		{ remaining: 0 },
		{ threads: [{ ...thread, can_reply: false }] },
		{ threads: [{ ...thread, block_reason: '已退订' }] },
		{
			threads: [
				{
					...thread,
					messages: [
						...thread.messages,
						{ ...thread.messages[0], id: '2', direction: 'out', state: 'unknown' },
					],
				},
			],
		},
		{ threads: [thread, thread] },
		{ threads: [{ ...thread, id: 'bad' }] },
		{ remaining: 51 },
		{ synced: 1, scanned: 0 },
	]) {
		const { page, calls } = await fixture({ list: () => ({ ...settings, ...patch }) })
		page.draft.value = 'hello'
		await page.preview()
		assert.equal(calls.length, 1)
		assert.ok(page.reason.value)
	}
	const { page } = await fixture()
	page.draft.value = '资'.repeat(10667)
	assert.equal(page.canPreview.value, false)
})

test('global search, older pages and owner supplement never reuse a normal reply confirmation', async () => {
	const root = {
		...thread,
		company: 'Demo Kitchen',
		can_plan: true,
		followup: {
			date: '2030-01-07',
			status: 'open',
			version: 3,
			request: 'Specs',
			note: 'Package details',
		},
		has_more: true,
		before: '13',
		messages: [{ id: '13', direction: 'out', state: 'accepted', body: 'Quote', at: 1700000000 }],
	}
	const { page, calls } = await fixture({
		list: args => ({
			...settings,
			scanned: 80,
			synced: 2,
			total: 101,
			today: '2030-01-07',
			threads: [
				args.history
					? {
							...root,
							has_more: false,
							messages: [{ ...root.messages[0], id: '10', at: 1699999999 }],
						}
					: root,
			],
		}),
	})
	await page.switchView('waiting')
	page.lookup.value = 'Demo'
	await page.searchAll()
	await page.changePage(1)
	assert.deepEqual(calls.at(-1), [
		'amanda_threads',
		{ sync: false, view: 'waiting', query: 'Demo', page: 1 },
	])
	await page.older()
	assert.deepEqual(calls.at(-1), ['amanda_threads', { history: root.id, before: '13' }])
	assert.equal(page.active.value.messages.length, 2)
	page.draft.value = 'Requested specifications'
	await page.preview()
	assert.deepEqual(calls.at(-1), [
		'amanda_reply_preview',
		{ thread_id: root.id, body: page.draft.value, followup_version: 3 },
	])
	assert.equal(page.prepared.value.subject, root.subject)
	assert.ok(!calls.some(([k]) => k.includes('dispatch')))
})

test('an unplanned, paused or not-yet-due outbound thread never offers a direct send', async () => {
	const outbound = {
		...thread,
		can_plan: true,
		messages: [{ id: '9', direction: 'out', state: 'accepted', body: 'Quote', at: 1700000000 }],
	}
	const plan = { status: 'open', version: 1, date: '2030-02-10', request: 'Specs', note: 'Package' }
	for (const patch of [
		{},
		{ followup: { ...plan, paused: 'Customer replied' } },
		{ followup: plan, can_reply: false, block_reason: 'not due' },
		{ followup: { ...plan, status: 'submitted' } },
	]) {
		const { page, calls } = await fixture({
			list: () => ({ ...settings, threads: [{ ...outbound, ...patch }] }),
		})
		page.draft.value = 'Requested'
		await page.preview()
		assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
	}
})

test('only trailing quotes collapse, preserving the original, inline answers and plain text', () => {
	for (const attribution of ['On Sunday Amanda wrote:', 'Amanda 于星期日写道：']) {
		const quote = attribution + '\n> Question?\n> <a href="https://example.invalid">quoted</a>'
		const result = model.splitQuotedReply('Yes please.\n\n' + quote)
		assert.equal(result.message, 'Yes please.')
		assert.equal(result.quote, quote)
	}
	for (const text of ['> Quote\n> only', 'A\n> quote', 'A\n> q\n> q2\nAnswer.', 'Hello']) {
		assert.equal(model.splitQuotedReply(text).message, text)
		assert.equal(model.splitQuotedReply(text).quote, '')
	}
})

test('preset append and AI replacement can be undone without overwriting newer typing or another customer', async () => {
	const { page, calls } = await fixture()
	page.preferences.value = { ...manual, presets: [greeting] }
	page.draft.value = 'My notes.'
	page.selectPreset({ target: { value: '0' } })
	page.replaceDraft(true)
	assert.equal(page.draft.value, 'My notes.\n\nHello')
	assert.equal(page.canUndo.value, true)
	page.undoText()
	assert.equal(page.draft.value, 'My notes.')
	page.applyText('Test draft')
	page.undoText()
	assert.equal(page.draft.value, 'My notes.')
	page.applyText('Test draft')
	page.draft.value = 'Hand edited'
	page.undoText()
	assert.equal(page.draft.value, 'Hand edited')
	page.applyText('Replacement')
	page.choose(other.id)
	page.undoText()
	assert.equal(page.draft.value, '')
	assert.equal(page.canUndo.value, false)
	page.choose(thread.id)
	assert.equal(page.draft.value, 'Replacement')
	assert.deepEqual(calls, [['amanda_threads', { sync: false }]])
})

test('switching customers keeps a private draft; navigation warns before losing it and preview is invalidated on edit', async () => {
	let allowed = false
	const { page, leave, calls, user } = await fixture({ confirm: () => allowed })
	assert.equal(leave(), true)
	page.draft.value = 'My original reply'
	let stopped = false
	page.protectDraft({
		preventDefault() {
			stopped = true
		},
	})
	assert.equal(stopped, true)
	page.choose(other.id)
	assert.equal(page.draft.value, '')
	assert.equal(leave(), false)
	page.choose(thread.id)
	await page.preview()
	assert.equal(page.prepared.value.body, 'My original reply')
	page.edit()
	assert.equal(page.prepared.value, undefined)
	page.draft.value = 'Manual edit'
	await page.send()
	assert.equal(calls.length, 2)
	allowed = true
	assert.equal(leave(), true)
	user.isLogin = false
	assert.equal(page.drafts.value.size, 0)
	assert.equal(page.undo.value, undefined)
})

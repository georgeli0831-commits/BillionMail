import test from 'node:test'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import * as groups from '../src/views/mail-groups/groups.ts'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const amanda = await moduleAt('market/task/amanda.ts', {})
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
async function fixture({ list, preview, dispatch, group = groupResult } = {}) {
	const user = vue.reactive({ isLogin: true, login: { token: 'fixture' } })
	const calls = []
	const groupCalls = []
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
			'@/views/mail-groups/groups': groups,
			'./thread': model,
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
		{ window: { setTimeout, clearTimeout }, TextEncoder, AbortController }
	)
	await page.load(false)
	return { calls, groupCalls, page, user, unmount, leave }
}

test('group filter and search intersect without switching drafts, syncing or sending', async () => {
	let addresses = ['FIRST@example.invalid']
	const { page, groupCalls, calls } = await fixture({
		group: input => groupResult(input, addresses),
	})
	assert.deepEqual(groupCalls, [{ action: 'list' }])
	page.draft.value = 'draft for first'
	await page.refreshGroups(17)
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

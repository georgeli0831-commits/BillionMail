import test from 'node:test'
import assert from 'node:assert/strict'
import { WhatsAppSession } from '../src/views/whatsapp/session.ts'
import {
	manualWorkspaceAvailable,
	pageOffset,
	referenceURL,
	secondsFromMillis,
} from '../src/views/whatsapp/state.ts'
import {
	status,
	identity,
	detail,
	page,
	input,
	note,
	deferred,
	ready,
} from './whatsapp-fixtures.mjs'

test('last selected identity wins when an earlier detail arrives late', async () => {
	const first = deferred()
	const { session, api } = await ready()
	api.get = async id => (id === 1 ? first.promise : detail(id))
	const old = session.select(1)
	await session.select(2)
	first.resolve(detail(1))
	await old
	assert.equal(session.state.detail.identity.id, 2)
	assert.equal(session.state.detailLoading, false)
})
test('stale list response cannot replace current filters', async () => {
	const first = deferred()
	const { session, api } = await ready()
	api.list = async data => (data.query === 'old' ? first.promise : page([identity(2)]))
	const old = session.list(input({ query: 'old' }))
	await session.list(input({ query: 'new' }))
	first.resolve(page([identity(1)]))
	await old
	assert.equal(session.state.list.list[0].id, 2)
})
test('list failure preserves displayed identities and allows retry', async () => {
	const { session, api } = await ready()
	await session.list(input())
	api.list = async () => {
		throw Error('offline')
	}
	await session.list(input({ offset: 20 }))
	assert.equal(session.state.list.list[0].id, 1)
	assert.equal(session.state.listOffset, 0)
	assert.match(session.state.error, /身份读取失败/)
	api.list = async () => page([identity(2)])
	await session.list(input({ offset: 20 }))
	assert.equal(session.state.list.list[0].id, 2)
	assert.equal(session.state.listOffset, 20)
	assert.equal(session.state.error, '')
})
test('detail with mismatched identity fails closed instead of binding another company', async () => {
	const { session, api } = await ready()
	api.get = async () => detail(7)
	await session.select(2)
	assert.equal(session.state.detail, null)
	assert.match(session.state.error, /详情读取失败/)
})
test('initial 50-item server snapshot is paged in 20s without duplicate boundary rows', async () => {
	const rows = Array.from({ length: 60 }, (_, index) => ({ id: index + 1 }))
	const calls = []
	const { session } = await ready({
		get: async id => detail(id, 1, { timeline: page(rows.slice(0, 50), 60) }),
		timeline: async (id, limit, offset) => {
			calls.push({ id, limit, offset })
			return page(rows.slice(offset, offset + limit), 60)
		},
	})
	assert.deepEqual(
		session.state.detail.timeline.list.map(row => row.id),
		rows.slice(0, 20).map(row => row.id)
	)
	await session.page('timeline', 2)
	assert.deepEqual(calls, [{ id: 1, limit: 20, offset: 20 }])
	assert.equal(session.state.detail.timeline.list[0].id, 21)
})
test('failed page preserves previous content and page number', async () => {
	const { session } = await ready({
		tasks: async () => {
			throw Error('offline')
		},
	})
	const previous = session.state.detail.tasks
	await session.page('tasks', 2)
	assert.deepEqual(session.state.detail.tasks, previous)
	assert.equal(session.state.pages.tasks, 1)
	assert.equal(session.state.sectionLoading, false)
	assert.match(session.state.error, /原页面保留/)
})
test('page for old identity is discarded after switching selection', async () => {
	const next = deferred()
	const { session } = await ready({ drafts: async () => next.promise })
	const paging = session.page('drafts', 2)
	await session.select(2)
	next.resolve(page([{ id: 9 }], 40))
	await paging
	assert.equal(session.state.detail.identity.id, 2)
	assert.deepEqual(session.state.detail.drafts, page())
})
test('latest page wins when multiple page requests finish out of order', async () => {
	const second = deferred()
	const { session } = await ready({
		timeline: async (_id, _limit, offset) =>
			offset === 20 ? second.promise : page([{ id: 41 }], 60),
	})
	const old = session.page('timeline', 2)
	await session.page('timeline', 3)
	second.resolve(page([{ id: 21 }], 60))
	await old
	assert.equal(session.state.pages.timeline, 3)
	assert.equal(session.state.detail.timeline.list[0].id, 41)
})
test('invalid page requests never reach the data service', async () => {
	let reads = 0
	const { session } = await ready({
		timeline: async () => {
			reads++
			return page()
		},
	})
	for (const value of [0, -1, 1.5, NaN, Infinity, 50002]) await session.page('timeline', value)
	assert.equal(reads, 0)
})
test('dispose discards pending reads and prevents every later operation', async () => {
	const response = deferred()
	let changes = 0,
		reads = 0
	const { session, api } = await ready({}, () => {
		changes++
	})
	api.get = async () => {
		reads++
		return response.promise
	}
	const pending = session.select(3)
	session.dispose()
	const before = changes
	response.resolve(detail(3))
	await pending
	await session.metadata()
	await session.list(input())
	await session.select(5)
	await session.page('timeline', 2)
	assert.equal(await session.write(note('after dispose')), false)
	assert.equal(changes, before)
	assert.equal(reads, 1)
})
test('stale metadata failure cannot disable a later confirmed manual workspace', async () => {
	const first = deferred()
	let calls = 0
	const session = new WhatsAppSession(
		{ metadata: async () => (++calls === 1 ? first.promise : status()) },
		() => {}
	)
	const old = session.metadata()
	await session.metadata()
	first.reject(Error('old timeout'))
	await old
	assert.equal(manualWorkspaceAvailable(session.state.metadata), true)
})
test('only honest manual and unknown-window metadata enables this workspace', () => {
	assert.equal(manualWorkspaceAvailable(status()), true)
	for (const extra of [
		{ enabled: false },
		{ mode: 'automated' },
		{ provider: 'web' },
		{ connection_status: 'connected' },
		{ can_send: true },
		{ official_window_status: 'open' },
	])
		assert.equal(manualWorkspaceAvailable({ ...status(), ...extra }), false)
})
test('remote image reference requires public-looking HTTPS without credentials or auto-fetch inputs', () => {
	assert.equal(
		referenceURL('https://synthetic.example.invalid/image.png'),
		'https://synthetic.example.invalid/image.png'
	)
	for (const url of [
		'http://example.com/a.png',
		'javascript:alert(1)',
		'data:image/png;base64,AA',
		'https://u:p@example.com/a',
		'https://example.com:8080/a',
		'https://example.com/a#x',
		'https://127.0.0.1/a',
		'https://[::1]/a',
		'https://localhost/a',
		'https://host.local/a',
	])
		assert.equal(referenceURL(url), undefined)
})
test('UTC conversion leaves unknown times empty and rejects invalid picker values', () => {
	assert.equal(secondsFromMillis(null), 0)
	assert.equal(secondsFromMillis(1800000000123), 1800000000)
	for (const value of [-1, NaN, Infinity, 2.5]) assert.throws(() => secondsFromMillis(value))
})
test('pagination arithmetic stays within the service offset limit', () => {
	assert.equal(pageOffset(1), 0)
	assert.equal(pageOffset(2), 20)
	assert.equal(pageOffset(50001), 1000000)
	assert.throws(() => pageOffset(50002))
	assert.throws(() => pageOffset(Number.MAX_SAFE_INTEGER))
})

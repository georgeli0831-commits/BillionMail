import test from 'node:test'
import assert from 'node:assert/strict'
import { setup, input, page, run, deferred } from './acquisition-fixtures.mjs'

test('start uses the confirmed shared envelope and preserves actual channel snapshot', async () => {
	let sent
	const { session } = setup({
		start: async value => {
			sent = value
			return page()
		},
	})
	const source = input()
	source.input.channel_filters.followup = 'overdue'
	await session.start(source)
	assert.equal(sent.input.strategy_version, 3)
	assert.equal(sent.input.channel_filters.followup, 'overdue')
	assert.ok(sent.idempotency_key)
	assert.equal(session.state.page.run.source, 'whatsapp_import_pool')
})
test('unknown lost response retains exact key and payload for retry; acknowledged new request uses a fresh key', async () => {
	const sent = []
	const { session } = setup({
		start: async value => {
			sent.push(structuredClone(value))
			if (sent.length === 1) throw Error('lost acknowledgement')
			return page()
		},
	})
	await session.start(input())
	await session.start(input())
	await session.start(input())
	assert.deepEqual(sent[0], sent[1])
	assert.notEqual(sent[1].idempotency_key, sent[2].idempotency_key)
})
test('confirmed server rejection permits a new intent rather than permanent conflict', async () => {
	const sent = []
	const { session } = setup({
		start: async value => {
			sent.push(value)
			if (sent.length === 1) throw { code: 1006, success: false }
			return page()
		},
	})
	await session.start(input())
	assert.match(session.state.error, /服务器拒绝/)
	await session.start(input())
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
	assert.equal(session.state.page.run.id, 'a'.repeat(32))
})
test('form edits after submission cannot mutate the sent keyword or channel filters', async () => {
	const response = deferred()
	let sent
	const { session } = setup({
		start: async value => {
			sent = value
			return response.promise
		},
	})
	const value = input()
	value.input.filters.include_all = [{ term: 'bakery', match: 'exact' }]
	const waiting = session.start(value)
	value.input.filters.include_all[0].term = 'later'
	value.input.channel_filters.availability = 'phone_only'
	assert.equal(sent.input.filters.include_all[0].term, 'bakery')
	assert.equal(sent.input.channel_filters.availability, 'any')
	response.resolve(page())
	await waiting
})
test('duplicate clicks while busy produce one request', async () => {
	const response = deferred()
	let calls = 0
	const { session } = setup({
		start: async () => {
			calls++
			return response.promise
		},
	})
	const waiting = session.start(input())
	await session.start(input())
	assert.equal(calls, 1)
	response.resolve(page())
	await waiting
})
test('stopping a wait does not cancel the service or allow a late page to replace a newer run', async () => {
	const response = deferred()
	let calls = 0
	const { session } = setup({
		start: async () =>
			++calls === 1 ? response.promise : page({ run: run({ id: 'b'.repeat(32) }) }),
	})
	const old = session.start(input())
	session.stop()
	assert.equal(session.state.stopped, true)
	await session.start(input())
	response.resolve(page())
	await old
	assert.equal(session.state.page.run.id, 'b'.repeat(32))
	assert.equal(calls, 2)
})
test('a stale confirmed refusal cannot delete the pending key of a newer uncertain retry', async () => {
	const first = deferred(),
		second = deferred(),
		sent = []
	const { session } = setup({
		start: async value => {
			sent.push(value)
			return sent.length === 1 ? first.promise : sent.length === 2 ? second.promise : page()
		},
	})
	const old = session.start(input())
	session.stop()
	const current = session.start(input())
	first.reject({ code: 1006, success: false })
	await old
	second.reject(Error('unknown current result'))
	await current
	await session.start(input())
	assert.equal(sent[0].idempotency_key, sent[1].idempotency_key)
	assert.equal(sent[1].idempotency_key, sent[2].idempotency_key)
})
test('failed new run retains the previous run snapshot rather than resetting counts to zero', async () => {
	const { session, api } = setup()
	await session.start(input())
	const previous = session.state.page
	api.start = async () => {
		throw Error('offline')
	}
	const next = input()
	next.input.channel_filters.availability = 'phone_only'
	await session.start(next)
	assert.equal(session.state.page, previous)
	assert.match(session.state.error, /结果未确认/)
})
test('wrong source or strategy in an acknowledgement is rejected and the old page remains', async () => {
	const { session, api } = setup()
	await session.start(input())
	const old = session.state.page
	for (const extra of [
		{ source: 'provider_fake' },
		{ strategy_id: 99 },
		{ strategy_version: 2 },
		{ limit: 0 },
	]) {
		api.start = async () => page({ run: run(extra) })
		await session.start(input())
		assert.equal(session.state.page, old)
	}
})
test('signed cursors are forwarded unchanged and backwards navigation uses stored cursor history', async () => {
	const received = []
	const { session } = setup({
		results: async value => {
			received.push(value)
			return value.cursor ? page({ next_cursor: '' }) : page()
		},
	})
	await session.start(input())
	await session.navigate('next')
	assert.equal(session.state.pageIndex, 1)
	await session.navigate('previous')
	assert.equal(session.state.pageIndex, 0)
	await session.navigate('next')
	assert.deepEqual(
		received.map(value => value.cursor),
		['synthetic-server-hmac-first', '', 'synthetic-server-hmac-first']
	)
	assert.ok(received.every(value => value.run_id === 'a'.repeat(32) && value.limit === 20))
})
test('page read failure keeps the previous page and cursor position for safe retry', async () => {
	const { session, api } = setup()
	await session.start(input())
	const previous = session.state.page
	api.results = async () => {
		throw Error('bad HMAC cursor')
	}
	await session.navigate('next')
	assert.equal(session.state.page, previous)
	assert.equal(session.state.pageIndex, 0)
	assert.match(session.state.error, /签名游标/)
})
test('a mismatched run or changed immutable version cannot replace a result page', async () => {
	const { session, api } = setup()
	await session.start(input())
	const previous = session.state.page
	for (const extra of [{ id: 'b'.repeat(32) }, { version: 2 }, { limit: 10 }]) {
		api.results = async () => page({ run: run(extra) })
		await session.navigate('next')
		assert.equal(session.state.page, previous)
	}
})
test('last page and first page boundaries cause no extra API requests', async () => {
	let reads = 0
	const { session } = setup({
		start: async () => page({ next_cursor: '' }),
		results: async () => {
			reads++
			return page()
		},
	})
	await session.start(input())
	await session.navigate('next')
	await session.navigate('previous')
	assert.equal(reads, 0)
})
test('loading an existing run uses its stored page limit and first signed page', async () => {
	let args
	const { session } = setup({
		get: async () => run({ limit: 7 }),
		results: async value => {
			args = value
			return page({ run: run({ limit: 7 }) })
		},
	})
	await session.load('a'.repeat(32))
	assert.deepEqual(args, { run_id: 'a'.repeat(32), cursor: '', limit: 7 })
	assert.equal(session.state.pageIndex, 0)
})
test('invalid or mismatched saved run identifiers are never used to read someone else’s page', async () => {
	let gets = 0,
		results = 0
	const { session } = setup({
		get: async () => {
			gets++
			return run({ id: 'b'.repeat(32) })
		},
		results: async () => {
			results++
			return page()
		},
	})
	await session.load('not-an-id')
	assert.equal(gets, 0)
	await session.load('a'.repeat(32))
	assert.equal(gets, 1)
	assert.equal(results, 0)
})
test('disposed page ignores late results and sends no further reads or starts', async () => {
	const response = deferred()
	let changes = 0,
		calls = 0
	const { session } = setup(
		{
			start: async () => {
				calls++
				return response.promise
			},
		},
		() => {
			changes++
		}
	)
	const waiting = session.start(input())
	session.dispose()
	const before = changes
	response.resolve(page())
	await waiting
	await session.start(input())
	await session.load('a'.repeat(32))
	await session.navigate('next')
	assert.equal(changes, before)
	assert.equal(calls, 1)
})

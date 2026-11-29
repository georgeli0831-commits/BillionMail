import test from 'node:test'
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { AssessmentSession } from '../src/views/ai-center/assessment/session.ts'
const id = 'a'.repeat(32)
const run = (status = 'queued', version = 1, completed = 0) => ({
	id,
	status,
	version,
	completed,
	total: 1,
})
const result = value => ({ run: value, companies: [] })
const input = {
	strategy_id: 7,
	strategy_version: 2,
	company_ids: [1],
	filters: {},
	mode: 'screen',
	supplier_name: '',
	model_id: '',
	urls: [],
}
const waitFor = async predicate => {
	for (let index = 0; index < 100; index++) {
		if (predicate()) return
		await delay(5)
	}
	throw new Error('condition was not reached')
}
test('uncertain start retries retain the same idempotency key; acknowledged new task gets a fresh key', async () => {
	const keys = []
	let attempt = 0
	const api = {
		start: async data => {
			keys.push(data.idempotency_key)
			if (++attempt === 1) throw new Error('lost response')
			return run('success')
		},
		get: async () => run('success'),
		result: async () => result(run('success')),
		cancel: async () => run('cancelled'),
	}
	const session = new AssessmentSession(api, () => {}, 10000)
	try {
		await session.start(input)
		assert.match(session.state.error, /未确认/)
		await session.start(input)
		assert.equal(keys[0], keys[1])
		assert.equal(session.state.run.status, 'success')
		await session.start(input)
		assert.notEqual(keys[1], keys[2])
	} finally {
		session.dispose()
	}
})
test('start polls durable state and retrieves new results until terminal status, without starting twice', async () => {
	let starts = 0,
		reads = 0,
		results = 0
	const api = {
		start: async () => {
			starts++
			return run()
		},
		get: async () => {
			reads++
			return reads === 1 ? run('running', 2) : run('success', 3, 1)
		},
		result: async () => {
			results++
			return result(reads > 1 ? run('success', 3, 1) : reads ? run('running', 2) : run())
		},
		cancel: async () => run('cancelled'),
	}
	const session = new AssessmentSession(api, () => {}, 1)
	try {
		await session.start(input)
		await waitFor(() => session.state.run?.status === 'success' && !session.state.polling)
		assert.equal(starts, 1)
		assert.equal(reads, 2)
		assert.equal(results, 3)
		assert.equal(session.state.run.completed, 1)
		await delay(10)
		assert.equal(reads, 2)
	} finally {
		session.dispose()
	}
})
test('cancellation sends the latest expected version and keeps saved result evidence', async () => {
	let saved,
		cancelled = false
	const api = {
		start: async () => run('running', 8),
		get: async () => run('running', 8),
		result: async () => ({
			run: cancelled ? run('cancelled', 9) : run('running', 8),
			companies: [{ company_id: 1, findings: [{ evidence_id: 3 }] }],
		}),
		cancel: async data => {
			saved = data
			cancelled = true
			return run('cancelled', 9)
		},
	}
	const session = new AssessmentSession(api, () => {}, 10000)
	try {
		await session.start(input)
		await session.cancel()
		assert.equal(saved.run_id, id)
		assert.equal(saved.version, 8)
		assert.ok(saved.idempotency_key)
		assert.equal(session.state.run.status, 'cancelled')
		assert.equal(session.state.result.companies[0].findings[0].evidence_id, 3)
		assert.equal(session.state.polling, false)
	} finally {
		session.dispose()
	}
})
test('disposing a page discards late responses and does not issue cancellation or more polling', async () => {
	let resolveStart,
		cancelCalls = 0,
		resultCalls = 0
	const api = {
		start: () =>
			new Promise(resolve => {
				resolveStart = resolve
			}),
		get: async () => run(),
		result: async () => {
			resultCalls++
			return result(run())
		},
		cancel: async () => {
			cancelCalls++
			return run('cancelled')
		},
	}
	const session = new AssessmentSession(api, () => {}, 1)
	const pending = session.start(input)
	session.dispose()
	resolveStart(run())
	await pending
	await delay(10)
	assert.equal(session.state.run, null)
	assert.equal(resultCalls, 0)
	assert.equal(cancelCalls, 0)
})
test('reading an existing run never starts a job and invalid IDs do not reach the API', async () => {
	let reads = 0,
		starts = 0
	const api = {
		start: async () => {
			starts++
			return run()
		},
		get: async () => {
			reads++
			return run('partial', 4, 1)
		},
		result: async () => result(run('partial', 4, 1)),
		cancel: async () => run('cancelled'),
	}
	const session = new AssessmentSession(api, () => {}, 1)
	try {
		await session.load('bad-id')
		assert.equal(reads, 0)
		await session.load(id)
		assert.equal(reads, 1)
		assert.equal(starts, 0)
		assert.equal(session.state.run.status, 'partial')
		assert.equal(session.state.polling, false)
	} finally {
		session.dispose()
	}
})
test('a polling error stops automatic reads and leaves the last durable result visible', async () => {
	let reads = 0
	const api = {
		start: async () => run(),
		get: async () => {
			reads++
			throw new Error('unavailable')
		},
		result: async () => result(run()),
		cancel: async () => run('cancelled'),
	}
	const session = new AssessmentSession(api, () => {}, 1)
	try {
		await session.start(input)
		await waitFor(() => !!session.state.error)
		assert.match(session.state.error, /可能仍在运行/)
		assert.equal(session.state.run.id, id)
		assert.equal(session.state.polling, false)
		await delay(10)
		assert.equal(reads, 1)
	} finally {
		session.dispose()
	}
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { WhatsAppSession } from '../src/views/whatsapp/session.ts'
import {
	status,
	identity,
	detail,
	page,
	input,
	note,
	draft,
	deferred,
	ready,
} from './whatsapp-fixtures.mjs'

test('unconfigured enabled manual workspace permits a versioned manual note', async () => {
	let sent
	const { session } = await ready({
		mutate: async command => {
			sent = command
			return { identity: identity(1, 2) }
		},
	})
	assert.equal(await session.write(note('Synthetic history')), true)
	assert.equal(sent.id, 1)
	assert.equal(sent.version, 1)
	assert.ok(sent.idempotency_key)
	assert.equal(sent.note.occurred_at, 0)
})
test('uncertain mutation retains exact key and expected version after a newer detail refresh', async () => {
	const sent = []
	let version = 1
	const { session } = await ready({
		get: async id => detail(id, version),
		mutate: async command => {
			sent.push(structuredClone(command))
			if (sent.length === 1) throw Error('lost response')
			return { identity: identity(1, 3) }
		},
	})
	assert.equal(await session.write(note('Same historical record')), false)
	version = 3
	await session.select(1)
	assert.equal(await session.write(note('Same historical record')), true)
	assert.deepEqual(sent[0], sent[1])
	assert.equal(sent[1].version, 1)
})
test('acknowledged next operation receives a fresh key and latest version', async () => {
	const sent = []
	let version = 1
	const { session } = await ready({
		get: async id => detail(id, version),
		mutate: async command => {
			sent.push(command)
			version++
			return { identity: identity(1, version) }
		},
	})
	await session.write(note('same'))
	await session.write(note('same'))
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
	assert.equal(sent[1].version, 2)
})
test('changed unresolved input gets a separate operation without mutating the saved payload', async () => {
	const sent = []
	const command = note('first')
	const { session } = await ready({
		mutate: async value => {
			sent.push(structuredClone(value))
			throw Error('offline')
		},
	})
	await session.write(command)
	command.note.text = 'second'
	await session.write(command)
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
	assert.equal(sent[0].note.text, 'first')
})
test('creation uses a new identity envelope with no selected identity version', async () => {
	let sent
	const { session } = await ready({
		mutate: async value => {
			sent = value
			return { identity: identity(5, 1) }
		},
	})
	await session.write({
		action: 'create',
		identity: {
			company_id: 11,
			account_ref: 'sales',
			user_id: 'person',
			phone: '',
			display_name: 'Synthetic',
			notes: '',
		},
	})
	assert.equal(sent.id, 0)
	assert.equal(sent.version, 0)
	assert.equal(session.state.selectedID, 5)
})
test('failed metadata or disabled flags stop writes before mutation', async () => {
	let writes = 0
	for (const value of [
		null,
		{ ...status(), enabled: false },
		{ ...status(), can_send: true },
		{ ...status(), official_window_status: 'open' },
	]) {
		const { session } = await ready({
			metadata: async () => {
				if (!value) throw Error('offline')
				return value
			},
			mutate: async () => {
				writes++
				return {}
			},
		})
		assert.equal(await session.write(note('must not write')), false)
		assert.equal(session.state.metadata, null)
	}
	assert.equal(writes, 0)
})
test('no selected detail cannot write identity operations', async () => {
	let writes = 0
	const session = new WhatsAppSession(
		{
			metadata: async () => status(),
			mutate: async () => {
				writes++
			},
		},
		() => {}
	)
	await session.metadata()
	assert.equal(await session.write(note('orphan')), false)
	assert.equal(writes, 0)
})
test('concurrent second write is suppressed until acknowledgement', async () => {
	const response = deferred()
	let writes = 0
	const { session } = await ready({
		mutate: async () => {
			writes++
			return response.promise
		},
	})
	const first = session.write(note('first'))
	assert.equal(await session.write(note('second')), false)
	response.resolve({ identity: identity(1, 2) })
	await first
	assert.equal(writes, 1)
})
test('acknowledged mutation with failed follow-up read remains acknowledged', async () => {
	let reads = 0,
		writes = 0
	const { session } = await ready({
		get: async id => {
			if (++reads > 1) throw Error('read offline')
			return detail(id)
		},
		mutate: async () => {
			writes++
			return { identity: identity(1, 2) }
		},
	})
	await session.list(input())
	assert.equal(await session.write(note('saved')), true)
	assert.equal(writes, 1)
	assert.match(session.state.error, /详情读取失败/)
	assert.equal(session.state.writing, false)
})
test('server policy rejection refreshes identity policy while preserving current page content', async () => {
	let blocked = false
	const rows = page([{ id: 9, text: 'preserved manual timeline' }])
	const { session } = await ready({
		get: async id =>
			detail(id, blocked ? 2 : 1, {
				timeline: rows,
				identity: identity(id, blocked ? 2 : 1, {
					draft_allowed: !blocked,
					draft_block_reason: blocked ? 'company_excluded' : '',
				}),
			}),
		mutate: async () => {
			blocked = true
			throw Error('blocked')
		},
	})
	assert.equal(await session.write(draft('service reply')), false)
	assert.equal(session.state.detail.identity.draft_allowed, false)
	assert.equal(session.state.detail.identity.draft_block_reason, 'company_excluded')
	assert.deepEqual(session.state.detail.timeline, rows)
})
test('blocked draft is disabled but historical notes and follow-up tasks still save', async () => {
	const sent = []
	const { session } = await ready({
		get: async id =>
			detail(id, 2, {
				identity: identity(id, 2, {
					draft_allowed: false,
					draft_block_reason: 'whatsapp_opted_out',
				}),
			}),
		mutate: async command => {
			sent.push(command)
			return { identity: identity(1, 3) }
		},
	})
	assert.equal(await session.write(draft('blocked')), false)
	assert.match(session.state.error, /退出/)
	assert.equal(await session.write(note('historical')), true)
	assert.equal(
		await session.write({
			action: 'task',
			task: { id: 0, version: 0, title: 'Review history', due_at: 0 },
		}),
		true
	)
	assert.deepEqual(
		sent.map(command => command.action),
		['note', 'task']
	)
})
test('uncertain draft retry keeps exact operation after policy refresh changes version', async () => {
	const sent = []
	let version = 1
	const { session } = await ready({
		get: async id => detail(id, version),
		mutate: async command => {
			sent.push(structuredClone(command))
			version = 2
			if (sent.length === 1) throw Error('lost acknowledgement')
			return { identity: identity(1, 2) }
		},
	})
	await session.write(draft('service'))
	await session.write(draft('service'))
	assert.deepEqual(sent[0], sent[1])
	assert.equal(sent[1].draft.purpose, 'service')
})
test('unresolved operation limit never evicts older retry identities', async () => {
	const sent = []
	const { session } = await ready({
		mutate: async command => {
			sent.push(command)
			throw Error('lost response')
		},
	})
	for (let i = 0; i < 21; i++) await session.write(note(`uncertain ${i}`))
	assert.equal(sent.length, 20)
	assert.match(session.state.error, /多次结果未确认/)
	await session.write(note('uncertain 0'))
	assert.equal(sent[0].idempotency_key, sent[20].idempotency_key)
})
test('late acknowledged write cannot steal a newly selected identity', async () => {
	const response = deferred()
	const { session } = await ready({ mutate: async () => response.promise })
	const writing = session.write(note('first identity'))
	await session.select(2)
	response.resolve({ identity: identity(1, 2) })
	await writing
	assert.equal(session.state.selectedID, 2)
	assert.equal(session.state.detail.identity.id, 2)
})
test('malformed mutation acknowledgement remains retryable with original key', async () => {
	const sent = []
	const { session } = await ready({
		mutate: async command => {
			sent.push(command)
			return { identity: { id: 0, version: 0 } }
		},
	})
	assert.equal(await session.write(note('manual')), false)
	await session.write(note('manual'))
	assert.equal(sent[0].idempotency_key, sent[1].idempotency_key)
})

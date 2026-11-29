import test from 'node:test'
import assert from 'node:assert/strict'
import { confirmedWriteRejection } from '../src/views/whatsapp/state.ts'
import { ready, note, detail, identity } from './whatsapp-fixtures.mjs'
test('confirmed version conflict refreshes without replay and next click uses new version and key', async () => {
	const sent = []
	let version = 1
	const { session } = await ready({
		get: async id => detail(id, version),
		mutate: async command => {
			sent.push(structuredClone(command))
			if (command.version !== 2) {
				version = 2
				throw { code: 1006, success: false }
			}
			version = 3
			return { identity: identity(1, 3) }
		},
	})
	const command = note('Same manual record after a confirmed conflict')
	assert.equal(await session.write(command), false)
	assert.equal(sent.length, 1)
	assert.equal(session.state.detail.identity.version, 2)
	await session.select(1)
	assert.equal(await session.write(command), true)
	assert.deepEqual(
		sent.map(value => value.version),
		[1, 2]
	)
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
})
test('closed server refusals are distinct from network errors and unknown storage outcomes', () => {
	for (const error of [
		{ code: 1003, success: false },
		{ code: 1006, success: false },
		{ code: 1009, success: false },
		{ code: 403, success: false },
		{ response: { status: 403 } },
		{ response: { status: 409, data: { code: 1006 } } },
	])
		assert.equal(confirmedWriteRejection(error), true)
	for (const error of [
		Error('lost response'),
		{ code: 'ERR_NETWORK' },
		{ code: 1005, success: false },
		{ response: { status: 500 } },
		null,
	])
		assert.equal(confirmedWriteRejection(error), false)
})

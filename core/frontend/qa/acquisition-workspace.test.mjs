import test from 'node:test'
import assert from 'node:assert/strict'
import { ready, input, identity, page } from './whatsapp-fixtures.mjs'
test('returning from an owner transfer refreshes existing list filters and preserves the selected new identity', async () => {
	const reads = []
	const { session } = await ready({
		list: async data => {
			reads.push(structuredClone(data))
			return page([identity(9)])
		},
	})
	const filter = input({ company_id: 19, query: 'existing filter', offset: 20 })
	await session.list(filter)
	await session.select(9)
	await session.refreshList()
	assert.deepEqual(reads, [filter, filter])
	assert.equal(session.state.selectedID, 9)
	assert.equal(session.state.detail.identity.id, 9)
})
test('workspace list refresh is a read and is skipped before first list or after disposal', async () => {
	let reads = 0
	const { session } = await ready({
		list: async () => {
			reads++
			return page()
		},
	})
	await session.refreshList()
	assert.equal(reads, 0)
	await session.list(input())
	session.dispose()
	await session.refreshList()
	assert.equal(reads, 1)
})

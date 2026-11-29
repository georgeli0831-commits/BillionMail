import test from 'node:test'
import assert from 'node:assert/strict'
import {
	strategyOffset,
	strategyPageOptions,
	STRATEGY_PAGE_SIZE,
} from '../src/views/outreach/sourcing/strategy-page.ts'

const strategy = (id, status = 'active') => ({
	id,
	status,
	name: `Synthetic ${id}`,
	version: 1,
	config: { group_id: 7 },
})
test('an archived first page does not hide active strategies on subsequent pages', () => {
	const dataset = [
		...Array.from({ length: 50 }, (_, i) => strategy(100 - i, 'archived')),
		strategy(50),
		strategy(49),
	]
	const load = page =>
		dataset.slice(strategyOffset(page), strategyOffset(page) + STRATEGY_PAGE_SIZE)
	assert.deepEqual(strategyPageOptions(load(1), null, true), [])
	assert.deepEqual(
		strategyPageOptions(load(2), null, true).map(row => row.id),
		[50, 49]
	)
})
test('selected strategy remains available across pages without loading all strategies', () => {
	const selected = strategy(100)
	assert.deepEqual(
		strategyPageOptions([strategy(50)], selected, true).map(row => row.id),
		[100, 50]
	)
	assert.deepEqual(
		strategyPageOptions([selected, strategy(99)], selected, true).map(row => row.id),
		[100, 99]
	)
	assert.equal(strategyPageOptions([strategy(1, 'archived')], null, false).length, 1)
})
test('strategy pagination uses fixed bounded request offsets', () => {
	assert.equal(strategyOffset(1), 0)
	assert.equal(strategyOffset(2), 50)
	assert.equal(strategyOffset(20001), 1000000)
	for (const page of [0, -1, 1.5, 20002, Infinity]) assert.throws(() => strategyOffset(page))
})

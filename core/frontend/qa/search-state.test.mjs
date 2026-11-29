import test from 'node:test'
import assert from 'node:assert/strict'
import { defaultConfig } from '../src/views/outreach/sourcing/state.ts'
import {
	copyFilters,
	searchSnapshot,
	RequestGate,
	fieldLabel,
} from '../src/views/ai-center/research/state.ts'

const strategy = version => ({
	id: 7,
	version,
	name: 'Synthetic strategy',
	status: 'active',
	config: defaultConfig(),
	created_at: 1,
	updated_at: 1,
})
test('all filters and strategy version are copied into an independent search snapshot', () => {
	const source = strategy(3)
	source.config.filters.include_all = [{ term: 'bakery', match: 'exact' }]
	source.config.filters.purchase.products = ['foodservice']
	const snapshot = searchSnapshot(source, source.config.filters, 50)
	assert.deepEqual(snapshot.filters, source.config.filters)
	assert.equal(snapshot.strategy_version, 3)
	source.config.filters.include_all[0].term = 'Changed later'
	source.config.filters.purchase.products.push('Other')
	assert.equal(snapshot.filters.include_all[0].term, 'bakery')
	assert.deepEqual(snapshot.filters.purchase.products, ['foodservice'])
	assert.equal(searchSnapshot(strategy(4), defaultConfig().filters, 20).strategy_version, 4)
})
test('copied form filters do not edit the saved strategy preset', () => {
	const source = strategy(2),
		copied = copyFilters(source.config.filters)
	copied.countries.push('US')
	copied.include_any.push({ term: 'cafe', match: 'fuzzy' })
	assert.deepEqual(source.config.filters.countries, [])
	assert.deepEqual(source.config.filters.include_any, [])
})
test('stopped and older requests cannot replace a newer strategy run', () => {
	const gate = new RequestGate(),
		first = gate.begin()
	assert.equal(gate.current(first), true)
	gate.stop()
	assert.equal(gate.current(first), false)
	const second = gate.begin()
	assert.equal(gate.current(first), false)
	assert.equal(gate.current(second), true)
	const third = gate.begin()
	assert.equal(gate.current(second), false)
	assert.equal(gate.current(third), true)
})
test('result page size stays within the UI and server contract', () => {
	assert.equal(searchSnapshot(strategy(1), defaultConfig().filters, 1).limit, 1)
	assert.equal(searchSnapshot(strategy(1), defaultConfig().filters, 50).limit, 50)
	for (const limit of [0, 51, -1, 1.5, Infinity])
		assert.throws(() => searchSnapshot(strategy(1), defaultConfig().filters, limit))
})
test('unsupported shipment-window count and keyword conditions are labelled explicitly', () => {
	assert.equal(fieldLabel('purchase.min_shipments_in_window'), '指定日期区间内的最少出货次数')
	assert.equal(fieldLabel('include_any[2]'), '至少包含一项 · 第 3 项')
	assert.equal(fieldLabel('evidence.products'), '证据字段 · 产品')
})

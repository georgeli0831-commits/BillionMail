import test from 'node:test'
import assert from 'node:assert/strict'
import { defaultConfig } from '../src/views/outreach/sourcing/state.ts'
import {
	acquisitionSnapshot,
	copyChannelFilters,
	defaultChannelFilters,
	officialWhatsAppURL,
	sourceReferenceURL,
} from '../src/views/whatsapp/acquisition/filter-state.ts'

const strategy = (extra = {}) => ({
	id: 7,
	version: 3,
	status: 'active',
	name: 'Synthetic acquisition strategy',
	config: defaultConfig(),
	created_at: 1,
	updated_at: 1,
	...extra,
})
test('provenance may open an HTTPS company page but never a WhatsApp chat destination', () => {
	assert.equal(
		sourceReferenceURL('https://synthetic.example.invalid/contact'),
		'https://synthetic.example.invalid/contact'
	)
	for (const value of [
		'https://wa.me/14155550123',
		'https://api.whatsapp.com/send?phone=14155550123',
		'https://web.whatsapp.com',
		'http://synthetic.example.invalid/contact',
		'tel:+14155550123',
		'https://user:password@synthetic.example.invalid/contact',
	])
		assert.equal(sourceReferenceURL(value), undefined)
})
test('acquisition preserves complete shared keyword and customer filters in an independent versioned snapshot', () => {
	const source = strategy(),
		filters = source.config.filters,
		channel = defaultChannelFilters()
	filters.include_all = [{ term: 'foodservice', match: 'exact' }]
	filters.include_any = [{ term: 'bakery', match: 'fuzzy' }]
	filters.exclude = [{ term: 'broker', match: 'exact' }]
	filters.countries = ['US']
	filters.industries = ['food']
	filters.company_types = ['bakery']
	filters.purchase.products = ['cream']
	filters.purchase.hs_codes = ['1234']
	channel.availability = 'whatsapp_link'
	channel.followup = 'overdue'
	const saved = acquisitionSnapshot(source, filters, channel, 20)
	assert.deepEqual(saved.input.filters, filters)
	assert.deepEqual(saved.input.channel_filters, channel)
	assert.equal(saved.input.strategy_id, 7)
	assert.equal(saved.input.strategy_version, 3)
	filters.include_all[0].term = 'changed'
	filters.purchase.products.push('other')
	channel.availability = 'missing'
	assert.equal(saved.input.filters.include_all[0].term, 'foodservice')
	assert.deepEqual(saved.input.filters.purchase.products, ['cream'])
	assert.equal(saved.input.channel_filters.availability, 'whatsapp_link')
})
test('channel defaults are independent and do not silently require WhatsApp accounts or consent', () => {
	const first = defaultChannelFilters(),
		second = defaultChannelFilters()
	first.identity = 'linked'
	assert.equal(second.identity, 'any')
	assert.deepEqual(Object.keys(second).sort(), [
		'availability',
		'followup',
		'identity',
		'provenance',
	])
})
test('all supported channel parameters survive exact snapshot copying', () => {
	for (const channel of [
		{ availability: 'phone_only', provenance: 'missing', identity: 'unlinked', followup: 'none' },
		{ availability: 'whatsapp_link', provenance: 'sourced', identity: 'linked', followup: 'open' },
	])
		assert.deepEqual(copyChannelFilters(channel), channel)
})
test('unsupported channel enum values cannot be sent as invented server filters', () => {
	for (const patch of [
		{ availability: 'verified_whatsapp' },
		{ provenance: 'verified' },
		{ identity: 'bsuid_generated' },
		{ followup: 'send_now' },
	])
		assert.throws(() => copyChannelFilters({ ...defaultChannelFilters(), ...patch }))
})
test('invalid limits or unavailable strategy versions are rejected before a request', () => {
	for (const limit of [0, -1, 51, 2.5, Infinity, NaN])
		assert.throws(() =>
			acquisitionSnapshot(strategy(), defaultConfig().filters, defaultChannelFilters(), limit)
		)
	for (const value of [{ id: 0 }, { version: 0 }, { version: 1.2 }, { status: 'archived' }])
		assert.throws(() =>
			acquisitionSnapshot(strategy(value), defaultConfig().filters, defaultChannelFilters(), 20)
		)
	assert.equal(
		acquisitionSnapshot(strategy(), defaultConfig().filters, defaultChannelFilters(), 1).limit,
		1
	)
	assert.equal(
		acquisitionSnapshot(strategy(), defaultConfig().filters, defaultChannelFilters(), 50).limit,
		50
	)
})
test('only normalized official WhatsApp references become links; ordinary phones remain plain data', () => {
	assert.equal(officialWhatsAppURL('https://wa.me/14155550123'), 'https://wa.me/14155550123')
	for (const value of [
		'+14155550123',
		'14155550123',
		'https://example.com/14155550123',
		'https://wa.me.evil.invalid/14155550123',
		'http://wa.me/14155550123',
		'https://wa.me/14155550123?text=send',
		'https://user@wa.me/14155550123',
		'https://wa.me/14155550123#x',
		'javascript:alert(1)',
	])
		assert.equal(officialWhatsAppURL(value), undefined)
})

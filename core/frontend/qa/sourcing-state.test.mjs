import test from 'node:test'
import assert from 'node:assert/strict'
import {
	defaultConfig,
	defaultFilters,
	defaultCompany,
	writeIntent,
	safeSource,
} from '../src/views/outreach/sourcing/state.ts'
import { suggestMapping } from '../src/views/outreach/sourcing/import-fields.ts'

test('new strategies and companies do not share mutable filter lists', () => {
	const a = defaultConfig(),
		b = defaultConfig()
	a.filters.include_all.push({ term: 'bakery', match: 'exact' })
	assert.deepEqual(b.filters.include_all, [])
	assert.equal(a.review_mode, 'owner')
	assert.equal(defaultCompany().entity_role, 'unknown')
	assert.equal(defaultFilters().schema_version, 1)
})
test('write retries retain idempotency key only for identical complete payload', () => {
	const first = writeIntent(null, { company_id: 1, version: 2, value: 'One' })
	assert.equal(writeIntent(first, { company_id: 1, version: 2, value: 'One' }).key, first.key)
	assert.notEqual(writeIntent(first, { company_id: 1, version: 3, value: 'One' }).key, first.key)
	assert.notEqual(writeIntent(first, { company_id: 2, version: 2, value: 'One' }).key, first.key)
})
test('source links refuse script, HTTP and embedded credentials', () => {
	assert.equal(safeSource('https://example.com/about'), 'https://example.com/about')
	for (const value of [
		'javascript:alert(1)',
		'data:text/html,hi',
		'http://example.com',
		'https://user:secret@example.com',
		'//example.com',
		'not a URL',
	])
		assert.equal(safeSource(value), undefined)
})
test('mapping is an explicit column index suggestion, never guessed contact verification', () => {
	const mapping = suggestMapping(['Consignee', 'Email', '邮箱来源网址', '已验证', 'Company Name'])
	assert.equal(mapping.name, 0)
	assert.equal(mapping.email, 1)
	assert.equal(mapping.email_source_url, 2)
	assert.equal(mapping.domain, null)
	assert.equal('verification_status' in mapping, false)
})

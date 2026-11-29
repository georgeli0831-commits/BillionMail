import test from 'node:test'
import assert from 'node:assert/strict'
import { defaultConfig } from '../src/views/outreach/sourcing/state.ts'
import {
	assessmentSnapshot,
	sourceURLs,
	terminalStatuses,
} from '../src/views/ai-center/assessment/state.ts'
import { positiveQueryID, resolveAssessmentEntry } from '../src/views/ai-center/assessment/entry.ts'
const strategy = () => ({
	id: 7,
	version: 3,
	name: 'Synthetic',
	status: 'active',
	config: defaultConfig(),
})
const model = {
	supplier_name: 'openai',
	model_id: 'synthetic',
	title: 'Synthetic',
	configured: true,
}
test('rules mode snapshots full filters/version and strips model and external URLs', () => {
	const source = strategy()
	source.config.filters.include_all = [{ term: 'bakery', match: 'exact' }]
	const result = assessmentSnapshot(source, source.config.filters, [1, 2], 'screen', model, {
		1: 'https://example.com/',
	})
	assert.equal(result.strategy_version, 3)
	assert.equal(result.mode, 'screen')
	assert.equal(result.supplier_name, '')
	assert.equal(result.model_id, '')
	assert.deepEqual(result.urls, [])
	source.config.filters.include_all[0].term = 'Changed'
	assert.equal(result.filters.include_all[0].term, 'bakery')
})
test('research needs allowed web/model, bounded companies and explicit valid source URLs', () => {
	const source = strategy()
	assert.throws(() => assessmentSnapshot(source, source.config.filters, [1], 'research', model, {}))
	source.config.allowed_sources.push('web')
	const result = assessmentSnapshot(source, source.config.filters, [1], 'research', model, {
		1: 'https://example.com/contact',
	})
	assert.equal(result.supplier_name, 'openai')
	assert.deepEqual(result.urls, [{ company_id: 1, urls: ['https://example.com/contact'] }])
	for (const ids of [[], [1, 1], [-1], [1.5], Array.from({ length: 51 }, (_, i) => i + 1)])
		assert.throws(() => assessmentSnapshot(source, source.config.filters, ids, 'screen', null, {}))
	source.config.max_companies = 1
	assert.throws(() => assessmentSnapshot(source, source.config.filters, [1, 2], 'screen', null, {}))
	assert.throws(() => assessmentSnapshot(source, source.config.filters, [1], 'research', null, {}))
})
test('source URL editing rejects malformed, duplicate, non-HTTPS and over-limit entries', () => {
	for (const value of [
		'http://example.com',
		'https://u:p@example.com',
		'https://example.com/#fragment',
		'https://example.com:8443',
		'not a URL',
		'https://example.com\nhttps://example.com',
		'https://a.example\nhttps://b.example\nhttps://c.example\nhttps://d.example',
	])
		assert.throws(() => sourceURLs([1], { 1: value }))
	assert.deepEqual(sourceURLs([1], { 1: '', 99: 'https://unselected.example' }), [])
})
test('deep-link IDs are bounded and authoritative company/strategy are fetched before preselection', async () => {
	for (const value of [undefined, ['1'], '0', '-1', '1e3', '1.1', '9007199254740992'])
		assert.equal(positiveQueryID(value), null)
	assert.equal(positiveQueryID('45'), 45)
	const calls = []
	const api = {
		company: async id => {
			calls.push(['company', id])
			return { company: { id, strategy_id: 7 } }
		},
		strategy: async id => {
			calls.push(['strategy', id])
			return strategy()
		},
	}
	const entry = await resolveAssessmentEntry('45', '7', api)
	assert.equal(entry.company.id, 45)
	assert.equal(entry.strategy.version, 3)
	assert.deepEqual(calls, [
		['company', 45],
		['strategy', 7],
	])
	await assert.rejects(resolveAssessmentEntry('45', '8', api))
	await assert.rejects(
		resolveAssessmentEntry('45', undefined, {
			...api,
			strategy: async () => ({ ...strategy(), status: 'archived' }),
		})
	)
})
test('terminal lifecycle includes partial and interrupted, but cancelling remains active', () => {
	for (const status of ['success', 'partial', 'failed', 'cancelled', 'interrupted'])
		assert.equal(terminalStatuses.has(status), true)
	assert.equal(terminalStatuses.has('cancelling'), false)
})

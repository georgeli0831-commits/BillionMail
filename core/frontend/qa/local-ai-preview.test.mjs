import test from 'node:test'
import assert from 'node:assert/strict'
import { componentAt } from './local-ai-fixtures.mjs'
import { providerLabel, searchProviders } from '../src/views/settings/search/providers.ts'
import { sourceReferenceURL } from '../src/views/whatsapp/acquisition/filter-state.ts'

async function preview(post, props = {}) {
	let leave, unmount
	const state = await componentAt(
		'ai-center/research/SearchPreview.vue',
		props,
		{
			'@/api': { instance: { post } },
			'@/views/settings/search/providers': { providerLabel, searchProviders },
			'./PreviewResults.vue': { default: {} },
		},
		{
			AbortController,
			crypto: globalThis.crypto,
			URL,
			onBeforeRouteLeave: callback => {
				leave = callback
			},
			onUnmounted: callback => {
				unmount = callback
			},
		}
	)
	return { state, leave: () => leave(), unmount: () => unmount() }
}
const result = (provider = 'brave', contact_channel = 'any') => ({
	provider,
	provider_status: 'completed',
	unsupported_filters: [],
	contact_channel,
	ephemeral: true,
	requests_used: 1,
	excluded_results: 0,
	results: [
		{ url: 'https://example.com/', title: 'Company', description: 'Public search excerpt' },
	],
})

test('ephemeral search only runs explicitly, sends bounded parameters and clears results when leaving', async () => {
	const calls = []
	const { state, leave } = await preview(async (...args) => {
		calls.push(args)
		return result()
	})
	assert.equal(calls.length, 0)
	state.query.value = ' bakery distributor '
	state.country.value = 'us'
	state.count.value = 3
	await state.search()
	assert.equal(calls.length, 1)
	assert.equal(calls[0][0], '/askai/local_search/preview')
	assert.equal(calls[0][1].query, 'bakery distributor')
	assert.equal(calls[0][1].count, 3)
	assert.equal(calls[0][1].country, 'US')
	assert.equal(calls[0][1].search_lang, 'en')
	assert.equal(state.result.value.ephemeral, true)
	assert.equal(state.result.value.results.length, 1)
	assert.equal(calls[0][1].provider, 'brave')
	assert.equal(calls[0][1].contact_channel, 'any')
	leave()
	assert.equal(state.result.value, null)
	assert.equal(calls.length, 1)
})

test('missing ephemeral marker, errors and overlong keywords cannot produce successful results or retries', async () => {
	let calls = 0
	const { state } = await preview(async () => {
		calls++
		return { ...result(), ephemeral: false }
	})
	state.query.value = 'bakery'
	await state.search()
	assert.equal(calls, 1)
	assert.equal(state.result.value, null)
	assert.ok(state.error.value)
	assert.equal(state.busy.value, false)
	state.query.value = Array.from({ length: 76 }, () => 'a').join(' ')
	await state.search()
	assert.equal(calls, 1)
})

test('leaving aborts the pending HTTP request and ignores its late response', async () => {
	let resolve, signal
	const { state, unmount } = await preview(async (_path, _data, config) => {
		signal = config.signal
		return new Promise(done => {
			resolve = done
		})
	})
	state.query.value = 'bakery'
	const work = state.search()
	assert.equal(signal.aborted, false)
	unmount()
	assert.equal(signal.aborted, true)
	resolve(result())
	await work
	assert.equal(state.result.value, null)
	assert.equal(state.busy.value, false)
})

test('all engines send their own provider and explicit contact intent with no automatic request', async () => {
	for (const provider of ['brave', 'serper', 'tavily', 'exa']) {
		const calls = []
		const { state } = await preview(async (...args) => {
			calls.push(args)
			return result(provider, 'whatsapp')
		})
		state.selectedProvider.value = provider
		state.query.value = 'bakery distributor'
		state.contactChannel.value = 'whatsapp'
		assert.equal(calls.length, 0)
		await state.search()
		assert.equal(calls.length, 1)
		assert.equal(calls[0][1].provider, provider)
		assert.equal(calls[0][1].contact_channel, 'whatsapp')
		assert.equal(state.result.value.provider, provider)
	}
})

test('Hunter requires an explicit domain and sends no guessed query; count remains bounded', async () => {
	const calls = []
	const { state } = await preview(
		async (...args) => {
			calls.push(args)
			return result('hunter', 'email')
		},
		{ fixedProvider: 'hunter' }
	)
	state.query.value = 'company name alone'
	await state.search()
	assert.equal(calls.length, 0)
	state.domain.value = 'https://example.com/path'
	await state.search()
	assert.equal(calls.length, 0)
	assert.ok(state.error.value)
	state.domain.value = ' Example.COM '
	state.contactChannel.value = 'email'
	state.count.value = 11
	await state.search()
	assert.equal(calls.length, 0)
	state.count.value = 3
	await state.search()
	assert.equal(calls.length, 1)
	assert.equal(calls[0][1].domain, 'example.com')
	assert.equal(Object.hasOwn(calls[0][1], 'query'), false)
	assert.equal(state.result.value.provider, 'hunter')
})

test('mismatched provider, claimed verification and malformed contacts are rejected without retry', async () => {
	for (const value of [
		result('serper'),
		{ ...result(), contact_channel: 'email' },
		{
			...result(),
			results: [
				{
					...result().results[0],
					contacts: [{ channel: 'whatsapp', value: '+12345678', status: 'verified', sources: [] }],
				},
			],
		},
	]) {
		let calls = 0
		const { state } = await preview(async () => {
			calls++
			return value
		})
		state.query.value = 'bakery'
		await state.search()
		assert.equal(calls, 1)
		assert.equal(state.result.value, null)
		assert.ok(state.error.value)
		assert.equal(state.busy.value, false)
	}
})

test('temporary results keep contacts text only and retain W2 WhatsApp source protection', async () => {
	const state = await componentAt(
		'ai-center/research/PreviewResults.vue',
		{ result: result(), protectWhatsAppLinks: true },
		{
			'@/views/settings/search/providers': { providerLabel },
			'@/views/whatsapp/acquisition/filter-state': { sourceReferenceURL },
		},
		{ URL }
	)
	for (const url of [
		'javascript:alert(1)',
		'http://example.com',
		'https://user:pass@example.com',
		'https://example.com:444',
		'https://wa.me/1234567890',
		'https://api.whatsapp.com/send?phone=12345678',
	])
		assert.equal(state.safeURL(url), '')
	assert.equal(state.safeURL('https://example.com/'), 'https://example.com/')
	assert.equal(state.filterLabel('contact_channel'), '联系方式意图')
})

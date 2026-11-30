import test from 'node:test'
import assert from 'node:assert/strict'
import { componentAt } from './local-ai-fixtures.mjs'

async function preview(post) {
	let leave, unmount
	const state = await componentAt(
		'ai-center/research/SearchPreview.vue',
		{},
		{
			'@/api': { instance: { post } },
		},
		{
			AbortController,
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
const result = () => ({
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
	assert.equal(state.safeURL('javascript:alert(1)'), '')
	assert.equal(state.safeURL('https://example.com/'), 'https://example.com/')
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

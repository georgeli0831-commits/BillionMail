import test from 'node:test'
import assert from 'node:assert/strict'
import { moduleAt } from './local-ai-fixtures.mjs'
async function client() {
	const request = [],
		response = []
	const instance = {
		interceptors: {
			request: { use: fn => request.push(fn) },
			response: { use: (...args) => response.push(args) },
		},
	}
	const module = await moduleAt('../api/index.ts', {
		axios: { default: { create: () => instance } },
		'@/router': { default: { push() {} } },
		'@/store': { useUserStore: () => ({ login: { token: 'fixture-token' } }) },
		'@/utils': {
			apiUrlPrefix: '',
			isObject: value => value && typeof value === 'object',
			Message: {},
		},
	})
	return { ...module, track: request[0], success: response[0][0], failure: response[0][1] }
}
const config = signal => ({ method: 'post', url: '/fixture', data: {}, headers: {}, signal })
test('caller abort reaches HTTP cancellation before any response; pre-aborted signal stays aborted', async () => {
	const api = await client(),
		caller = new AbortController(),
		request = config(caller.signal)
	api.track(request)
	assert.equal(request.signal.aborted, false)
	caller.abort()
	assert.equal(request.signal.aborted, true)
	const before = config(caller.signal)
	api.track(before)
	assert.equal(before.signal.aborted, true)
})
test('global grouped cancellation still aborts caller-linked and independent requests', async () => {
	const api = await client(),
		caller = new AbortController(),
		linked = config(caller.signal),
		plain = { ...config(), url: '/other' }
	api.track(linked)
	api.track(plain)
	api.clearPendingRequests()
	assert.equal(linked.signal.aborted, true)
	assert.equal(plain.signal.aborted, true)
	assert.equal(caller.signal.aborted, false)
})
test('old duplicate cancellation cleanup cannot unregister a newer request', async () => {
	const api = await client(),
		old = config(),
		recent = config()
	api.track(old)
	api.track(recent)
	assert.equal(old.signal.aborted, true)
	await assert.rejects(api.failure({ config: old, __CANCEL__: true }))
	api.clearPendingRequests()
	assert.equal(recent.signal.aborted, true)
})
test('settled requests detach external listeners and are removed from grouped cancellation', async () => {
	const api = await client()
	let linked = 0,
		removed = 0
	const signal = {
		aborted: false,
		addEventListener: () => linked++,
		removeEventListener: () => removed++,
	}
	const request = config(signal)
	api.track(request)
	await api.success({ config: request, data: { code: 0, success: true, data: 'ok' } })
	assert.equal(linked, 1)
	assert.equal(removed, 1)
	api.clearPendingRequests()
	assert.equal(request.signal.aborted, false)
})

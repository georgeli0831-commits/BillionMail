import test from 'node:test'
import assert from 'node:assert/strict'
import axios from 'axios'
import { moduleAt } from './local-ai-fixtures.mjs'

const tick = () => new Promise(setImmediate)
const metadata = enabled => ({ version: 'synthetic-version', local_functional_ai: enabled })
async function client() {
	const pending = []
	const user = {
		login: { token: 'synthetic-session-a', refresh_token: 'synthetic-refresh-a', expire: 1000 },
		resetLoginInfo() {},
	}
	const api = await moduleAt('../api/index.ts', {
		axios: {
			default: {
				create: config =>
					axios.create({
						...config,
						baseURL: 'https://console.example.test',
						adapter: config =>
							new Promise((resolve, reject) => {
								const abort = () =>
									reject(new axios.CanceledError('synthetic cancellation', config))
								config.signal?.addEventListener('abort', abort, { once: true })
								const finish = callback => value => {
									config.signal?.removeEventListener('abort', abort)
									callback(value)
								}
								pending.push({
									config,
									resolve: finish(value =>
										resolve({
											config,
											status: 200,
											statusText: 'OK',
											headers: {},
											data: { code: 0, success: true, data: value },
										})
									),
									reject: finish(() =>
										reject(new axios.AxiosError('synthetic network failure', 'ERR_NETWORK', config))
									),
								})
							}),
					}),
			},
		},
		'@/router': { default: { push() {} } },
		'@/store': { useUserStore: () => user },
		'@/utils': {
			apiUrlPrefix: '',
			isObject: value => value && typeof value === 'object',
			Message: {},
		},
	})
	const settings = await moduleAt('../api/modules/settings.ts', {
		'@/api': api,
		'@/store': { useUserStore: () => user },
		'@/i18n': { default: { global: { t: value => value } } },
	})
	return { ...api, ...settings, pending, user }
}

test('concurrent header and strict local settings version consumers all succeed with one real Axios request', async () => {
	const api = await client()
	const consumers = [api.getVersionInfo(), api.getVersionInfo(), api.getVersionInfo()]
	const settled = Promise.allSettled(consumers)
	await tick()
	assert.equal(api.pending.length, 1)
	api.pending[0].resolve(metadata(true))
	const results = await settled
	assert.equal(results.filter(value => value.status === 'fulfilled').length, 3)
	for (const result of results) assert.equal(result.value.local_functional_ai, true)
	assert.equal(api.pending[0].config.signal.aborted, false)
})

test('settled metadata is never a capability cache; the next request returns fresh false', async () => {
	const api = await client()
	const first = api.getVersionInfo()
	await tick()
	api.pending[0].resolve(metadata(true))
	assert.equal((await first).local_functional_ai, true)
	const second = api.getVersionInfo()
	await tick()
	assert.equal(api.pending.length, 2)
	api.pending[1].resolve(metadata(false))
	assert.equal((await second).local_functional_ai, false)
})

test('failed shared metadata stays rejected for every consumer and a later call can retry', async () => {
	const api = await client()
	const settled = Promise.allSettled([api.getVersionInfo(), api.getVersionInfo()])
	await tick()
	api.pending[0].reject()
	assert.equal((await settled).filter(value => value.status === 'rejected').length, 2)
	const retry = api.getVersionInfo()
	await tick()
	api.pending.at(-1).resolve(metadata(false))
	assert.equal((await retry).local_functional_ai, false)
})

test('different query parameters are independent requests and are not coalesced', async () => {
	const api = await client()
	const settled = Promise.allSettled([
		api.getVersionInfo({ detail: 'a' }),
		api.getVersionInfo({ detail: 'b' }),
	])
	await tick()
	assert.equal(api.pending.length, 2)
	for (const request of api.pending) request.resolve(metadata(false))
	assert.equal((await settled).filter(value => value.status === 'fulfilled').length, 2)
	assert.notEqual(api.pending[0].config.params.detail, api.pending[1].config.params.detail)
})

for (const changed of ['token', 'refresh_token', 'expire', 'origin'])
	test(`a late prior ${changed} context cannot enable capabilities in the current session/source`, async () => {
		const api = await client()
		const settled = Promise.allSettled([api.getVersionInfo()])
		await tick()
		if (changed === 'origin') api.instance.defaults.baseURL = 'https://another.example.test'
		else api.user.login[changed] = changed === 'expire' ? 2000 : 'synthetic-new-context'
		api.pending[0].resolve(metadata(true))
		assert.equal((await settled)[0].status, 'rejected')
		const next = api.getVersionInfo()
		await tick()
		api.pending.at(-1).resolve(metadata(false))
		assert.equal((await next).local_functional_ai, false)
	})

test('new login and source requests never reuse a prior in-flight promise', async () => {
	const api = await client()
	const old = api.getVersionInfo()
	const oldSettled = Promise.allSettled([old])
	await tick()
	api.user.login.token = 'synthetic-other-user'
	api.user.login.expire = 2000
	api.instance.defaults.baseURL = 'https://another.example.test'
	const fresh = api.getVersionInfo()
	assert.notEqual(fresh, old)
	await tick()
	assert.equal(api.pending.length, 2)
	api.pending[1].resolve(metadata(false))
	assert.equal((await fresh).local_functional_ai, false)
	assert.equal((await oldSettled)[0].status, 'rejected')
})

test('global grouped cancellation still rejects all version consumers and clears the in-flight entry', async () => {
	const api = await client()
	const settled = Promise.allSettled([api.getVersionInfo(), api.getVersionInfo()])
	await tick()
	api.clearPendingRequests()
	assert.equal((await settled).filter(value => value.status === 'rejected').length, 2)
	const fresh = api.getVersionInfo()
	await tick()
	api.pending.at(-1).resolve(metadata(false))
	assert.equal((await fresh).local_functional_ai, false)
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { createApp, nextTick } from 'vue'
import { createPinia, defineStore } from 'pinia'
import { createPersistedState } from 'pinia-plugin-persistedstate'
import { moduleAt } from './local-ai-fixtures.mjs'

async function session(logoutApi = async () => {}, workspaceLogout = async () => 'disabled') {
	const storage = new Map([
		[
			'UserStore',
			JSON.stringify({
				login: {
					token: 'synthetic-stale-token',
					refresh_token: 'synthetic-refresh',
					ttl: 3600,
					expire: Date.now() + 3600000,
				},
			}),
		],
	])
	const pinia = createPinia()
	pinia.use(
		createPersistedState({
			storage: {
				getItem: key => storage.get(key) ?? null,
				setItem: (key, value) => storage.set(key, value),
			},
		})
	)
	createApp({}).use(pinia)
	const navigations = []
	const errors = []
	let confirmation, store
	const router = {
		push: path => {
			navigations.push({ path, loggedIn: Boolean(store.isLogin) })
			return Promise.resolve()
		},
	}
	const source = await moduleAt('../store/modules/user.ts', {
		pinia: { defineStore },
		'@/utils': {
			confirm: options => {
				confirmation = options
			},
			Message: { error: message => errors.push(message) },
		},
		'@/api/modules/user': { logout: logoutApi },
		'@/api/modules/okwhip-auth': { logoutWorkspaceSession: workspaceLogout },
		'@/i18n': { default: { global: { t: value => value } } },
		'@/router': { default: router },
	})
	store = source.default(pinia)
	return { store, router, navigations, storage, errors, confirm: () => confirmation.onConfirm() }
}

async function client(user) {
	const request = [],
		response = []
	const instance = {
		interceptors: {
			request: { use: handler => request.push(handler) },
			response: { use: (...handlers) => response.push(handlers) },
		},
	}
	await moduleAt('../api/index.ts', {
		axios: { default: { create: () => instance } },
		'@/router': { default: user.router },
		'@/store': { useUserStore: () => user.store },
		'@/utils': {
			apiUrlPrefix: '',
			isObject: value => value && typeof value === 'object',
			Message: { error() {} },
		},
	})
	return { track: request[0], success: response[0][0], failure: response[0][1] }
}

test('actual HTTP401 clears a persisted still-TTL token before navigating and settles request loading', async () => {
	const user = await session(),
		api = await client(user)
	assert.equal(Boolean(user.store.isLogin), true)
	let closed = 0,
		removed = 0
	const config = {
		method: 'get',
		url: '/settings/get_version',
		headers: {},
		signal: {
			aborted: false,
			addEventListener() {},
			removeEventListener() {
				removed++
			},
		},
		fetchOptions: { loadFn: () => closed++ },
	}
	api.track(config)
	const error = { config, response: { status: 401, data: { message: 'unauthorized' } } }
	await assert.rejects(api.failure(error), value => value === error)
	assert.equal(user.store.login.token, '')
	assert.equal(Boolean(user.store.isLogin), false)
	assert.equal(closed, 1)
	assert.equal(removed, 1)
	assert.deepEqual(user.navigations, [{ path: '/login', loggedIn: false }])
	await nextTick()
	assert.equal(JSON.parse(user.storage.get('UserStore')).login.expire, 0)
})

test('HTTP403 and ordinary network failures preserve the existing session', async () => {
	for (const status of [403, undefined]) {
		const user = await session(),
			api = await client(user)
		const error = {
			config: { headers: {} },
			...(status ? { response: { status } } : { code: 'ERR_NETWORK' }),
		}
		await assert.rejects(api.failure(error), value => value === error)
		assert.equal(user.store.login.token, 'synthetic-stale-token')
		assert.equal(Boolean(user.store.isLogin), true)
		assert.deepEqual(user.navigations, [])
	}
})

test('legacy body code401 still resets local authentication before login navigation', async () => {
	const user = await session(),
		api = await client(user)
	const data = { code: 401, success: false, msg: 'synthetic unauthorized' }
	await assert.rejects(api.success({ config: {}, data }), value => value === data)
	assert.equal(Boolean(user.store.isLogin), false)
	assert.deepEqual(user.navigations, [{ path: '/login', loggedIn: false }])
})

test('explicit logout resolves its confirmation and clears persisted login even when API rejects or is offline', async () => {
	for (const failure of [{ response: { status: 401 } }, Error('synthetic offline')]) {
		let calls = 0
		const user = await session(async () => {
			calls++
			throw failure
		})
		user.store.logout()
		assert.equal(calls, 0)
		assert.equal(Boolean(user.store.isLogin), true)
		await assert.doesNotReject(user.confirm())
		assert.equal(calls, 1)
		assert.equal(Boolean(user.store.isLogin), false)
		assert.deepEqual(user.navigations, [{ path: '/login', loggedIn: false }])
		await nextTick()
		assert.equal(JSON.parse(user.storage.get('UserStore')).login.token, '')
	}
})

test('successful explicit logout still calls the server once and resolves confirmation', async () => {
	let calls = 0
	const user = await session(async () => {
		calls++
	})
	user.store.logout()
	await user.confirm()
	assert.equal(calls, 1)
	assert.equal(Boolean(user.store.isLogin), false)
	assert.deepEqual(user.navigations, [{ path: '/login', loggedIn: false }])
})

test('workspace logout ok clears the store without the Bearer-dependent legacy logout', async () => {
	let legacy = 0,
		workspace = 0
	const user = await session(
		async () => {
			legacy++
		},
		async () => {
			workspace++
			return 'ok'
		}
	)
	user.store.logout()
	await user.confirm()
	assert.equal(workspace, 1)
	assert.equal(legacy, 0)
	assert.equal(Boolean(user.store.isLogin), false)
	assert.deepEqual(user.navigations, [{ path: '/login', loggedIn: false }])
	assert.deepEqual(user.errors, [])
	await nextTick()
	assert.equal(JSON.parse(user.storage.get('UserStore')).login.token, '')
})

test('workspace logout failure keeps the session, reports it and does not navigate', async () => {
	let legacy = 0
	const user = await session(
		async () => {
			legacy++
		},
		async () => 'failed'
	)
	user.store.logout()
	await assert.doesNotReject(user.confirm())
	assert.equal(legacy, 0)
	assert.equal(user.store.login.token, 'synthetic-stale-token')
	assert.equal(Boolean(user.store.isLogin), true)
	assert.deepEqual(user.navigations, [])
	assert.deepEqual(user.errors, ['user.logout.failed'])
})

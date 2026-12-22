import assert from 'node:assert/strict'
import test from 'node:test'
import * as vue from 'vue'
import { componentAt } from './local-ai-fixtures.mjs'
import * as routes from '../src/views/market/task/domain-check.ts'
import { checkMailRoutes, likelyUnreachable } from '../src/views/market/task/domain-check.ts'

function check(addresses, lookup, signal = new AbortController().signal, progress = () => {}) {
	return checkMailRoutes(addresses, signal, lookup, progress)
}

test('submit distinct normalized domains only and map unordered results to original addresses', async () => {
	const addresses = [
		'Beth+sales@Example.org',
		'Other@example.org',
		'Chris@example.com',
		'Dev@example.net',
		'Admin@nodot',
		'Alias@192.168.1.1',
		'contact@café.example',
		'help@unknown.test',
	]
	const result = await check(addresses, async payload => {
		assert.deepEqual(payload, {
			domains: ['example.org', 'example.com', 'example.net', 'xn--caf-dma.example', 'unknown.test'],
		})
		return {
			rows: [
				{ domain: 'example.com', status: 'no_mail' },
				{ domain: 'example.net', status: 'no_route' },
				{ domain: 'unknown.test', status: 'unknown' },
				{ domain: 'xn--caf-dma.example', status: 'fallback' },
				{ domain: 'example.org', status: 'mx' },
			],
		}
	})
	assert.deepEqual(
		result.map(row => row.address),
		addresses
	)
	assert.deepEqual(
		result.map(row => row.status),
		['mx', 'mx', 'no_mail', 'no_route', 'unknown', 'unknown', 'fallback', 'unknown']
	)
	assert.deepEqual(
		result.filter(likelyUnreachable).map(row => row.address),
		['Chris@example.com', 'Dev@example.net']
	)
})

test('batches are bounded and sequential with progress', async () => {
	const addresses = Array.from({ length: 101 }, (_, i) => 'test@d' + i + '.example.org')
	const sizes = []
	const progress = []
	let active = false
	const results = await check(
		addresses,
		async ({ domains }) => {
			assert.equal(active, false)
			active = true
			sizes.push(domains.length)
			await Promise.resolve()
			active = false
			return { rows: domains.map(domain => ({ domain, status: 'mx' })) }
		},
		undefined,
		(...args) => progress.push(args)
	)
	assert.equal(results.length, 101)
	assert.deepEqual(sizes, [50, 50, 1])
	assert.deepEqual(progress, [
		[0, 101],
		[50, 101],
		[100, 101],
		[101, 101],
	])
})

test('cancellation discards an outstanding result and stops the next batch', async () => {
	const control = new AbortController()
	const addresses = Array.from({ length: 51 }, (_, i) => 'test@d' + i + '.example.org')
	let calls = 0
	await assert.rejects(
		check(
			addresses,
			async ({ domains }, signal) => {
				calls++
				assert.equal(signal, control.signal)
				control.abort()
				return { rows: domains.map(domain => ({ domain, status: 'no_mail' })) }
			},
			control.signal
		),
		{ name: 'AbortError' }
	)
	assert.equal(calls, 1)
})

test('missing, duplicated, stale or unrecognized statuses cannot classify an address as invalid', async () => {
	const a = { domain: 'example.org', status: 'mx' }
	for (const rows of [
		null,
		[],
		[a],
		[a, a],
		[a, { domain: 'wrong.org', status: 'no_mail' }],
		[a, { domain: 'example.com', status: 'other' }],
		[a, { domain: 'example.com', status: 'constructor' }],
	]) {
		await assert.rejects(check(['a@example.org', 'b@example.com'], async () => ({ rows })))
	}
	await assert.rejects(
		check(['a@example.org'], async () => {
			throw new Error('network unavailable')
		})
	)
})

test('Amanda UI ignores stale checks, retains unresolved addresses, and never changes selection automatically', async () => {
	const props = vue.reactive({
		addresses: ['first@example.org', 'second@example.net'],
		disabled: false,
	})
	const user = vue.reactive({ login: { token: 'mock-only' }, isLogin: true })
	const sent = []
	let dispose
	const requests = []
	const vm = await componentAt(
		'market/task/components/AmandaDomainCheck.vue',
		props,
		{
			vue: {
				...vue,
				onBeforeUnmount(fn) {
					dispose = fn
				},
			},
			'@/store': { useUserStore: () => user },
			'@/views/overview/mail-health': {
				requestHealth: (action, payload, token, signal) =>
					new Promise(resolve => {
						requests.push({ action, payload, token, signal, resolve })
					}),
			},
			'../domain-check': routes,
		},
		{ AbortController, window: { setTimeout, clearTimeout } },
		{ expose() {}, emit: (...args) => sent.push(args) }
	)
	const old = vm.start()
	assert.equal(requests[0].action, 'amanda_domain_check')
	assert.deepEqual(requests[0].payload, { domains: ['example.org', 'example.net'] })
	props.addresses = ['third@example.com', 'second@example.net']
	assert.equal(requests[0].signal.aborted, true)
	const current = vm.start()
	requests[0].resolve({
		rows: [
			{ domain: 'example.org', status: 'no_mail' },
			{ domain: 'example.net', status: 'no_mail' },
		],
	})
	await old
	assert.equal(vm.rows.value.length, 0)
	assert.equal(vm.busy.value, true)
	requests[1].resolve({
		rows: [
			{ domain: 'example.com', status: 'no_route' },
			{ domain: 'example.net', status: 'unknown' },
		],
	})
	await current
	assert.equal(vm.risks.value.length, 1)
	assert.equal(vm.risks.value[0].address, 'third@example.com')
	assert.equal(vm.issues.value.length, 2)
	assert.deepEqual(sent, [])
	props.addresses = ['second@example.net']
	assert.equal(vm.issues.value.length, 1)
	assert.equal(vm.risks.value.length, 0)
	user.login.token = ''
	assert.equal(vm.issues.value.length, 0)
	dispose()
})

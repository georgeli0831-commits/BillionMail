import test from 'node:test'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import { componentAt } from './local-ai-fixtures.mjs'
import * as data from '../src/views/market/task/amanda-engagement.ts'
import * as dates from '../src/views/market/task/amanda-schedule.ts'

function item(reference, extra = {}) {
	return {
		reference,
		recipient: reference + '@example.invalid',
		company: 'Example Kitchens',
		subject: 'Product information',
		review_id: 8,
		sent_at: 1797901200,
		tracked: true,
		opens: 0,
		last_open: 0,
		automated: 0,
		suppressed: false,
		replied: false,
		links: [],
		...extra,
	}
}

const links = [
	{
		label: 'Catalog',
		url: 'https://okwhipwholesale.com/products',
		clicks: 3,
		last_click: 1797901700,
	},
	{ label: 'Pricing', url: 'https://okwhipwholesale.com/quote', clicks: 1, last_click: 1797901900 },
]
const report = {
	enabled: true,
	truncated: false,
	rows: [
		item('first', { opens: 5, last_open: 1797901600 }),
		item('second', { links, recipient: 'FIRST@example.invalid', review_id: 7 }),
		item('third', { automated: 2 }),
		item('fourth', { replied: true, tracked: false }),
		item('fifth', { links, suppressed: true, replied: true }),
	],
}

test('counts people once, keeps per-message history and never infers an open from a click', () => {
	const { rows } = data.readEngagement(report)
	const stats = Object.fromEntries(data.people(rows).map(({ key, count }) => [key, count]))
	assert.deepEqual(stats, {
		all: 4,
		opened: 1,
		clicked: 2,
		replied: 2,
		priority: 2,
		silent: 1,
		untracked: 1,
		automated: 1,
	})
	assert.deepEqual(
		rows.filter(row => data.matches(row, 'priority')).map(row => row.reference),
		['second', 'fourth']
	)
	assert.equal(data.matches(rows[1], 'opened'), false)
	assert.equal(data.clicks(rows[1]), 4)
	assert.equal(data.searchRows(rows, 'fIRSt', 0).length, 2)
	assert.equal(data.searchRows(rows, 'PRODUCT', 7).length, 1)
	assert.equal(data.searchRows(rows, 'Kitchens', 8).length, 4)
	assert.equal(data.searchRows(rows, 'PRICING', 8).length, 1)
	assert.equal(data.searchRows(rows, '', 9).length, 0)
})

test('malformed, repeated or incomplete history cannot turn into a valid report', () => {
	for (const value of [
		null,
		{},
		{ ...report, enabled: 'false' },
		{ ...report, rows: [item('a'), item('a')] },
		...[
			{ recipient: '' },
			{ tracked: 'true' },
			{ opens: -1 },
			{ sent_at: 10 ** 15 },
			{ links: [{ ...links[0], clicks: null }] },
			{ replied: 'yes' },
			{ suppressed: undefined },
		].map(extra => ({ ...report, rows: [item('a', extra)] })),
	])
		assert.throws(() => data.readEngagement(value))
	assert.deepEqual(data.readEngagement({ ...report, rows: [] }).rows, [])
})

async function mount(read) {
	const user = vue.reactive({ login: { token: 'synthetic' }, isLogin: true })
	const calls = []
	const page = await componentAt(
		'market/task/components/AmandaEngagement.vue',
		{ disabled: false },
		{
			vue: { ...vue, onBeforeUnmount() {} },
			'@/store': { useUserStore: () => user },
			'@/views/overview/mail-health': {
				requestHealth: (action, body, token, signal) => {
					calls.push({ action, body: JSON.stringify(body), token, signal })
					return read()
				},
			},
			'../amanda-schedule': dates,
			'../amanda-engagement': data,
		},
		{ window: { setTimeout, clearTimeout }, AbortController }
	)
	return { user, page, calls }
}

test('only explicit report reads, local search, no stale data after failed refresh or logout', async () => {
	let response = report
	const { page, user, calls } = await mount(() => response)
	assert.equal(calls.length, 0)
	page.show()
	await vue.nextTick()
	assert.equal(page.total.value, 4)
	page.query.value = 'kitchen'
	page.review.value = 7
	page.filter.value = 'clicked'
	assert.equal(page.total.value, 1)
	assert.equal(calls.length, 1)
	assert.equal(calls[0].action, 'amanda_engagement')
	assert.equal(calls[0].body, '{}')
	assert.equal(calls[0].token, 'synthetic')
	response = {}
	await page.load()
	assert.equal(page.error.value, true)
	assert.equal(page.report.value, undefined)
	response = report
	await page.load()
	assert.equal(page.total.value, 1)
	user.login.token = ''
	assert.equal(page.report.value, undefined)
	assert.equal(page.query.value, '')
	assert.equal(page.open.value, false)
	page.show()
	assert.equal(calls.length, 3)
})

test('closing or changing account cancels in-flight reads and ignores late responses', async () => {
	for (const close of [
		({ page }) => {
			page.open.value = false
		},
		({ user }) => {
			user.login.token = 'other'
		},
	]) {
		let complete
		const fixture = await mount(
			() =>
				new Promise(resolve => {
					complete = resolve
				})
		)
		fixture.page.show()
		fixture.page.show()
		assert.equal(fixture.calls.length, 1)
		close(fixture)
		assert.equal(fixture.calls[0].signal.aborted, true)
		complete(report)
		await vue.nextTick()
		assert.equal(fixture.page.report.value, undefined)
		assert.equal(fixture.page.open.value, false)
	}
})

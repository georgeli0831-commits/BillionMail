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
			{ channel: 'invalid' },
			{ variant: 'E' },
			{ campaign_id: 8 },
			{ campaign_id: 'invalid' },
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
			'@/views/mail-groups/GroupManager.vue': {},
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

test('dynamic segments deduplicate on the latest sent message, even out of order', () => {
	const rows = data.readEngagement({
		...report,
		rows: [
			item('old', { recipient: 'A@example.invalid', sent_at: 100, replied: true }),
			item('new', { recipient: 'a@example.invalid', sent_at: 200, opens: 2 }),
			item('blocked', { recipient: 'c@example.invalid', sent_at: 300, links }),
			item('earlier', { recipient: 'C@example.invalid', sent_at: 80, suppressed: true }),
			item('clicked', { links, sent_at: 150 }),
			item('anonymous', { automated: 2 }),
			item('plain', { tracked: false, replied: true }),
		],
	}).rows
	const latest = data.latestCustomers(rows.reverse())
	const segment = key =>
		latest
			.filter(row => data.inSegment(row, key))
			.map(row => row.reference)
			.sort()
	assert.equal(latest.length, 5)
	assert.deepEqual(segment('stopped'), ['blocked'])
	assert.deepEqual(segment('reply'), ['plain'])
	assert.deepEqual(segment('priority'), ['clicked', 'plain'])
	assert.deepEqual(segment('click'), ['clicked'])
	assert.deepEqual(segment('open'), ['new'])
	assert.deepEqual(segment('repeat'), ['new'])
	assert.deepEqual(segment('quiet'), ['anonymous'])
	assert.deepEqual(segment('untracked'), ['plain'])
	assert.equal(rows.find(row => row.reference === 'blocked').suppressed, true)
})

const recent = 'ws-' + 'a'.repeat(32)
const prior = 'ws-' + 'b'.repeat(32)
const variants = [
	item('newest', { campaign_id: recent, variant: 'D', sent_at: 1800000000 }),
	item('large', {
		campaign_id: prior,
		variant: 'B',
		channel: 'directmail',
		tracked: false,
		replied: true,
	}),
	item('first', { campaign_id: prior, variant: 'A', channel: 'amanda', opens: 2 }),
	item('second', {
		campaign_id: prior,
		variant: 'A',
		recipient: 'FIRST@example.invalid',
		links,
		opens: 1,
		replied: true,
	}),
	item('third', { campaign_id: prior, variant: 'A', automated: 3 }),
	item('fourth', { campaign_id: prior, variant: 'A', tracked: false, replied: true }),
	item('unassigned', { campaign_id: prior, variant: '' }),
	item('no-batch', { variant: 'A' }),
	item('legacy'),
]

test('A/B rates are per campaign, version, and distinct address, excluding non-tracked addresses from signal rates', () => {
	const campaigns = data.campaignReports(variants)
	assert.deepEqual(
		campaigns.map(c => c.id),
		[recent, prior]
	)
	assert.deepEqual(
		campaigns[1].versions.map(v => v.version),
		['A', 'B']
	)
	const [a, b] = campaigns[1].versions
	assert.equal(a.size, 3)
	assert.deepEqual(a.opens, { n: 1, denominator: 2, percent: '50%' })
	assert.deepEqual(a.clicks, { n: 1, denominator: 1, percent: '100%' })
	assert.deepEqual(campaigns[0].versions[0].clicks, { n: 0, denominator: 0, percent: '—' })
	assert.deepEqual(a.replies, { n: 2, denominator: 3, percent: '66.7%' })
	assert.equal(b.size, 1)
	assert.deepEqual(b.opens, { n: 0, denominator: 0, percent: '—' })
	assert.equal(b.replies.percent, '100%')
})

test('selecting a segment never writes or sends, clears stale choices, and cannot pick suppressed addresses', async () => {
	const { page, calls } = await mount(() => report)
	page.show()
	await vue.nextTick()
	page.view.value = 'groups'
	page.selectAll(true)
	assert.deepEqual([...page.selected.value], ['fourth@example.invalid'])
	page.segment.value = 'stopped'
	assert.equal(page.selected.value.length, 0)
	page.toggle('fifth@example.invalid')
	page.selectAll(true)
	assert.equal(page.selected.value.length, 0)
	page.segment.value = 'repeat'
	page.toggle('first@example.invalid')
	assert.equal(page.selected.value.length, 1)
	page.query.value = 'third'
	assert.equal(page.selected.value.length, 0)
	assert.equal(calls.length, 1)
	assert.equal(calls[0].action, 'amanda_engagement')
})

test('drilldown remains local and compares exact campaign and version only', async () => {
	const { page, calls } = await mount(() => ({ ...report, rows: variants }))
	page.show()
	await vue.nextTick()
	page.view.value = 'compare'
	assert.equal(page.campaign.value.id, recent)
	page.inspectVersion(prior, 'A')
	assert.equal(page.view.value, 'messages')
	assert.equal(page.filtered.value.length, 4)
	assert.equal(page.total.value, 3)
	page.view.value = 'groups'
	page.segment.value = 'reply'
	assert.equal(page.filtered.value.length, 1)
	page.resetFilters()
	assert.equal(page.versionScope.value, undefined)
	page.open.value = false
	assert.equal(page.campaignId.value, '')
	assert.equal(calls.length, 1)
})

test('same email can have distinct bounced and replied messages; date, list and reason drilldowns do not turn unknown into delivered', async () => {
	const recipient = 'shop@example.invalid'
	const time = Date.parse('2026-12-21T16:00:00Z') / 1000
	const older = item('before', {recipient, review_id:4, sent_at:time-1, replied:true, replies:2, replied_at:time+5, links})
	const newer = item('after', {recipient, review_id:5, sent_at:time, bounced_at:time+8, bounce_reason:'ali_frequency'})
	const invalid = item('invalid', {review_id:5, sent_at:time, bounce_reason:'invalid_domain'})
	const { page } = await mount(() => ({...report,rows:[newer,invalid,older]}))
	page.show(true)
	await vue.nextTick()
	assert.deepEqual(page.delivery.value,{accepted:3,bounced:2,unknown:1})
	assert.equal(page.total.value,2)
	page.pickReason('ali_frequency')
	assert.equal(page.total.value,1)
	assert.equal(page.filtered.value[0].reference,'after')
	assert.equal(data.matches(newer,'silent'),false)
	assert.equal(data.matches({...newer,links},'priority'),false)
	assert.equal(data.inSegment(newer,'quiet'),false)
	page.day.value='2026-12-21'
	assert.equal(page.total.value,0)
	page.pickReason('no_bounce')
	assert.equal(page.filtered.value[0].reference,'before')
	page.query.value='products'
	assert.equal(page.filtered.value[0].replies,2)
	page.resetFilters()
	page.review.value=5
	assert.deepEqual(page.delivery.value,{accepted:2,bounced:2,unknown:0})
	for(const extra of [{bounce_reason:'anything'},{bounce_reason:'__proto__'},{replies:-1},{bounced_at:0.1},{replied_at: -1}]) {
		assert.throws(()=> data.readEngagement({...report,rows:[{...newer,...extra}]}))
	}
})

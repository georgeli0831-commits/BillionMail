import assert from 'node:assert/strict'
import test from 'node:test'
import { ref } from 'vue'
import { componentAt } from './local-ai-fixtures.mjs'
import {
	assessmentGuidance,
	assessmentSettings,
	reviewCompany,
} from '../src/views/ai-center/assessment/recovery.ts'
import { resolveAssessmentEntry } from '../src/views/ai-center/assessment/entry.ts'

const temporary = {
	provider: 'brave',
	enabled: true,
	configured: true,
	storage_rights_confirmed: false,
	status: 'storage_rights_required',
}

test('temporary search navigation never calls a provider or permits a saved search', async () => {
	const requests = []
	const run = ref({ id: 'fixture', input: {} })
	const page = await componentAt(
		'ai-center/research/ExternalDiscovery.vue',
		{ strategy: { id: 1, version: 1 }, filters: {} },
		{
			'./ProviderStatus.vue': { default: {} },
			'./DiscoveryResults.vue': { default: {} },
			'./SearchPreview.vue': { default: {} },
			'./state': { copyFilters: filters => filters },
			'./use-discovery': {
				useDiscovery: () => ({
					run,
					busy: ref(false),
					start: input => requests.push(input),
					resume: id => requests.push(id),
				}),
			},
		},
		{ useRoute: () => ({ query: {} }) }
	)
	const events = []
	page.previewSection.value = {
		focus: () => events.push('focus'),
		scrollIntoView: () => events.push('scroll'),
	}
	page.query.value = 'synthetic bakery'
	page.status.value = temporary
	assert.equal(page.temporaryOnly.value, true)
	page.focusPreview()
	assert.deepEqual(events, ['focus', 'scroll'])
	for (const status of [temporary, { ...temporary, status: 'ready' }, null]) {
		page.status.value = status
		assert.equal(page.canSearch.value, false)
		await page.search(0)
		await page.nextPage(1)
	}
	assert.deepEqual(requests, [])
	page.status.value = { ...temporary, status: 'ready', storage_rights_confirmed: true }
	assert.equal(page.canSearch.value, true)
	assert.deepEqual(requests, [])
	await page.search(0)
	assert.equal(requests.length, 1)
})

test('refresh immediately clears stale permission and rejects inconsistent provider flags', async () => {
	const updates = []
	let result = temporary
	const page = await componentAt(
		'ai-center/research/ProviderStatus.vue',
		{},
		{ '@/api/modules/sourcing-search': { sourcingSearchProviderStatus: async () => result } },
		{},
		{ expose() {}, emit: (name, status) => updates.push([name, status]) }
	)
	await page.load()
	assert.equal(page.failed.value, false)
	assert.equal(updates.at(-1)[1].status, 'storage_rights_required')
	result = { ...temporary, status: 'ready' }
	const loading = page.load()
	assert.equal(updates.at(-1)[1], null)
	await loading
	assert.equal(page.failed.value, true)
	assert.equal(updates.at(-1)[1], null)
})

test('assessment recovery links reopen one company without starting research or forwarding arbitrary data', async () => {
	assert.match(assessmentGuidance('MODEL_NO_USABLE_FINDINGS'), /产品页/)
	assert.match(assessmentGuidance('ROBOTS_DENIED'), /禁止自动抓取/)
	assert.equal(assessmentSettings('ROBOTS_DENIED'), undefined)
	assert.equal(assessmentSettings('NOT_CONFIGURED')?.to, '/settings/ai-model')
	assert.equal(assessmentSettings('BUDGET_REACHED')?.to, '/outreach/strategies')
	for (const unsafe of ['__proto__', 'private message', 'constructor']) {
		assert.equal(assessmentGuidance(unsafe).includes(unsafe), false)
		assert.equal(assessmentSettings(unsafe), undefined)
	}
	assert.equal(reviewCompany(1, 0), undefined)
	assert.equal(reviewCompany(-1, 10), undefined)
	const entry = reviewCompany(12, 34)
	assert.deepEqual(entry.query, { company_id: '12', strategy_id: '34' })
	const calls = []
	const loaded = await resolveAssessmentEntry(entry.query.company_id, entry.query.strategy_id, {
		company: async id => {
			calls.push(id)
			return { company: { id, strategy_id: 34 } }
		},
		strategy: async id => {
			calls.push(id)
			return { id, status: 'active' }
		},
	})
	assert.deepEqual(calls, [12, 34])
	assert.equal(loaded.company.id, 12)
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { whatsappAcquisitionCapability } from '../src/views/whatsapp/capabilities.ts'
import { assessmentSnapshot } from '../src/views/ai-center/assessment/state.ts'
import { resolveAssessmentPreselection } from '../src/views/ai-center/assessment/entry.ts'
import { strategy } from './acquisition-fixtures.mjs'

test('W2 requires its literal capability and every original workspace dependency', () => {
	const ready = {
		okwhip_w1_enabled: true,
		okwhip_w2_enabled: true,
		okwhip_u3_enabled: true,
		okwhip_u1_enabled: true,
	}
	assert.equal(whatsappAcquisitionCapability(ready), true)
	for (const value of [
		undefined,
		{},
		{ ...ready, okwhip_w2_enabled: 'true' },
		{ ...ready, okwhip_w1_enabled: false },
		{ ...ready, okwhip_u3_enabled: false },
		{ ...ready, okwhip_u1_enabled: false },
	])
		assert.equal(whatsappAcquisitionCapability(value), false)
})
test('default email assessment keeps its original wire object while explicit WhatsApp adds target_channel', () => {
	const source = strategy()
	const email = assessmentSnapshot(source, source.config.filters, [11], 'screen', null, {})
	assert.equal('target_channel' in email, false)
	const whatsapp = assessmentSnapshot(
		source,
		source.config.filters,
		[11],
		'screen',
		null,
		{},
		'whatsapp'
	)
	assert.deepEqual(whatsapp, { ...email, target_channel: 'whatsapp' })
	assert.throws(() =>
		assessmentSnapshot(source, source.config.filters, [11], 'screen', null, {}, 'invented_channel')
	)
})
test('WhatsApp preselection reads authoritative company and exact strategy version without starting research', async () => {
	const calls = [],
		source = strategy()
	const entry = await resolveAssessmentPreselection(
		{ company_id: 11, company_version: 2, strategy_id: 7, strategy_version: 3 },
		{
			company: async id => {
				calls.push(['get_company', id])
				return { company: { id, version: 2, strategy_id: 7 } }
			},
			strategy: async (id, version) => {
				calls.push(['get_strategy', id, version])
				return source
			},
		}
	)
	assert.deepEqual(calls, [
		['get_company', 11],
		['get_strategy', 7, 3],
	])
	assert.equal(entry.companyChanged, false)
	assert.equal(entry.strategy.version, 3)
})
test('changed company preselection is disclosed and wrong company/strategy references fail closed', async () => {
	const request = { company_id: 11, company_version: 2, strategy_id: 7, strategy_version: 3 }
	const api = {
		company: async id => ({ company: { id, version: 4, strategy_id: 7 } }),
		strategy: async () => strategy(),
	}
	assert.equal((await resolveAssessmentPreselection(request, api)).companyChanged, true)
	await assert.rejects(resolveAssessmentPreselection({ ...request, strategy_id: 8 }, api))
	await assert.rejects(resolveAssessmentPreselection({ ...request, company_version: 0 }, api))
	await assert.rejects(
		resolveAssessmentPreselection(request, {
			...api,
			strategy: async () => ({ ...strategy(), version: 9 }),
		})
	)
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { aiCenterCapabilities } from '../src/views/ai-center/capabilities.ts'

test('AI center fails closed and respects independent feature flags', () => {
	for (const value of [
		null,
		[],
		undefined,
		{},
		{ okwhip_search_enabled: true },
		{ okwhip_u1_enabled: true, okwhip_u3_enabled: false, okwhip_search_enabled: true },
	])
		assert.deepEqual(aiCenterCapabilities(value), { search: false, ai: false })
	const enabled = { okwhip_u1_enabled: true, okwhip_u3_enabled: true }
	assert.deepEqual(aiCenterCapabilities({ ...enabled, okwhip_search_enabled: true }), {
		search: true,
		ai: false,
	})
	assert.deepEqual(aiCenterCapabilities({ ...enabled, okwhip_u5_enabled: true }), {
		search: false,
		ai: true,
	})
	assert.deepEqual(
		aiCenterCapabilities({ ...enabled, okwhip_search_enabled: 'true', okwhip_u5_enabled: 1 }),
		{ search: false, ai: false }
	)
})

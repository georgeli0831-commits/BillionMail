import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createI18n } from 'vue-i18n'
import {
	suppressionCount,
	suppressionEnabled,
	validSuppressionPage,
	writeIntent,
} from '../src/views/outreach/suppressions/state.ts'

test('only an exact enabled capability may expose the new navigation', () => {
	for (const value of [
		undefined,
		null,
		{},
		{ okwhip_u1_enabled: false },
		{ okwhip_u1_enabled: 'true' },
		{ okwhip_u1_enabled: 1 },
	]) {
		assert.equal(suppressionEnabled(value), false)
	}
	assert.equal(suppressionEnabled({ okwhip_u1_enabled: true }), true)
})

test('unknown suppression counts stay unknown, while an explicit zero is shown', () => {
	for (const value of [undefined, null, '0', -1, 1.5, NaN, Infinity]) {
		assert.equal(suppressionCount(value), undefined)
	}
	assert.equal(suppressionCount(0), 0)
	assert.equal(suppressionCount(3), 3)
})

test('a failed write retry reuses its key and changed content is a new intent', () => {
	let sequence = 0
	const key = () => `synthetic-key-${++sequence}`
	const input = { kind: 'email', value: 'person@example.invalid', reason: 'Stop' }
	const first = writeIntent(null, input, key)
	assert.equal(writeIntent(first, { ...input }, key), first)
	const changed = writeIntent(first, { ...input, reason: 'Corrected reason' }, key)
	assert.notEqual(changed.idempotency_key, first.idempotency_key)
	const remove = { id: 1, confirm: true }
	const removal = writeIntent(null, remove, key)
	assert.equal(writeIntent(removal, remove, key), removal)
	assert.equal(sequence, 3)
})

test('list shape rejects malformed data rather than rendering a false empty state', () => {
	const entry = {
		id: 1,
		kind: 'email',
		value: 'person@example.invalid',
		reason: 'Stop',
		source: 'synthetic',
		created_at: 1795910400,
		updated_at: 1795910400,
		created_by: '1',
	}
	assert.equal(validSuppressionPage({ list: [entry], total: 1 }), true)
	assert.equal(validSuppressionPage({ list: [], total: 0 }), true)
	for (const malformed of [
		null,
		{},
		{ list: [], total: '0' },
		{ list: [{ ...entry, kind: 'invalid' }], total: 1 },
		{ list: [{ ...entry, created_at: undefined }], total: 1 },
	]) {
		assert.equal(validSuppressionPage(malformed), false)
	}
})

test('all five original language selections resolve every new key', () => {
	const packs = Object.fromEntries(
		['zh', 'en', 'ja'].map(language => [
			language,
			JSON.parse(readFileSync(new URL(`../src/i18n/lang/${language}.json`, import.meta.url))),
		])
	)
	const keys = [
		'outreach.title',
		...Object.keys(packs.en.outreach.suppressions).map(key => `outreach.suppressions.${key}`),
	]
	for (const locale of ['zh', 'en', 'ja', 'de', 'tr']) {
		const { t } = createI18n({
			legacy: false,
			locale,
			fallbackLocale: 'en',
			messages: packs,
			missingWarn: false,
			fallbackWarn: false,
		}).global
		for (const key of keys) assert.notEqual(t(key), key, `${locale}: ${key}`)
	}
})

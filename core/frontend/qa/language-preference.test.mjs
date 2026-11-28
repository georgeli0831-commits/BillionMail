import assert from 'node:assert/strict'
import { test } from 'node:test'
import { initialLanguage, rememberLanguage } from '../src/i18n/language.ts'

test('a fresh or invalid browser preference starts in Chinese', () => {
	globalThis.localStorage = { getItem: () => null }
	assert.equal(initialLanguage(), 'zh')
	globalThis.localStorage = { getItem: () => 'invalid-language' }
	assert.equal(initialLanguage(), 'zh')
})

test('every original language choice survives a reload', () => {
	const values = new Map()
	globalThis.localStorage = {
		getItem: key => values.get(key) ?? null,
		setItem: (key, value) => values.set(key, value),
	}
	for (const language of ['en', 'ja', 'zh', 'de', 'tr']) {
		rememberLanguage(language)
		assert.equal(initialLanguage(), language)
	}
})

test('blocked browser storage cannot break console startup or switching', () => {
	globalThis.localStorage = {
		getItem: () => { throw new Error('synthetic storage denial') },
		setItem: () => { throw new Error('synthetic storage denial') },
	}
	assert.equal(initialLanguage(), 'zh')
	assert.doesNotThrow(() => rememberLanguage('en'))
})

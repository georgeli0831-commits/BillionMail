import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createI18n } from 'vue-i18n'
import { hasVisibleUnsubscribeLink, oneClickEnabled, showUnsubscribeWarning } from '../src/views/market/task/unsubscribe-warning.ts'

test('one-click warnings require a literal runtime capability and selected template', () => {
	for (const value of [undefined, null, {}, { okwhip_u2_enabled: false }, { okwhip_u2_enabled: 'true' }, { okwhip_u2_enabled: 1 }]) {
		assert.equal(oneClickEnabled(value), false)
	}
	assert.equal(oneClickEnabled({ okwhip_u2_enabled: true }), true)
	for (const id of [undefined, null, 0, -1]) assert.equal(showUnsubscribeWarning(true, id, ''), false)
	assert.equal(showUnsubscribeWarning(false, 1, ''), false)
	assert.equal(showUnsubscribeWarning(true, 1, '<p>Offer</p>'), true)
})

test('visible links clear the advisory; text, comments and hidden links do not', () => {
	for (const html of [
		'<a href="{{ UnsubscribeURL . }}">Unsubscribe</a>',
		"<a href='{{UnsubscribeURL .}}'><span>退订</span></a>",
		'<a href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
	]) {
		assert.equal(hasVisibleUnsubscribeLink(html), true, html)
		assert.equal(showUnsubscribeWarning(true, 1, html), false)
	}
	for (const html of [
		'{{ UnsubscribeURL . }}',
		'<!-- <a href="{{ UnsubscribeURL . }}">Unsubscribe</a> -->',
		'<a href="{{ UnsubscribeURL . }}">&nbsp;</a>',
		'<a style="display:none" href="{{ UnsubscribeURL . }}">Unsubscribe</a>',
		'<div style="visibility:hidden"><a href="{{ UnsubscribeURL . }}">Unsubscribe</a></div>',
		'<div hidden="hidden"><a href="{{ UnsubscribeURL . }}">Unsubscribe</a></div>',
		'<template><a href="{{ UnsubscribeURL . }}">Unsubscribe</a></template>',
	]) assert.equal(hasVisibleUnsubscribeLink(html), false, html)
})

test('boolean hidden attributes and hidden-only labels retain the warning', () => {
	for (const html of [
		'<a hidden href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
		'<a href="__UNSUBSCRIBE_URL__" hidden>Unsubscribe</a>',
		'<a href="__UNSUBSCRIBE_URL__"><span hidden>Unsubscribe</span></a>',
		'<a href="__UNSUBSCRIBE_URL__"><strong><span hidden>Unsubscribe</span></strong></a>',
	]) {
		assert.equal(hasVisibleUnsubscribeLink(html), false, html)
		assert.equal(showUnsubscribeWarning(true, 1, html), true, html)
	}
	for (const html of [
		'<a href="__UNSUBSCRIBE_URL__"><span hidden>Hidden</span> Unsubscribe</a>',
		'<a href="__UNSUBSCRIBE_URL__">Unsubscribe<span hidden>Hidden</span></a>',
	]) {
		assert.equal(hasVisibleUnsubscribeLink(html), true, html)
		assert.equal(showUnsubscribeWarning(true, 1, html), false, html)
	}
})

test('only a real well-formed href attribute may clear the warning; first duplicate wins', () => {
	for (const html of [
		'<a data-href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
		`<a title='href="__UNSUBSCRIBE_URL__"'>Unsubscribe</a>`,
		'<a href="https://example.invalid" href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
		'<a href href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
		'<a href="__UNSUBSCRIBE_URL__" title="broken>Unsubscribe</a>',
		'<a title="text"href="__UNSUBSCRIBE_URL__">Unsubscribe</a>',
	]) {
		assert.equal(hasVisibleUnsubscribeLink(html), false, html)
		assert.equal(showUnsubscribeWarning(true, 1, html), true, html)
	}
	for (const html of [
		'<a href="__UNSUBSCRIBE_URL__" href="https://example.invalid">Unsubscribe</a>',
		`<a title='href="https://example.invalid"' HREF="__UNSUBSCRIBE_URL__">Unsubscribe</a>`,
		'<a href=__UNSUBSCRIBE_URL__>Unsubscribe</a>',
	]) assert.equal(hasVisibleUnsubscribeLink(html), true, html)
})

test('entity-only invisible labels do not clear the warning; encoded text remains visible', () => {
	for (const label of ['&#32;', '&#xA0;', '&#8203;', '&#x200D;', '&Tab;', '&NewLine;', '&ZeroWidthSpace;', '&emsp;']) {
		const html = `<a href="__UNSUBSCRIBE_URL__">${label}</a>`
		assert.equal(hasVisibleUnsubscribeLink(html), false, label)
		assert.equal(showUnsubscribeWarning(true, 1, html), true, label)
	}
	for (const label of ['&#36864;&#35746;', '&#32;Unsubscribe&#8203;', '&ZeroWidthSpace;退订']) {
		const html = `<a href="__UNSUBSCRIBE_URL__">${label}</a>`
		assert.equal(hasVisibleUnsubscribeLink(html), true, label)
		assert.equal(showUnsubscribeWarning(true, 1, html), false, label)
	}
})

test('the original five languages retain a readable new warning via English fallback', () => {
	const messages = Object.fromEntries(['zh', 'en', 'ja'].map(locale => [locale, JSON.parse(readFileSync(new URL(`../src/i18n/lang/${locale}.json`, import.meta.url)))]))
	const key = 'market.task.edit.unsubscribeWarning'
	for (const locale of ['zh', 'en', 'ja', 'de', 'tr']) {
		const { t } = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages, missingWarn: false, fallbackWarn: false }).global
		assert.notEqual(t(key), key)
	}
})

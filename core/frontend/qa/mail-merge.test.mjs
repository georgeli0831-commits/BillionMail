import assert from 'node:assert/strict'
import test from 'node:test'
import { cleanField, personalizeText, personalizeSubject } from '../src/views/market/task/amanda.ts'
import {
	greeting,
	readFields,
	showFields,
	incompleteFields,
} from '../src/views/market/task/merge-copy.ts'

test('the same worksheet fields work in a subject and a message without expanding HTML', () => {
	const row = { contact: '林女士', company: 'O’Connor & Lu' }
	const title = 'Hello 【联系人】 at 【公司】'
	assert.equal(showFields(readFields(title)), title)
	assert.equal(personalizeText(readFields(title), row), 'Hello 林女士 at O’Connor & Lu')
	assert.equal(
		personalizeText('Dear {{contact}},\n\nFor {{ company }}', row),
		'Dear 林女士,\n\nFor O’Connor & Lu'
	)
	assert.equal(
		personalizeText('{{company}} and {{company}}', { company: 'A $& B' }),
		'A $& B and A $& B'
	)
})
test('one-click greeting replaces the AI salutation and falls back without invented names', () => {
	const message = greeting('Hi {{contact}},\n\nA question.')
	assert.equal(greeting(message), message)
	assert.equal(message, 'Dear {{contact}},\n\nA question.')
	assert.equal(
		personalizeText(message, { contact: 'Amy', company: 'Lab' }),
		'Dear Amy,\n\nA question.'
	)
	assert.equal(personalizeText(message, { company: 'Lab' }), 'Dear Lab,\n\nA question.')
	assert.equal(personalizeText(message, { company: 'Lab Team' }), 'Dear Lab Team,\n\nA question.')
	assert.equal(personalizeText(message), 'Hello,\n\nA question.')
	assert.equal(personalizeText('Dear {{company}},', { company: 'Lab' }), 'Dear Lab,')
	assert.equal(personalizeText('Hi {{contact}},', { company: 'Lab' }), 'Hi Lab,')
	assert.equal(personalizeText('Dear {{company}} team,', { company: 'Lab' }), 'Dear Lab team,')
	assert.equal(personalizeText('{{contact}}，您好', { company: '示例公司' }), '示例公司，您好')
	assert.equal(personalizeText('Hola {{contact}},', { company: 'Lab' }), 'Hola Lab,')
	assert.equal(greeting('Hi there,\n\nA question.'), message)
})
test('invalid contacts, spreadsheet formulas and unresolved fields never become a greeting', () => {
	for (const value of [
		'alice@example.invalid',
		'\u200fName',
		'<script>',
		'=A1',
		'Ali\nce',
		'{{company}}',
		'A'.repeat(181),
	]) {
		assert.equal(cleanField(value), '')
		assert.equal(personalizeText('Dear {{contact}},', { contact: value, company: value }), 'Hello,')
	}
	assert.equal(cleanField('𠮷'.repeat(180)), '𠮷'.repeat(180))
	assert.equal(cleanField('𠮷'.repeat(181)), '')
	for (const value of ['{{unknown}}', '{{contact', '【联系人】', '【公司】', 'broken}}']) {
		assert.ok(incompleteFields(value))
	}
	assert.equal(incompleteFields('Ready for Alice'), false)
})

test('subject addresses the contact, then the company, then a neutral team', () => {
	const template = 'A question for {{contact}}'
	assert.equal(
		personalizeSubject(template, { contact: 'Luca', company: 'Test' }, 'Hi'),
		'A question for Luca'
	)
	assert.equal(
		personalizeSubject(template, { contact: '', company: 'Test' }, 'Hi'),
		'A question for Test'
	)
	assert.equal(personalizeSubject(template, undefined, 'Hi'), 'A question for your team')
})

test('one-click greeting replaces an old named greeting and keeps actual sentence text', () => {
	assert.equal(
		greeting('Dear Jane Smith,\n\nPlease review.'),
		'Dear {{contact}},\n\nPlease review.'
	)
	assert.equal(
		greeting('Dear buyers, here are the details.'),
		'Dear {{contact}},\n\nDear buyers, here are the details.'
	)
	assert.equal(greeting('Hi {{contact}},\n\n  Indented'), 'Dear {{contact}},\n\n  Indented')
	assert.equal(incompleteFields('For 【联系人'), true)
})

import test from 'node:test'
import assert from 'node:assert/strict'
import {
	TransferSession,
	validManualReference,
} from '../src/views/whatsapp/acquisition/transfer-state.ts'
import { deferred } from './acquisition-fixtures.mjs'
import { identity } from './whatsapp-fixtures.mjs'

const input = () => ({
	company_id: 11,
	company_version: 2,
	contact_kind: 'phone',
	canonical: '+14155550123',
	account_ref: 'sales-team',
	user_id: 'manual-known-reference',
	display_name: 'Synthetic contact',
	notes: '',
})
const result = () => ({
	identity: identity(1, 1),
	related_id: 1,
	review_status: 'pending_confirmation',
	contact: {
		kind: 'phone',
		canonical: '+14155550123',
		phone_e164: '+14155550123',
		whatsapp_url: '',
		source_status: 'source_unverified',
		consent_status: 'consent_unknown',
		platform_verified: false,
		provenance: [],
	},
})
test('constructing the transfer controller performs no write or identity inference', () => {
	let calls = 0
	new TransferSession(
		async () => {
			calls++
			return result()
		},
		() => {}
	)
	assert.equal(calls, 0)
	assert.equal(validManualReference('', 100), false)
})
test('owner transfer sends the explicit company/contact and manually supplied references without phone or consent fields', async () => {
	let sent
	const session = new TransferSession(
		async value => {
			sent = value
			return result()
		},
		() => {}
	)
	assert.ok(await session.submit(input()))
	assert.deepEqual(sent.input, input())
	assert.ok(sent.idempotency_key)
	assert.equal('phone' in sent.input, false)
	assert.equal('consent_status' in sent.input, false)
})
test('uncertain owner transfer retries preserve exact version and operation key', async () => {
	const sent = []
	const session = new TransferSession(
		async value => {
			sent.push(structuredClone(value))
			if (sent.length === 1) throw Error('lost response')
			return result()
		},
		() => {}
	)
	assert.equal(await session.submit(input()), null)
	assert.ok(await session.submit(input()))
	assert.deepEqual(sent[0], sent[1])
	assert.equal(sent[1].input.company_version, 2)
})
test('confirmed owner refusal clears the intent and permits a fresh operation after review', async () => {
	const sent = []
	const session = new TransferSession(
		async value => {
			sent.push(value)
			if (sent.length === 1) throw { code: 1006, success: false }
			return result()
		},
		() => {}
	)
	await session.submit(input())
	assert.match(session.state.error, /公司版本/)
	await session.submit(input())
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
})
test('a changed manual form cannot mutate the original request after its response is lost', async () => {
	const sent = []
	const session = new TransferSession(
		async value => {
			sent.push(structuredClone(value))
			throw Error('unknown')
		},
		() => {}
	)
	const form = input()
	await session.submit(form)
	form.notes = 'New manual note'
	await session.submit(form)
	assert.equal(sent[0].input.notes, '')
	assert.notEqual(sent[0].idempotency_key, sent[1].idempotency_key)
})
test('double clicks and late disposal never create an extra transfer', async () => {
	const response = deferred()
	let calls = 0,
		changes = 0
	const session = new TransferSession(
		async () => {
			calls++
			return response.promise
		},
		() => {
			changes++
		}
	)
	const waiting = session.submit(input())
	assert.equal(await session.submit(input()), null)
	session.dispose()
	const before = changes
	response.resolve(result())
	assert.equal(await waiting, null)
	assert.equal(calls, 1)
	assert.equal(changes, before)
})
test('a false permission or mismatched contact acknowledgement is not presented as a successful transfer', async () => {
	for (const patch of [
		value => ({ ...value, review_status: 'verified' }),
		value => ({ ...value, identity: identity(1, 1, { consent_status: 'opted_in' }) }),
		value => ({ ...value, identity: identity(1, 1, { company_id: 99 }) }),
		value => ({ ...value, identity: identity(NaN, 1) }),
		value => ({ ...value, contact: { ...value.contact, canonical: '+14155559999' } }),
	]) {
		const session = new TransferSession(
			async () => patch(result()),
			() => {}
		)
		assert.equal(await session.submit(input()), null)
		assert.match(session.state.error, /结果未确认/)
	}
})
test('manual references accept existing internal labels but reject empty, whitespace and unbounded identifiers', () => {
	assert.equal(validManualReference('sales.team+known@example', 100), true)
	for (const value of ['', 'not a reference', '<script>', 'x'.repeat(101)])
		assert.equal(validManualReference(value, 100), false)
})

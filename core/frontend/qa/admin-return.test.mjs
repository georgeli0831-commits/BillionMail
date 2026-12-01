import assert from 'node:assert/strict'
import { test } from 'node:test'
import { resolveAdminReturnUrl } from '../src/utils/admin-return.ts'

test('only a fixed, configured HTTPS admin overview is a production return target', () => {
	assert.equal(resolveAdminReturnUrl('https://workspace.example.test/admin/overview'), 'https://workspace.example.test/admin/overview')
	for (const value of [undefined, null, {}, '', '/admin/overview', '//example.test/admin/overview',
		'javascript:alert(1)', 'https://user:password@example.test/admin/overview',
		'https://example.test/admin/overview?return=https://other.example',
		'https://example.test/admin/overview#fragment', 'https://example.test/admin/mail',
		' https://example.test/admin/overview', 'https://example.test/admin/overview\n']) {
		assert.equal(resolveAdminReturnUrl(value), '')
	}
})

test('HTTP local return is isolated to the explicit local preview build', () => {
	const local = 'http://127.0.0.1:4350/admin/overview'
	assert.equal(resolveAdminReturnUrl(local), '')
	assert.equal(resolveAdminReturnUrl(local, true), local)
	for (const value of ['http://example.test/admin/overview', 'http://127.0.0.1:4351/admin/overview',
		'http://127.0.0.1:4350/admin/overview?next=external', 'http://user:pass@127.0.0.1:4350/admin/overview']) {
		assert.equal(resolveAdminReturnUrl(value, true), '')
	}
})

test('return_to joins only an /admin path to the configured admin origin', async () => {
	const { resolveAdminReturnTarget } = await import('../src/utils/admin-return.ts')
	const base = 'https://workspace.example.test/admin/overview'
	assert.equal(resolveAdminReturnTarget(base, '/admin'), 'https://workspace.example.test/admin')
	assert.equal(resolveAdminReturnTarget(base, '/admin/inquiries'), 'https://workspace.example.test/admin/inquiries')
	assert.equal(resolveAdminReturnTarget(base, '/admin/settings/ai/'), 'https://workspace.example.test/admin/settings/ai/')
	for (const value of [null, undefined, '', '/', '/administrator', '/admin/../x', '//evil.test/admin', 'https://evil.test/admin',
		'/admin?x=1', '/admin#f', '/admin/a b', '/admin/%2e%2e', '/admin\\evil', 'javascript:alert(1)', '/admin/' + 'a'.repeat(200)]) {
		assert.equal(resolveAdminReturnTarget(base, value), '')
	}
	assert.equal(resolveAdminReturnTarget('', '/admin'), '')
})

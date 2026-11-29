import test from 'node:test'
import assert from 'node:assert/strict'
import { suggestMapping, importFields } from '../src/views/outreach/sourcing/import-fields.ts'

test('four optional channel columns map to their exact source fields without altering file values', () => {
	const columns = [
		'Company',
		'Telephone',
		'Phone Source URL',
		'WhatsApp Link',
		'WhatsApp Source URL',
	]
	const mapping = suggestMapping(columns)
	assert.equal(mapping.phone, 1)
	assert.equal(mapping.phone_source_url, 2)
	assert.equal(mapping.whatsapp_url, 3)
	assert.equal(mapping.whatsapp_source_url, 4)
	assert.deepEqual(columns, [
		'Company',
		'Telephone',
		'Phone Source URL',
		'WhatsApp Link',
		'WhatsApp Source URL',
	])
	assert.equal(
		importFields.filter(field =>
			['phone', 'phone_source_url', 'whatsapp_url', 'whatsapp_source_url'].includes(field.value)
		).length,
		4
	)
})
test('ordinary telephone or mobile headings never imply a WhatsApp URL or source', () => {
	for (const heading of ['phone', 'telephone', 'tel', 'mobile', '联系电话', '手机号']) {
		const mapping = suggestMapping([heading])
		assert.equal(mapping.phone, 0)
		assert.equal(mapping.whatsapp_url, null)
		assert.equal(mapping.whatsapp_source_url, null)
	}
})
test('Chinese source aliases remain channel-specific and every new mapping remains optional', () => {
	const mapping = suggestMapping(['公司名称', '电话来源网址', 'WhatsApp链接', 'WhatsApp来源网址'])
	assert.equal(mapping.name, 0)
	assert.equal(mapping.phone, null)
	assert.equal(mapping.phone_source_url, 1)
	assert.equal(mapping.whatsapp_url, 2)
	assert.equal(mapping.whatsapp_source_url, 3)
	const absent = suggestMapping(['公司名称'])
	for (const key of ['phone', 'phone_source_url', 'whatsapp_url', 'whatsapp_source_url'])
		assert.equal(absent[key], null)
	assert.equal('platform_verified' in absent, false)
	assert.equal('consent_status' in absent, false)
})

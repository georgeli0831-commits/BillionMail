import test from 'node:test'
import assert from 'node:assert/strict'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'
import { parseSheet } from '../src/views/outreach/sourcing/parser-core.ts'
import { suggestMapping } from '../src/views/outreach/sourcing/import-fields.ts'
import XLSX from 'xlsx/dist/xlsx.full.min.js'

test('700 trade contacts import as candidates with no inferred permission', () => {
	const contacts = Array.from({ length: 700 }, (_, i) => [
		'Fixture ' + i,
		'buyer' + i + '@example.invalid',
		['展会', '官网', 'Facebook'][i % 3],
		'yes',
	])
	const rows = [['公司名称', '邮箱', '备注', 'consent_status'], ...contacts]
	const book = XLSX.utils.book_new()
	XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet(rows), '模拟客户')
	for (const kind of ['xlsx', 'biff8', 'csv']) {
		const bytes = XLSX.write(book, { bookType: kind, type: 'buffer' })
		const file = 'fixture.' + (kind === 'biff8' ? 'xls' : kind)
		const data = parseSheet(
			bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
			file,
			0
		)
		const mapping = suggestMapping(data.columns)
		assert.equal(data.rows.length, 700)
		assert.equal(mapping.name, 0)
		assert.equal(mapping.email, 1)
		assert.equal(mapping.notes, 2)
		assert.ok(!Object.values(mapping).includes(3))
		assert.equal(data.rows[699][mapping.email], 'buyer699@example.invalid')
	}
})

async function mount(changes = {}, expectedRecipients = ['buyer@example.invalid']) {
	const queued = []
	const sender = {
		email: 'sales@example.invalid',
		display_name: 'Test | Sample',
		reply_to: 'reply@example.invalid',
		reply_confirmed: true,
	}
	const settings = {
		ready: true,
		sender_identities: [sender],
		postal_address: '100 Example Street',
	}
	const defaults = await moduleAt('market/task/compose-defaults.ts', {})
	const page = await componentAt(
		'outreach/sourcing/BulkMailCampaign.vue',
		{ reviewId: 12, disabled: false, expectedRecipients },
		{
			'@/api/modules/mail-provider': { getMailProviderSettings: async () => settings },
			'@/api/modules/market/template': {
				getTemplateAll: async () => [{ id: 21, temp_name: 'Fixture', subject: 'AD Product sheet' }],
			},
			'@/views/market/task/compose-defaults': defaults,
			'@/api/modules/bulk-mail-preview': {
				previewBulkMailCampaign: async input => ({
					...input,
					queue_allowed: true,
					queue_block_reason: '',
					sender,
					body_text: 'Review\nUnsubscribe',
					recipients: ['buyer@example.invalid'],
					fingerprint: 'a'.repeat(64),
					...changes,
				}),
				queueBulkMailCampaign: async (input, key) => {
					queued.push([input, key])
					return { task_id: 9, recipient_count: 1 }
				},
			},
		}
	)
	await page.loadOptions()
	page.template.value = 21
	return { page, queued }
}

test('mail preview requires a body, binds all recipients and never queues on its own', async () => {
	const { page, queued } = await mount()
	await page.preview()
	assert.equal(page.prepared.value.result.body_text, 'Review\nUnsubscribe')
	assert.equal(queued.length, 0)
	page.subject.value = 'AD Updated sheet'
	assert.equal(page.prepared.value, null)
	await page.queue()
	assert.equal(queued.length, 0)
	await page.preview()
	await page.queue()
	await page.queue()
	assert.equal(queued.length, 1)
	assert.equal(queued[0][0].subject, 'AD Updated sheet')
	assert.equal(queued[0][1], 'a'.repeat(64))
	assert.equal('body_text' in queued[0][0], false)
})

test('blocked and incomplete policies allow review only, never queue', async () => {
	for (const [queue_allowed, queue_block_reason] of [
		[false, 'test_scope'],
		[false, 'test_open'],
		[true, 'test_open'],
		[true, undefined],
		[undefined, undefined],
		[false, ''],
		['true', ''],
	]) {
		const { page, queued } = await mount({ queue_allowed, queue_block_reason })
		await page.preview()
		assert.ok(page.prepared.value?.result?.body_text)
		assert.ok(page.blockMessage.value)
		await page.queue()
		assert.equal(queued.length, 0)
	}
})

test('the final preview and enqueue must match the reviewed delivery addresses', async () => {
	for (const recipients of [
		['other@example.invalid'],
		['buyer@example.invalid', 'extra@example.invalid'],
	]) {
		const { page, queued } = await mount({ recipients })
		await page.preview()
		assert.equal(page.prepared.value, null)
		await page.queue()
		assert.equal(queued.length, 0)
	}
	const expected = ['buyer@example.invalid']
	const { page, queued } = await mount({}, expected)
	await page.preview()
	expected[0] = 'changed@example.invalid'
	await page.queue()
	assert.equal(queued.length, 0)
})

test('missing final text or a selection changed mid-preview cannot be confirmed', async () => {
	for (const changes of [{ body_text: '' }, { body_text: undefined }, { recipients: [''] }, {}]) {
		const { page, queued } = await mount(changes)
		const pending = page.preview()
		if (!Object.keys(changes).length) page.subject.value = 'Updated during preview'
		await pending
		assert.equal(page.prepared.value, null)
		await page.queue()
		assert.equal(queued.length, 0)
	}
})

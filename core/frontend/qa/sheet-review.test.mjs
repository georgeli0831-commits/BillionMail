import test from 'node:test'
import assert from 'node:assert/strict'
import { reactive } from 'vue'
import { componentAt } from './local-ai-fixtures.mjs'

const composer = () =>
	componentAt(
		'market/task/components/BulkComposer.vue',
		{},
		{
			'@/views/outreach/sourcing/BulkMailCampaign.vue': {},
			'@/views/outreach/sourcing/BulkMailPreview.vue': {},
			'./AmandaCompose.vue': {},
			'./BulkRecipientPicker.vue': {},
			'./SheetRecipients.vue': {},
		}
	)

const rows = Array.from({ length: 700 }, (_, i) => ({
	email: 'account' + i + '@example.invalid',
	delivery_address: 'Account' + i + '@example.invalid',
	status: i % 50 === 3 ? 'blocked' : 'eligible',
	reason: i % 50 === 3 ? 'suppressed' : 'opt_in_without_matching_send',
	company_ids: [],
}))
const addresses = items => items.map(r => r.delivery_address).join('\n')
const saved = (items, id) => ({
	batch_id: 0,
	id,
	recipient_count: items.length,
	status: 'pending_review',
	snapshot: { batch_id: 0, rows: items },
})

test('700 local rows can be reviewed in 14 explicit groups without sending', async () => {
	const page = await composer()
	for (let i = 0; i < 14; i++) {
		const group = rows.slice(i * 50, (i + 1) * 50)
		page.sheetChanged(addresses(group))
		assert.equal(page.readyReview.value, null)
		page.review.value = saved(group, i + 1)
		assert.equal(page.eligibleRecipients.value.length, 49)
		assert.ok(!page.eligibleRecipients.value.includes(group[3].delivery_address))
		page.nextGroup()
		assert.equal(page.sheetAddresses.value, '')
		assert.equal(page.review.value, null)
		assert.equal(page.reviewed.value.length, (i + 1) * 50)
		assert.equal(page.processed.value.length, 0)
	}
})

test('receipt and uncertainty block changes until resolved, only queued recipients are retired', async () => {
	const page = await composer()
	const group = rows.slice(0, 50)
	page.sheetChanged(addresses(group))
	page.review.value = saved(group, 99)
	page.campaignLocked.value = true
	page.nextGroup()
	assert.equal(page.review.value.id, 99)
	page.campaignLocked.value = false
	page.saveReceipt({ task_id: 91, recipient_count: 49 })
	assert.equal(page.queuedSheet.value, true)
	page.nextGroup()
	assert.equal(page.queuedSheet.value, false)
	assert.equal(page.processed.value.length, 49)
	assert.ok(!page.processed.value.includes(group[3].email))
	page.sheetChanged(addresses(group.slice(0, 1)))
	page.review.value = saved(group.slice(0, 1), 100)
	page.sheetChanged('')
	assert.equal(page.readyReview.value, null)
})

async function previewPage(props, api) {
	return componentAt('outreach/sourcing/BulkMailPreview.vue', props, {
		'naive-ui': {},
		'./BulkMailCampaign.vue': {},
		'./BulkMailConsent.vue': {},
		'@/api/modules/bulk-mail-preview': api,
		'./state': { writeIntent: () => ({ key: 'sample' }) },
	})
}

test('sheet matching rejects missing, extra or substituted recipients at either step', async () => {
	const group = rows.slice(0, 3)
	const props = reactive({
		fromSheet: true,
		manualRecipients: addresses(group),
		separateCampaign: true,
		batchId: 0,
		companyIds: [],
		companies: [],
		disabled: false,
	})
	for (const changed of [
		group.slice(0, 2),
		[...group, rows[3]],
		group.toReversed(),
		[{ ...group[0], delivery_address: 'other@example.invalid' }, ...group.slice(1)],
	]) {
		const page = await previewPage(props, {
			previewManualBulkMail: async () => ({ batch_id: 0, rows: changed }),
		})
		await page.preview()
		assert.equal(page.rows.value, null)
		const submit = await previewPage(props, {
			previewManualBulkMail: async () => ({ batch_id: 0, rows: group }),
			submitManualBulkMail: async () => saved(changed, 9),
		})
		await submit.preview()
		await submit.submitReview()
		assert.equal(submit.activeReview.value, null)
	}
})

test('direct history uses the current user list and clears an old approval on change', async () => {
	const records = [saved(rows.slice(0, 2), 1), saved(rows.slice(2, 4), 2)]
	const p = await previewPage(
		{ savedDirect: true, batchId: 0, companyIds: [], companies: [], disabled: false },
		{
			listMyDirectReviews: async () => ({ list: records }),
			getBulkMailReview: async id => records.find(x => x.id === id),
		}
	)
	await p.loadReviews()
	p.selectedReviewId.value = 1
	await p.openReview()
	assert.equal(p.activeReview.value?.id, 1)
	p.selectedReviewId.value = 2
	assert.equal(p.activeReview.value, null)
	assert.equal(p.canPreview.value, false)
})

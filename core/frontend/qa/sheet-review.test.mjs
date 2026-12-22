import test from 'node:test'
import assert from 'node:assert/strict'
import { nextTick, reactive, watch } from 'vue'
import { createHash } from 'node:crypto'
import * as sendHistory from '../src/views/market/task/send-history.ts'
import { componentAt } from './local-ai-fixtures.mjs'
import * as groups from '../src/views/mail-groups/groups.ts'
import * as sheet from '../src/views/market/task/sheet-recipients.ts'
import * as amandaSheet from '../src/views/market/task/amanda-sheet.ts'
import * as amanda from '../src/views/market/task/amanda.ts'

const composer = (props = {}) =>
	componentAt('market/task/components/BulkComposer.vue', props, {
		'../amanda-sheet': amandaSheet,
		'../sheet-recipients': sheet,
		'@/views/mail-groups/GroupManager.vue': {},
		'@/views/mail-groups/QuickGroups.vue': {},
		'@/views/mail-groups/groups': groups,
		'@/views/outreach/sourcing/BulkMailCampaign.vue': {},
		'@/views/outreach/sourcing/BulkMailPreview.vue': {},
		'./AmandaCompose.vue': {},
		'./BulkRecipientPicker.vue': {},
		'./SheetRecipients.vue': {},
		'./AddressHistory.vue': {},
	})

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

test('Amanda quick groups respect inactive tabs and refresh the shortcuts without changing the selected sheet', async () => {
	const props = reactive({ amanda: true, inactive: false })
	const page = await composer(props)
	let refreshes = 0
	page.quickGroups.value = {
		refresh() {
			refreshes++
		},
	}
	page.sheetChanged(addresses(rows))
	page.review.value = saved(rows, 1)
	page.groupsChanged(0)
	assert.equal(refreshes, 1)
	assert.equal(page.reviewInput.value, addresses(rows))
	assert.equal(page.readyReview.value.id, 1)
	for (const flag of [
		page.sheetBusy,
		page.previewBusy,
		page.campaignBusy,
		page.campaignLocked,
		page.queuedSheet,
	]) {
		flag.value = true
		assert.equal(page.groupsDisabled.value, true)
		page.pickGroup(['customer@example.invalid'], 13)
		assert.equal(page.source.value, 'sheet')
		flag.value = false
	}
	props.inactive = true
	assert.equal(page.groupsDisabled.value, true)
	page.pickGroup(['customer@example.invalid'], 13)
	assert.equal(page.source.value, 'sheet')
	props.inactive = false
	assert.equal(page.groupsDisabled.value, false)
})

test('group picks are local, use the checked sheet pipeline and invalidate earlier reviews on changes', async () => {
	const page = await composer({ amanda: true })
	const chosen = rows.map(r => r.delivery_address)
	const calls = []
	page.sheetPicker.value = {
		addGroup(selected, id) {
			calls.push(id)
			page.sheetChanged(selected.join('\n'))
		},
		dropGroup(id) {
			if (id === 11) page.sheetChanged('')
		},
	}
	page.review.value = saved(rows, 1)
	page.pickGroup(chosen, 11)
	assert.equal(page.source.value, 'sheet')
	assert.equal(page.reviewInput.value, addresses(rows))
	assert.equal(page.readyReview.value, null)
	page.review.value = saved(rows, 2)
	page.campaignBusy.value = true
	page.pickGroup([chosen[1]], 11)
	page.campaignBusy.value = false
	page.pickGroup(['invalid'], 11)
	page.pickGroup([chosen[0], chosen[0].toLowerCase()], 11)
	assert.deepEqual(calls, [11])
	assert.equal(page.review.value.id, 2)
	assert.equal(page.selectedContacts.value.length, 700)
	page.groupsChanged(22)
	page.groupsChanged(0)
	assert.equal(page.review.value.id, 2)
	page.groupsChanged(11)
	assert.equal(page.reviewInput.value, '')
	assert.equal(page.readyReview.value, null)
	page.source.value = 'saved'
	page.pickGroup(chosen, 11)
	assert.deepEqual(calls, [11])
	const resend = await composer()
	resend.pickGroup(chosen, 11)
	assert.equal(resend.source.value, 'sheet')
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
		'@/views/market/task/amanda-sheet': amandaSheet,
		'@/views/market/task/sheet-recipients': sheet,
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

const reviewRows = rows.map(row => ({
	...row,
	status: 'review',
	reason: 'missing_email_opt_in',
}))
const amandaProps = (items = reviewRows) =>
	reactive({
		amanda: true,
		fromSheet: true,
		separateCampaign: true,
		batchId: 0,
		companyIds: [],
		companies: [],
		disabled: false,
		manualRecipients: addresses(items),
	})
const reviewedGroup = (items, id, created_by = 12) => ({
	...saved(items, id),
	created_at: 1_780_000_000,
	created_by,
})

test('Amanda supports an exact local count above 50, but other routes retain their limit', async () => {
	for (const isAmanda of [true, false]) {
		const props = reactive({ disabled: false, amanda: isAmanda })
		const changes = []
		const calls = []
		const checked = Promise.withResolvers()
		const user = reactive({ isLogin: true, login: { token: 'synthetic' } })
		const page = await componentAt(
			'market/task/components/SheetRecipients.vue',
			props,
			{
				'../sheet-recipients': sheet,
				'../amanda': amanda,
				'./ManualEntry.vue': {},
				'./AmandaDomainCheck.vue': {},
				'./CompanyHistory.vue': {},
				'@/store': { useUserStore: () => user },
				'../send-history': {
					sentLabel: sendHistory.sentLabel,
					async matchHistory(...args) {
						try {
							return await sendHistory.matchHistory(...args)
						} finally {
							checked.resolve()
						}
					},
				},
				'@/views/overview/mail-health': {
					async requestHealth(action, payload) {
						calls.push([action, JSON.parse(JSON.stringify(payload))])
						const salt = 'a'.repeat(32)
						const key = n =>
							createHash('sha256')
								.update(salt + ':' + reviewRows[n].email)
								.digest('hex')
						return {
							salt,
							rows: [
								{ key: key(0), sent_at: 1700000000, pending: false, hard_bounce: true },
								{ key: key(1), sent_at: 0, pending: true },
							],
						}
					},
				},
				'@/views/outreach/sourcing/parser-client': {},
			},
			{ AbortController, window: { setTimeout, clearTimeout } },
			{
				expose() {},
				emit(name, payload) {
					if (name === 'change') changes.push(payload)
				},
			}
		)
		const input = reviewRows.map(row => [row.delivery_address])
		page.columns.value = { email: 0, company: null, header: true }
		page.sheet.value = {
			columns: ['email'],
			rows: [input[0], ['invalid'], ...input],
			formulaCells: [],
		}
		await nextTick()
		assert.deepEqual(calls, isAmanda ? [['amanda_send_index', {}]] : [])
		if (isAmanda) {
			await checked.promise
			await new Promise(resolve => setImmediate(resolve))
			assert.equal(page.historyState.value, 'ready')
			assert.equal(page.sentCount.value, 1)
			assert.equal(page.pendingCount.value, 1)
			assert.equal(page.unmatched.value.length, 698)
			assert.equal(page.companies.value, undefined)
		}
		for (const invalid of ['701', '1001', '0', '-1', '1.5']) {
			page.pickCount.value = invalid
			page.selectCount()
			assert.equal(page.selected.value.size, 0)
		}
		page.pickCount.value = '126'
		page.selectCount()
		assert.equal(page.selected.value.size, isAmanda ? 126 : 0)
		if (isAmanda) {
			assert.equal(changes.at(-1), addresses(reviewRows.slice(0, 126)))
			page.search.value = 'Account125@'
			assert.equal(page.hiddenCount.value, 125)
			page.search.value = ''
			assert.equal(page.bouncedSelection.value.length, 1)
			assert.match(page.historyLabel(page.bouncedSelection.value[0].toLowerCase()), /永久退信/)
			page.excludeSelected(page.bouncedSelection.value)
			assert.equal(page.bouncedSelection.value.length, 0)
			assert.equal(changes.at(-1), addresses(reviewRows.slice(1, 126)))
		}
		page.clearSelection()
		page.selectFirst()
		assert.equal(changes.at(-1), addresses(reviewRows.slice(0, isAmanda ? 700 : 50)))
		page.clearSelection()
		page.search.value = 'Account10'
		page.selectFirst()
		assert.equal(
			changes.at(-1),
			addresses(reviewRows.filter(r => r.delivery_address.includes('Account10')))
		)
		user.isLogin = false
		assert.equal(page.sheet.value, undefined)
		assert.equal(page.selected.value.size, 0)
	}
})

test('Amanda saves all 700 under one owner review, never edits opt-in, filters excluded rows', async () => {
	const items = [...reviewRows]
	items[32] = rows[32]
	items[50] = { ...items[50], reason: 'pending_or_unknown_send' }
	items[99] = { ...items[99], status: 'blocked', reason: 'email_opt_in_revoked' }
	items[200] = { ...items[200], status: 'already_sent', reason: 'positive_send_evidence' }
	items[302] = { ...items[302], status: 'eligible', reason: 'unexpected' }
	items[699] = { ...items[699], status: 'blocked', reason: 'suppressed' }
	const groups = []
	const keys = new Set()
	const page = await previewPage(amandaProps(items), {
		submitManualBulkMail: async (selection, key) => {
			assert.match(key, /^[a-f0-9-]{36}$/)
			keys.add(key)
			const group = items.slice(groups.length * 50, groups.length * 50 + 50)
			assert.equal(selection, addresses(group))
			groups.push(selection)
			return reviewedGroup(group, groups.length)
		},
	})
	await Promise.all([page.preview(), page.preview()])
	assert.equal(page.error.value, '')
	assert.equal(groups.length, 14)
	assert.equal(keys.size, 14)
	assert.equal(
		page.visibleColumns.value.some(c => c.key === 'permission'),
		false
	)
	assert.equal(page.activeReview.value.recipient_count, 700)
	assert.equal(page.activeReview.value.id, 1)
	assert.deepEqual(
		[...page.activeReview.value.review_ids],
		Array.from({ length: 14 }, (_, i) => i + 1)
	)
	assert.equal(addresses(page.activeReview.value.snapshot.rows), addresses(items))
	assert.equal(page.eligibleRecipients.value.length, 695)
	assert.equal(page.reviewSelection.value, null)
	assert.equal(page.canPreview.value, false)
	const parent = await composer({ amanda: true })
	parent.review.value = page.activeReview.value
	assert.deepEqual(
		[...parent.eligibleRecipients.value],
		items.filter((_, i) => ![50, 99, 200, 302, 699].includes(i)).map(r => r.delivery_address)
	)
	assert.equal(parent.readyReview.value.id, 1)
	assert.equal(parent.readyReview.value.snapshot.rows[1].status, 'review')
	const nonAmanda = await composer()
	nonAmanda.review.value = saved(reviewRows.slice(0, 50), 1)
	assert.equal(nonAmanda.eligibleRecipients.value.length, 0)
	assert.equal(nonAmanda.readyReview.value, null)
})

test('partial sheet failure does not publish a partial review and retry reuses each unique key', async () => {
	const group = reviewRows.slice(0, 51)
	const attempts = []
	const p = await previewPage(amandaProps(group), {
		submitManualBulkMail: async (selection, key) => {
			attempts.push(key)
			if (attempts.length === 2) throw new Error('lost')
			return selection.includes('\n')
				? reviewedGroup(group.slice(0, 50), 15)
				: reviewedGroup(group.slice(50), 17)
		},
	})
	await p.preview()
	assert.equal(p.checkedCount.value, 50)
	assert.equal(p.activeReview.value, null)
	assert.equal(p.rows.value, null)
	assert.match(p.error.value, /50/)
	await p.preview()
	assert.deepEqual(attempts.slice(0, 2), attempts.slice(2))
	assert.notEqual(attempts[0], attempts[1])
	assert.equal(p.activeReview.value.recipient_count, 51)
})

test('Amanda never combines stale, mixed-owner, duplicated or mismatched review snapshots', async () => {
	const selected = reviewRows.slice(0, 52)
	const a = reviewedGroup(selected.slice(0, 50), 1)
	const b = reviewedGroup(selected.slice(50), 2)
	const pending = amandaSheet.newSheetIntent(addresses(selected))
	for (const wrong of [
		{ ...b, created_by: 13 },
		{ ...b, id: a.id },
		{ ...b, campaign: { task_id: 66 } },
		{ ...b, batch_id: 5 },
		{ ...b, recipient_count: 3 },
		{ ...b, review_ids: [2] },
		reviewedGroup(selected.slice(49, 51), 2),
		reviewedGroup(selected.slice(50).toReversed(), 2),
		reviewedGroup([selected[50], { ...selected[51], delivery_address: selected[51].email }], 2),
	]) {
		await assert.rejects(
			amandaSheet.saveAmandaSheet(
				pending,
				async (_, key) => (key === pending.keys[0] ? a : wrong),
				() => true,
				() => {}
			)
		)
	}
	assert.throws(() =>
		amandaSheet.newSheetIntent(
			addresses([...selected, { ...selected[0], delivery_address: selected[0].email }])
		)
	)
	assert.throws(() =>
		amandaSheet.newSheetIntent(
			Array.from({ length: 1001 }, (_, i) => i + '@example.invalid').join('\n')
		)
	)
	const props = amandaProps(selected)
	let calls = 0
	const page = await previewPage(props, {
		submitManualBulkMail: async () => {
			calls++
			props.manualRecipients = addresses(selected.slice(1))
			return a
		},
	})
	await page.preview()
	assert.equal(calls, 1)
	assert.equal(page.rows.value, null)
	assert.equal(page.activeReview.value, null)
	assert.equal(page.busy.value, false)
})

test('Amanda rejects contradictory eligibility, and preserves the single-review API for short lists', async () => {
	for (const diff of [
		{ last_sent_at: 17 },
		{ history_source: 'outreach' },
		{ delivery_address: 'another@example.invalid' },
		{ company_ids: [77] },
		{ status: 'eligible' },
		{ reason: 'opt_in_without_matching_send' },
	])
		assert.equal(amandaSheet.canReviewAmanda({ ...reviewRows[0], ...diff }), false)
	for (const length of [1, 50, 51, 1000]) {
		const items = Array.from({ length }, (_, i) => ({
			...reviewRows[0],
			email: `row${i}@example.invalid`,
			delivery_address: `Row${i}@example.invalid`,
		}))
		let count = 0
		const page = await previewPage(amandaProps(items), {
			submitManualBulkMail: async selection => {
				const group = items.slice(count * 50, (count + 1) * 50)
				assert.equal(selection, addresses(group))
				return reviewedGroup(group, ++count)
			},
		})
		await page.preview()
		assert.equal(page.eligibleRecipients.value.length, length)
		assert.equal(
			page.activeReview.value.review_ids?.length,
			length > 50 ? Math.ceil(length / 50) : undefined
		)
	}
})

test('single and batch entry share valid rows, discard duplicate spellings and reject malformed pastes atomically', async () => {
	const props = reactive({ disabled: false, mode: 'single', rows: [] })
	const form = await componentAt(
		'market/task/components/ManualEntry.vue',
		props,
		{ '../sheet-recipients': sheet },
		{},
		{
			expose() {},
			emit(name, value) {
				assert.equal(name, 'append')
				props.rows.push(...JSON.parse(JSON.stringify(value)))
			},
		}
	)
	form.address.value = 'Buyer@EXAMPLE.invalid'
	form.contact.value = 'First'
	form.company.value = 'Company'
	assert.equal(form.add(), true)
	assert.equal(form.pending.value, false)
	props.mode = 'batch'
	form.batch.value =
		'buyer@example.invalid, b@example.invalid；c@example.invalid\nd@example.invalid\tOther\tExample, Inc.'
	assert.equal(form.add(), true)
	assert.match(form.notice.value, /跳过 1 个重复邮箱/)
	assert.deepEqual(props.rows, [
		['Buyer@example.invalid', 'First', 'Company'],
		['b@example.invalid', '', ''],
		['c@example.invalid', '', ''],
		['d@example.invalid', 'Other', 'Example, Inc.'],
	])
	for (const paste of [
		'bad@example.invalid, not-valid',
		'foo@example.invalid\t=untrusted',
		'foo@example.invalid\tAlice\tA\tExtra',
		'foo@example.invalid\thidden\u202ename',
	]) {
		form.batch.value = paste
		assert.equal(form.add(), false)
		assert.equal(props.rows.length, 4)
		assert.equal(form.batch.value, paste)
	}
	form.batch.value = Array.from({ length: 996 }, (_, i) => 'x' + i + '@example.invalid').join('\n')
	assert.equal(form.add(), true)
	assert.equal(props.rows.length, 1000)
	form.batch.value = 'overflow@example.invalid'
	assert.equal(form.add(), false)
	assert.equal(props.rows.length, 1000)
	props.disabled = true
	form.clearList()
	assert.equal(props.rows.length, 1000)
})

test('Amanda contact hints are restricted to eligible selected rows and never follow another source', async () => {
	const page = await composer({ amanda: true })
	const group = rows.slice(0, 4)
	const key = group[0].email
	const manual = { contact: 'Manual', company: 'Manual Company' }
	const fromSheet = { contact: 'Sheet', company: 'Sheet Company' }
	page.sheetPicker.value = { contacts: { [key]: fromSheet, [group[3].email]: fromSheet } }
	page.sheetChanged(addresses(group))
	assert.equal(Object.keys(page.contacts.value).length, 0)
	page.review.value = saved(group, 1)
	assert.deepEqual(Object.keys(page.contacts.value), [key])
	assert.equal(page.contacts.value[key].contact, 'Sheet')
	page.sheetChanged('')
	assert.equal(page.readyReview.value, null)
	page.sheetPicker.value = { contacts: { [key]: manual } }
	page.sheetChanged(addresses(group.slice(0, 1)))
	page.review.value = saved(group.slice(0, 1), 2)
	assert.equal(page.contacts.value[key].contact, 'Manual')
	assert.equal(page.reviewInput.value, group[0].delivery_address)
	page.source.value = 'saved'
	assert.equal(page.readyReview.value, null)
	page.review.value = saved(group.slice(0, 1), 3)
	assert.equal(Object.keys(page.contacts.value).length, 0)
})

test('manual picker additions preserve exclusions and never put names into the address submission', async () => {
	const user = reactive({ isLogin: true, login: { token: 'fixture' } })
	const changes = []
	const page = await componentAt(
		'market/task/components/SheetRecipients.vue',
		reactive({ amanda: true, disabled: false }),
		{
			'./ManualEntry.vue': {},
			'./AmandaDomainCheck.vue': {},
			'./CompanyHistory.vue': {},
			'../sheet-recipients': sheet,
			'../amanda': amanda,
			'@/store': { useUserStore: () => user },
			'../send-history': sendHistory,
			'@/views/overview/mail-health': {
				async requestHealth(action, inputs) {
					assert.equal(action, 'amanda_send_index')
					assert.deepEqual(Object.keys(inputs), [])
					return { salt: 'f'.repeat(32), rows: [] }
				},
			},
			'@/views/outreach/sourcing/parser-client': {},
		},
		{ AbortController, window: { setTimeout, clearTimeout } },
		{
			expose() {},
			emit(name, value) {
				if (name === 'change') changes.push(value)
			},
		}
	)
	page.appendManual([
		['A@example.invalid', 'Alice', 'Example 1'],
		['b@example.invalid', 'Bob', 'Example 2'],
	])
	await nextTick()
	page.toggle(page.report.value.rows[0], false)
	page.appendManual([['c@example.invalid', 'Carol', 'Example 3']])
	assert.equal(changes.at(-1), 'b@example.invalid\nc@example.invalid')
	assert.equal(page.contacts.value['a@example.invalid'], undefined)
	assert.equal(page.contacts.value['b@example.invalid'].company, 'Example 2')
	page.removeManual(page.report.value.rows[1])
	assert.equal(changes.at(-1), 'c@example.invalid')
	assert.deepEqual(Object.keys(page.contacts.value), ['c@example.invalid'])
	page.addGroup(['A@example.invalid', 'd@example.invalid'], 12)
	assert.equal(changes.at(-1), 'c@example.invalid\nd@example.invalid')
	page.sheet.value = {
		sheet: 'Data',
		columns: ['Email', 'Name'],
		rows: [
			['A@example.invalid', 'Another'],
			['e@example.invalid', 'Ellie'],
		],
	}
	page.columns.value = { header: true, email: 0, contact: 1, company: null }
	assert.equal(page.allValid.value.length, 4)
	assert.equal(page.report.value.counts.duplicate, 1)
	page.toggle(
		page.report.value.rows.find(r => r.contact === 'Ellie'),
		true
	)
	page.addGroup(['A@example.invalid', 'E@example.invalid', 'f@example.invalid'], 45)
	assert.equal(page.contacts.value['e@example.invalid'].contact, 'Ellie')
	assert.equal(page.contacts.value['a@example.invalid'], undefined)
	assert.equal(page.selected.value.size, 4)
	page.addGroup(
		Array.from({ length: 1000 }, (_, i) => i + '@example.invalid'),
		67
	)
	assert.equal(page.selected.value.size, 4)
	assert.match(page.groupNotice.value, /1000/)
	page.dropGroup(12)
	assert.equal(changes.at(-1), 'e@example.invalid\nc@example.invalid\nf@example.invalid')
	page.removeFile()
	assert.equal(changes.at(-1), 'c@example.invalid\nf@example.invalid')
	page.dropGroup(0)
	assert.equal(changes.at(-1), 'f@example.invalid')
	user.isLogin = false
	assert.equal(changes.at(-1), '')
	assert.equal(Object.keys(page.contacts.value).length, 0)
})

test('hashed company hints group only explicit matches and do not change send history', async () => {
	const salt = 'c'.repeat(32)
	const key = email =>
		createHash('sha256')
			.update(salt + ':' + email)
			.digest('hex')
	const addresses = [
		'one@gmail.com',
		'another@gmail.com',
		'other@gmail.com',
		'shared@gmail.com',
		'missing@gmail.com',
	]
	const group = {
		company_id: 11,
		inquiry_group: true,
		quoted_group: true,
		owner_group: 4,
		owner_version: 3,
		sent_at: 100,
		received_at: 200,
	}
	const index = {
		salt,
		rows: [{ key: key(addresses[0]), sent_at: 100, pending: false }],
		companies: [
			{ key: key(addresses[0]), ...group },
			{ key: key(addresses[1]), ...group },
			{ key: key(addresses[2]), company_id: 12 },
			{ key: key(addresses[3]), company_id: 0 },
			{ key: key('outside@gmail.com'), company_id: 15 },
		],
	}
	const controller = new AbortController()
	const result = await sendHistory.matchHistory(index, addresses, controller.signal)
	assert.deepEqual([...result.sent.keys()], [addresses[0]])
	assert.equal(result.companies.size, 4)
	assert.equal(result.companies.has('outside@gmail.com'), false)
	const props = reactive({
		selected: new Set(addresses),
		companies: result.companies,
		groups: [{ id: 4, name: '负责人 · Demo', version: 3 }],
	})
	const ui = await componentAt('market/task/components/CompanyHistory.vue', props, {
		'@/views/outreach/sourcing/CompanyDetail.vue': {},
	})
	assert.equal(ui.linked.value.length, 2)
	assert.equal(ui.linked.value[0].emails.join(','), addresses.slice(0, 2).join(','))
	assert.equal(ui.ambiguous.value.join(','), addresses[3])
	assert.equal(ui.unknown.value, 1)
	assert.equal(ui.owner(group), 'Demo')
	assert.equal(ui.labels(group), '官网询盘、已报价')
	assert.match(ui.latest(group), /收到来信/)
	assert.match(ui.latest({}), /未查到/)
	props.groups[0].version++
	assert.match(ui.owner(group), /待核实/)
	assert.match(ui.owner({ owner_conflict: true }), /多个分组/)
	props.selected.delete(addresses[0])
	props.selected.delete(addresses[1])
	assert.equal(ui.linked.value.length, 1)
	assert.equal(ui.linked.value[0].info.company_id, 12)
	for (const companies of [
		null,
		[...index.companies, index.companies[0]],
		[{ key: key(addresses[0]), company_id: -1 }],
		[{ key: key(addresses[0]), company_id: 3, owner_group: 1 }],
	]) {
		const malformed = await sendHistory.matchHistory(
			{ ...index, companies },
			addresses,
			controller.signal
		)
		assert.equal(malformed.companies, undefined)
		assert.equal(malformed.sent.size, 1)
	}
	controller.abort()
	await assert.rejects(sendHistory.matchHistory(index, addresses, controller.signal))
})

test('saved reviews and group changes fetch only an empty owner snapshot, and drop stale results', async () => {
	const user = reactive({ isLogin: true, login: { token: 'fixture' } })
	const props = reactive({ addresses: ['A@example.invalid'] })
	const pending = []
	const page = await componentAt(
		'market/task/components/AddressHistory.vue',
		props,
		{
			'../sheet-recipients': sheet,
			'../send-history': sendHistory,
			'./CompanyHistory.vue': {},
			'@/store': { useUserStore: () => user },
			'@/views/overview/mail-health': {
				requestHealth(action, input, token, signal) {
					assert.equal(action, 'amanda_send_index')
					assert.equal(token, 'fixture')
					assert.deepEqual(Object.keys(input), [])
					const response = Promise.withResolvers()
					pending.push({ ...response, signal })
					return response.promise
				},
			},
		},
		{ AbortController, window: { setTimeout, clearTimeout } }
	)
	assert.equal(pending.length, 1)
	props.addresses = ['b@example.invalid']
	await nextTick()
	assert.equal(pending.length, 2)
	assert.equal(pending[0].signal.aborted, true)
	const salt = 'd'.repeat(32)
	const snapshot = email => ({
		salt,
		rows: [],
		companies: [
			{
				key: createHash('sha256')
					.update(salt + ':' + email)
					.digest('hex'),
				company_id: 2,
			},
		],
	})
	pending[0].resolve(snapshot('a@example.invalid'))
	pending[1].resolve(snapshot('b@example.invalid'))
	await pending[1].promise
	if (page.checking.value)
		await new Promise(resolve => watch(page.checking, resolve, { once: true }))
	assert.deepEqual([...page.companies.value.keys()], ['b@example.invalid'])
	user.isLogin = false
	assert.equal(page.companies.value, undefined)
	assert.equal(page.message.value, '')
})

test('previous send evidence remains visible and selectable only in Amanda for every supported source', async () => {
	const sent = ['outreach','campaign_https','campaign_smtp','api_mail'].map((history_source,i)=>({
		...reviewRows[i],status:'already_sent',reason:'positive_send_evidence',last_sent_at:1720000000,history_source,
	}))
	const pending = {...sent[0],...reviewRows[4],reason:'pending_or_unknown_send'}
	const suppressed = {...sent[0],...reviewRows[5],status:'blocked',reason:'suppressed'}
	const items = [...sent,pending,suppressed]
	const savedReview = reviewedGroup(items,23)
	const page = await previewPage(amandaProps(items),{submitManualBulkMail: async()=>savedReview})
	await page.preview()
	assert.deepEqual([...page.eligibleRecipients.value],sent.map(s=>s.delivery_address))
	page.filter.value = 'already_sent'
	assert.equal(page.visibleRows.value.length,4)
	assert.match(page.visibleColumns.value.find(c=>c.key==='status').render(sent[0]),/已发过.*可再次/)
	assert.equal(savedReview.snapshot.rows[0].status,'already_sent')
	const parent = await composer({amanda:true})
	parent.review.value = savedReview
	assert.deepEqual([...parent.eligibleRecipients.value],sent.map(s=>s.delivery_address))
	const resend = await composer()
	resend.review.value = savedReview
	assert.equal(resend.eligibleRecipients.value.length,0)
	for(const bad of [{history_source:'unverified'},{last_sent_at:0},{last_sent_at:1.2},{last_sent_at:Infinity},{reason:'pending_or_unknown_send'},{company_ids:[6]}])
		assert.equal(amandaSheet.canReviewAmanda({...sent[0],...bad}),false)
	assert.match(sendHistory.sentLabel(1720000000),/已发过.*2024.*17:46/)
})

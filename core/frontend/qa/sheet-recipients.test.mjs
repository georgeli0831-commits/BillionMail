import assert from 'node:assert/strict'
import test from 'node:test'
import fs from 'node:fs/promises'
import XLSX from 'xlsx/dist/xlsx.full.min.js'
import { parseSheet, workbookNames, LIMITS } from '../src/views/outreach/sourcing/parser-core.ts'
import {
	RECIPIENT_LIMIT,
	PAGE_SIZE,
	canSelect,
	defaultFilter,
	filterRecipients,
	inspectRecipients,
	processedKeys,
	recipientAddress,
	selectedAddresses,
	suggestColumns,
} from '../src/views/market/task/sheet-recipients.ts'

const csv = text => new TextEncoder().encode(text).buffer
const read = text => parseSheet(csv(text), 'test.csv', 0, 'recipients')
function bookBytes(rows, type, edit) {
	const book = XLSX.utils.book_new()
	const sheet = XLSX.utils.aoa_to_sheet(rows)
	edit?.(sheet)
	XLSX.utils.book_append_sheet(
		book,
		XLSX.utils.aoa_to_sheet([['Skip'], ['first@example.invalid']]),
		'Ignore'
	)
	XLSX.utils.book_append_sheet(book, sheet, 'Customers')
	const bytes = XLSX.write(book, { type: 'buffer', bookType: type })
	return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength)
}
const data = Array.from({ length: 700 }, (_, i) => [
	'Company ' + (i + 1),
	'Lead' + (i + 1) + '@EXAMPLE.invalid',
	'LocalOnly-' + i,
])
const columns = ['公司名称', 'E-mail', '来源']
const text = [columns, ...data].map(row => row.join(',')).join('\n')
const report = (sheet, processed = [], reviewed = []) =>
	inspectRecipients(sheet, suggestColumns(sheet), processedKeys(processed), processedKeys(reviewed))

test('700-row CSV, XLS and XLSX, correct sheet, company and address column, 14 disjoint batches', () => {
	for (const [type, filename] of [
		['csv', 'test.CSV'],
		['biff8', 'test.xls'],
		['xlsx', 'test.xlsx'],
	]) {
		const bytes = type === 'csv' ? csv(text) : bookBytes([columns, ...data], type)
		const names = workbookNames(bytes, filename)
		if (type !== 'csv') assert.deepEqual(names, ['Ignore', 'Customers'])
		const sheet = parseSheet(bytes, filename, names.length - 1, 'recipients')
		assert.deepEqual(suggestColumns(sheet), { header: true, email: 1, company: 0, contact: null })
		const reviewed = []
		for (let batch = 0; batch < 14; batch++) {
			const result = report(sheet, [], reviewed)
			assert.equal(result.rows.length, 700)
			assert.equal(result.counts.reviewed, 50 * batch)
			assert.equal(result.counts.available, 700 - 50 * batch)
			const filtered = filterRecipients(
				result.rows,
				defaultFilter(processedKeys(reviewed)),
				'',
				new Set()
			)
			const next = selectedAddresses(filtered)
			assert.equal(next.length, 50)
			assert.equal(next[0], `Lead${50 * batch + 1}@example.invalid`)
			assert.doesNotMatch(next.join('\n'), /Company|LocalOnly|first@example/)
			reviewed.push(...next)
		}
		assert.equal(processedKeys(reviewed).size, 700)
		const final = report(sheet, reviewed)
		assert.equal(final.counts.processed, 700)
		assert.deepEqual(selectedAddresses(final.rows), [])
	}
})

test('email normalization mirrors the manual transport and preserves first local-part spelling', () => {
	assert.equal(recipientAddress(' Lead+News@Example.invalid '), 'Lead+News@example.invalid')
	assert.equal(recipientAddress('Sales@例子.测试'), 'Sales@xn--fsqu00a.xn--0zwm56d')
	assert.equal(recipientAddress("O'Connor@BÜCHER.Example"), "O'Connor@xn--bcher-kva.example")
	const sheet = read(
		'Email\nLead+News@EXAMPLE.invalid\nlead+news@example.invalid\nSales@例子.测试\nsales@xn--fsqu00a.xn--0zwm56d'
	)
	const result = report(sheet)
	assert.equal(result.counts.duplicate, 2)
	assert.deepEqual(selectedAddresses(result.rows), [
		'Lead+News@example.invalid',
		'Sales@xn--fsqu00a.xn--0zwm56d',
	])
})

test('one cell cannot introduce a command, list, new recipient, URL or display name', () => {
	for (const raw of [
		'User <name@example.org>',
		'a@example.org,b@example.org',
		'a@example.org;b@example.org',
		'a@example.org；b@example.org',
		'a@example.org、b@example.org',
		'a@example.org，b@example.org',
		'a@example.org\nBcc: other@example.org',
		'foo@example.org\r',
		'\ta@example.org',
		'=a@example.org',
		'-a@example.org',
		' @a@example.org',
		'+a@example.org',
		"'=a@example.org",
		'=HYPERLINK("mailto:a@example.org")',
		'<script>@example.org',
		'user..name@example.org',
		'.name@example.org',
		'name.@example.org',
		'客户@example.org',
		'n@-bad.org',
		'n@bad-.org',
		'n@a..org',
		'n@example.org.',
		'n@%61.com',
		'n@bad.org:443',
		'n@bad.org/path',
		'n@bad.org?mail',
		'n@x\u202e.example',
		'x\u200b@y.example',
		'n@bad_1.example',
		'n@' + 'x'.repeat(64) + '.org',
		'x'.repeat(317) + '@x.org',
	])
		assert.equal(recipientAddress(raw), '', raw)
	const rows = read(
		'邮箱,公司名\n"a@example.invalid,b@example.invalid",A\n"x@example.org\ny@example.org",B\nuser@example.org,C'
	)
	assert.equal(report(rows).counts.invalid, 2)
	assert.deepEqual(selectedAddresses(report(rows).rows), ['user@example.org'])
})

test('physical blanks, missing email, duplicates and ignored formula text have disjoint counts', () => {
	const sheet = read(
		'公司,邮箱\nA,a@example.org\nB,A@EXAMPLE.org\n,\nOnly a company,\nC,=ignored@example.org\nD,b@example.org'
	)
	const result = report(sheet)
	assert.deepEqual(result.counts, {
		available: 2,
		processed: 0,
		reviewed: 0,
		duplicate: 1,
		invalid: 2,
		empty: 1,
	})
	assert.equal(result.rows[2].line, 4)
	assert.equal(result.rows[4].reason, '公式或特殊前缀')
	assert.equal(result.rows[4].address, '')
	assert.equal(result.rows[5].line, 7)
	assert.deepEqual(selectedAddresses(result.rows), ['a@example.org', 'b@example.org'])
})

test('cached values from Excel formulas never become recipients or leak into other selected fields', () => {
	const bytes = bookBytes(
		[
			['Company', 'Email'],
			['A', 'bad'],
			['B', 'good@example.org'],
		],
		'xlsx',
		sheet => {
			sheet.B2 = { t: 's', f: 'CONCATENATE("cached","@example.org")', v: 'cached@example.org' }
			sheet.A3 = { t: 's', f: 'PRIVATE_FUNCTION()', v: 'private cached name' }
		}
	)
	const legacy = parseSheet(bytes, 'data.xlsx', 1)
	assert.equal(legacy.rows[0][1], 'cached@example.org')
	assert.equal('formulaCells' in legacy, false)
	const safe = parseSheet(bytes, 'data.xlsx', 1, 'recipients')
	assert.deepEqual(safe.formulaCells, [
		[1, 1],
		[2, 0],
	])
	assert.doesNotMatch(JSON.stringify(safe), /cached|CONCATENATE|PRIVATE_FUNCTION/)
	assert.equal(report(safe).counts.invalid, 1)
	assert.deepEqual(selectedAddresses(report(safe).rows), ['good@example.org'])
})

test('headerless lists include first address, ambiguous headers demand a column choice', () => {
	const one = read('First@EXAMPLE.org')
	assert.deepEqual(suggestColumns(one), { header: false, email: 0, company: null, contact: null })
	assert.deepEqual(selectedAddresses(report(one).rows), ['First@example.org'])
	assert.throws(() => parseSheet(csv('First@EXAMPLE.org'), 'single.csv', 0))
	const sheet = read('email,email,company name\na@example.org,b@example.org,Only Here')
	assert.equal(suggestColumns(sheet).email, null)
	assert.match(report(sheet).message, /邮箱/)
	const result = inspectRecipients(sheet, { header: true, email: 1, company: 2 }, new Set())
	assert.equal(result.rows[0].company, 'Only Here')
	assert.deepEqual(selectedAddresses(result.rows), ['b@example.org'])
})

test('search and pagination keep the original selection order, cap at 50 and never select hidden duplicates', () => {
	const { rows } = report(read(text))
	const selected = processedKeys([
		rows[PAGE_SIZE * 2].address,
		rows[0].address,
		rows[PAGE_SIZE].address,
	])
	assert.deepEqual(selectedAddresses(rows, selected), [
		rows[0].address,
		rows[PAGE_SIZE].address,
		rows[2 * PAGE_SIZE].address,
	])
	assert.equal(filterRecipients(rows, 'selected', '', selected).length, 3)
	assert.equal(filterRecipients(rows, 'selected', 'COMPANY 21', selected).length, 1)
	const filtered = filterRecipients(rows, 'available', 'lead6', selected)
	assert.equal(selectedAddresses(filtered).length, RECIPIENT_LIMIT)
	assert.ok(selectedAddresses(filtered).every(address => address.startsWith('Lead6')))
	assert.equal(selectedAddresses(rows, new Set(rows.map(row => row.key))).length, 50)
	assert.deepEqual(selectedAddresses(rows, new Set()), [])
	assert.deepEqual(selectedAddresses([{ ...rows[0], address: 'a@example.org\nb@example.org' }]), [])
})

test('queued takes priority over review; reviewed rows are available again only when explicitly included', () => {
	const sheet = read(text)
	const processed = ['LEAD1@example.invalid']
	const reviewed = ['Lead1@example.invalid', 'Lead2@example.invalid', 'lead3@example.invalid']
	const { counts, rows } = report(sheet, processed, reviewed)
	assert.deepEqual([counts.processed, counts.reviewed, counts.available], [1, 2, 697])
	assert.equal(canSelect(rows[0]), false)
	assert.equal(canSelect(rows[1]), true)
	assert.equal(defaultFilter(processedKeys(reviewed)), 'unreviewed')
	assert.equal(
		selectedAddresses(filterRecipients(rows, 'unreviewed', '', new Set()))[0],
		rows[3].address
	)
	for (const status of ['available', 'all', 'reviewed']) {
		assert.equal(
			selectedAddresses(filterRecipients(rows, status, '', new Set()))[0],
			rows[1].address
		)
	}
	assert.deepEqual(selectedAddresses(rows, processedKeys(reviewed)), [
		rows[1].address,
		rows[2].address,
	])
	assert.deepEqual(selectedAddresses(filterRecipients(rows, 'processed', '', new Set())), [])
})

test('1000-row limit applies with or without header; 5 MiB cap and oversize rejection remain enforced', () => {
	const full = Array.from({ length: 1000 }, (_, i) => `x${i}@example.org`).join('\n')
	assert.equal(report(read(full)).counts.available, 1000)
	assert.equal(report(read('邮箱\n' + full)).counts.available, 1000)
	assert.match(report(read(full + '\nmore@example.org')).message, /1000/)
	assert.throws(() => read('邮箱\n' + full + '\nmore@example.org'), /1000/)
	assert.throws(
		() => parseSheet(new ArrayBuffer(LIMITS.file + 1), 'big.csv', 0, 'recipients'),
		/5 MiB/
	)
})

test('sheet component uses the bounded browser worker, has no upload or storage, and only emits addresses and busy state', async () => {
	const view = await fs.readFile(
		new URL('../src/views/market/task/components/SheetRecipients.vue', import.meta.url),
		'utf8'
	)
	assert.match(view, /parseLocalFile\(current, index, 'recipients'\)/)
	assert.match(view, /watch\(\[processed, reviewed\], resetSelection\)/)
	assert.match(view, /id === version && current === file.value && !props.disabled/)
	assert.match(view, /emit\('change', addresses\.join\('\\n'\)\)/)
	assert.doesNotMatch(
		view,
		/fetch\(|XMLHttpRequest|axios|localStorage|sessionStorage|indexedDB|v-html|@\/api|console\./
	)
	assert.deepEqual([...new Set([...view.matchAll(/emit\('([^']+)'/g)].map(m => m[1]))].sort(), [
		'busy',
		'change',
	])
})

test('mail merge maps English and Chinese columns and respects ambiguous or manually disabled names', () => {
	for (const label of [
		'姓 名',
		'联系人姓名',
		'客户姓名',
		'Full Name',
		'First_Name',
		'Contact person',
		'Contact-Name',
	]) {
		const data = read(`Company name,${label},E-mail\nABC Ltd,Leslie,leslie@example.invalid`)
		const chosen = suggestColumns(data)
		assert.deepEqual(chosen, { header: true, company: 0, contact: 1, email: 2 })
		assert.equal(report(data).rows[0].contact, 'Leslie')
		assert.equal(report(data).rows[0].company, 'ABC Ltd')
		assert.equal(
			inspectRecipients(data, { ...chosen, contact: null }, new Set()).rows[0].contact,
			undefined
		)
	}
	const two = read('Email,Name,Contact Name,Company\na@example.invalid,Alex,Robin,ACME')
	const pick = suggestColumns(two)
	assert.equal(pick.contact, null)
	assert.equal(report(two).rows[0].contact, undefined)
	assert.equal(inspectRecipients(two, { ...pick, contact: 2 }, new Set()).rows[0].contact, 'Robin')
	const plain = read('a@example.invalid,Sam,ABC\nb@example.invalid,Kai,DEF')
	assert.equal(report(plain).rows[0].contact, undefined)
	assert.equal(
		inspectRecipients(plain, { header: false, email: 0, company: 2, contact: 1 }, new Set()).rows[0]
			.contact,
		'Sam'
	)
	assert.match(report(read('邮箱,联系人,公司,来源,备注')).message, /没有数据/)
})

test('missing personalization filters only show selectable rows and never substitute unsafe cells', () => {
	const table = read(
		'邮箱,联系人,公司\na@example.invalid,,A\nb@example.invalid,B,\nc@example.invalid,{{contact}},=X\nd@example.invalid,foo@example.invalid,ABC\nA@example.invalid,,\ninvalid,,'
	)
	const { rows } = report(table)
	const missing = key => filterRecipients(rows, key, '', new Set()).map(r => r.line)
	assert.deepEqual(missing('missing-contact'), [2, 4, 5])
	assert.deepEqual(missing('missing-company'), [3, 4])
	assert.deepEqual(selectedAddresses(rows), [
		'a@example.invalid',
		'b@example.invalid',
		'c@example.invalid',
		'd@example.invalid',
	])
	assert.equal(rows[2].contact, undefined)
	assert.equal(rows[2].company, '')
})

test('only relevant Excel formulas suppress personalization values', () => {
	const bytes = bookBytes(
		[
			['Email', 'Contact', 'Company', 'Note'],
			['one@example.invalid', 'Sam', 'Store', 'total'],
			['two@example.invalid', 'formula', 'formula', 'note'],
		],
		'xlsx',
		ws => {
			for (const cell of ['D2', 'B3', 'C3']) ws[cell] = { t: 's', f: 'PRIVATE()', v: 'cached' }
		}
	)
	const { rows } = report(parseSheet(bytes, 'sample.xlsx', 1, 'recipients'))
	assert.equal(rows[0].contact, 'Sam')
	assert.equal(rows[0].company, 'Store')
	assert.equal(rows[1].contact, undefined)
	assert.equal(rows[1].company, '')
})

import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import XLSX from 'xlsx/dist/xlsx.full.min.js'
import {
	workbookNames,
	parseSheet,
	preflightZip,
	LIMITS,
} from '../src/views/outreach/sourcing/parser-core.ts'

const buffer = value => value.buffer.slice(value.byteOffset, value.byteOffset + value.byteLength)
const csv = value => buffer(Buffer.from(value))
function workbook(rows, names = ['客户']) {
	const book = XLSX.utils.book_new()
	for (const name of names) XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet(rows), name)
	return book
}
const fixtureDir = new URL('./fixtures/sourcing/', import.meta.url)

test('official fixed full build is used with legacy codecs', () => {
	assert.equal(XLSX.version, '0.20.3')
	assert.equal(typeof XLSX.read, 'function')
})
test('CSV Unicode, quoted delimiters and plain hostile text are kept as data', () => {
	const result = parseSheet(
		csv('公司名称,产品,备注\n"合成公司,甲",奶油,"<img src=x onerror=alert(1)>"\n'),
		'sample.csv',
		0
	)
	assert.deepEqual(result.columns, ['公司名称', '产品', '备注'])
	assert.deepEqual(result.rows[0], ['合成公司,甲', '奶油', '<img src=x onerror=alert(1)>'])
})
test('XLSX permits explicit sheet selection, not silent first sheet', () => {
	const data = buffer(
		XLSX.write(workbook([['name'], ['Synthetic only']], ['One', 'Two']), {
			type: 'buffer',
			bookType: 'xlsx',
		})
	)
	assert.deepEqual(workbookNames(data, 'sample.xlsx'), ['One', 'Two'])
	assert.equal(parseSheet(data, 'sample.xlsx', 1).sheet, 'Two')
	assert.throws(() => parseSheet(data, 'sample.xlsx', 2))
})
test('real BIFF8 XLS and damaged XLS fixture are actually parsed/refused', async () => {
	await fs.mkdir(fixtureDir, { recursive: true })
	const good = XLSX.write(
		workbook([
			['Company', 'Email'],
			['Synthetic Café', 'contact@example.com'],
		]),
		{ type: 'buffer', bookType: 'biff8' }
	)
	const bad = good.subarray(0, 71)
	await fs.writeFile(new URL('synthetic-biff8.xls', fixtureDir), good)
	await fs.writeFile(new URL('damaged-biff8.xls', fixtureDir), bad)
	assert.equal(Buffer.from(good).subarray(0, 8).toString('hex'), 'd0cf11e0a1b11ae1')
	assert.equal(parseSheet(buffer(good), 'sample.xls', 0).rows[0][0], 'Synthetic Café')
	assert.throws(() => parseSheet(buffer(bad), 'damaged.xls', 0))
})
test('file, encoding, format, sheet, row, column, cell limits refuse instead of truncating', () => {
	assert.throws(() => workbookNames(new ArrayBuffer(LIMITS.file + 1), 'huge.csv'))
	assert.throws(() => workbookNames(new ArrayBuffer(0), 'empty.csv'))
	assert.throws(() => workbookNames(csv('<html>not XLS</html>'), 'fake.xls'))
	assert.throws(() => workbookNames(buffer(Uint8Array.from([0xff, 0xff])), 'bad.csv'))
	assert.throws(() => workbookNames(csv('name\nCompany'), 'unsupported.txt'))
	assert.throws(() =>
		parseSheet(
			csv('name\n' + Array.from({ length: 1001 }, (_, i) => `Company ${i}`).join('\n')),
			'rows.csv',
			0
		)
	)
	assert.throws(() =>
		parseSheet(
			csv(Array.from({ length: 61 }, (_, i) => `column${i}`).join(',') + '\n' + ','.repeat(60)),
			'cols.csv',
			0
		)
	)
	assert.throws(() => parseSheet(csv('name\n' + 'x'.repeat(2001)), 'cell.csv', 0))
	const tooManySheets = buffer(
		XLSX.write(
			workbook(
				[['name'], ['Company']],
				Array.from({ length: 11 }, (_, i) => `S${i}`)
			),
			{ type: 'buffer', bookType: 'xlsx' }
		)
	)
	assert.throws(() => workbookNames(tooManySheets, 'sheets.xlsx'))
})
test('1000 data rows accepted and empty physical rows retained', () => {
	assert.equal(
		parseSheet(
			csv('name\n' + Array.from({ length: 1000 }, (_, i) => `Company${i}`).join('\n')),
			'limit.csv',
			0
		).rows.length,
		1000
	)
	assert.deepEqual(parseSheet(csv('name\nOne\n\nThree'), 'emptyrow.csv', 0).rows, [
		['One'],
		[''],
		['Three'],
	])
})
test('ZIP preflight rejects missing, truncated, encrypted and exaggerated expansion directories', () => {
	assert.throws(() => preflightZip(new ArrayBuffer(10)))
	const good = XLSX.write(workbook([['name'], ['Synthetic']]), { type: 'buffer', bookType: 'xlsx' })
	preflightZip(buffer(good))
	const altered = Buffer.from(good)
	const directory = altered.indexOf(Buffer.from('504b0102', 'hex'))
	altered.writeUInt32LE(0x7fffffff, directory + 24)
	assert.throws(() => preflightZip(buffer(altered)))
	const encrypted = Buffer.from(good)
	encrypted.writeUInt16LE(1, directory + 8)
	assert.throws(() => preflightZip(buffer(encrypted)))
})
test('formula cached result is read without formula evaluation', () => {
	const book = workbook([['name'], ['value']])
	book.Sheets['客户'].A2 = { t: 's', f: 'DANGEROUS()', v: 'Cached only' }
	const data = buffer(XLSX.write(book, { type: 'buffer', bookType: 'xlsx' }))
	assert.equal(parseSheet(data, 'formula.xlsx', 0).rows[0][0], 'Cached only')
})

test('native Excel dates in XLS and XLSX become ISO calendar dates, including 1904 epoch', async () => {
	for (const [bookType, ext] of [
		['biff8', 'xls'],
		['xlsx', 'xlsx'],
	]) {
		const dates = workbook([
			['name', 'shipment_date'],
			['Synthetic', new Date(2026, 10, 20)],
		])
		dates.Sheets['客户'].B2.z = 'yyyy-mm-dd'
		const data = XLSX.write(dates, { type: 'buffer', bookType })
		await fs.writeFile(new URL(`native-date.${ext}`, fixtureDir), data)
		assert.equal(parseSheet(buffer(data), `native.${ext}`, 0).rows[0][1], '2026-11-20')
		const epoch = workbook([
			['name', 'shipment_date'],
			['Synthetic', 0],
		])
		epoch.Workbook = { WBProps: { date1904: true } }
		epoch.Sheets['客户'].B2.z = 'yyyy-mm-dd'
		const epochData = XLSX.write(epoch, { type: 'buffer', bookType })
		await fs.writeFile(new URL(`epoch-1904.${ext}`, fixtureDir), epochData)
		assert.equal(parseSheet(buffer(epochData), `1904.${ext}`, 0).rows[0][1], '1904-01-01')
	}
})
test('fictitious Excel 1900 leap day is refused, CSV date strings remain unchanged', () => {
	for (const [bookType, ext] of [
		['biff8', 'xls'],
		['xlsx', 'xlsx'],
	]) {
		const book = workbook([
			['name', 'shipment_date'],
			['Synthetic', 60],
		])
		book.Sheets['客户'].B2.z = 'yyyy-mm-dd'
		assert.throws(
			() =>
				parseSheet(buffer(XLSX.write(book, { type: 'buffer', bookType })), `bad-date.${ext}`, 0),
			/无效 Excel 日期/
		)
	}
	assert.equal(
		parseSheet(csv('name,shipment_date\nSynthetic,11/20/2026'), 'date.csv', 0).rows[0][1],
		'11/20/2026'
	)
})

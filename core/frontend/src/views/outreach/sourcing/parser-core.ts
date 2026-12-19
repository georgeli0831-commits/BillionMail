import XLSX from 'xlsx/dist/xlsx.full.min.js'
import type { CellObject } from 'xlsx'
import { LIMITS } from './parser-limits.ts'

export { LIMITS } from './parser-limits.ts'
export interface ParsedSheet {
	columns: string[]
	rows: string[][]
	sheet: string
	/** Local recipient picker only. Physical row and column indices start at zero. */
	firstRow?: string[]
	formulaCells?: [number, number][]
}
const invalid = (message = '文件格式损坏或不受支持，请检查工作表。'): never => {
	throw new Error(message)
}
const dateFormats: {
	is_date(format: string): boolean
	parse_date_code(
		value: number,
		options: { date1904: boolean }
	): { y: number; m: number; d: number } | null
} = XLSX.SSF

function calendarDate(
	cell: CellObject,
	date1904: boolean,
	sheet: number,
	row: number
): string | null {
	if (
		cell.t !== 'n' ||
		typeof cell.v !== 'number' ||
		typeof cell.z !== 'string' ||
		!dateFormats.is_date(cell.z)
	)
		return null
	const parts = dateFormats.parse_date_code(cell.v, { date1904 })
	if (!parts || parts.y < 1900 || parts.y > 9999)
		return invalid(`工作表 ${sheet} 第 ${row} 行包含无效 Excel 日期。`)
	const check = new Date(Date.UTC(parts.y, parts.m - 1, parts.d))
	// Excel's fictitious 1900-02-29 must not become a real shipment date.
	if (
		check.getUTCFullYear() !== parts.y ||
		check.getUTCMonth() + 1 !== parts.m ||
		check.getUTCDate() !== parts.d
	)
		invalid(`工作表 ${sheet} 第 ${row} 行包含无效 Excel 日期。`)
	return `${parts.y}-${String(parts.m).padStart(2, '0')}-${String(parts.d).padStart(2, '0')}`
}

// Only ZIP directory metadata is inspected here. These checks cannot guarantee
// a browser memory ceiling; SheetJS reads a complete file inside a terminable worker.
export function preflightZip(buffer: ArrayBuffer): void {
	const view = new DataView(buffer)
	let end = -1
	for (let i = buffer.byteLength - 22; i >= Math.max(0, buffer.byteLength - 65557); i--) {
		if (view.getUint32(i, true) === 0x06054b50) {
			end = i
			break
		}
	}
	if (end < 0 || view.getUint16(end + 4, true) || view.getUint16(end + 6, true)) invalid()
	const count = view.getUint16(end + 10, true)
	const bytes = view.getUint32(end + 12, true)
	let cursor = view.getUint32(end + 16, true)
	if (
		!count ||
		count > LIMITS.zipEntries ||
		view.getUint16(end + 8, true) !== count ||
		cursor + bytes > end
	)
		invalid('压缩文件目录超出导入限制。')
	const directoryEnd = cursor + bytes
	let expanded = 0
	for (let entry = 0; entry < count; entry++) {
		if (cursor + 46 > directoryEnd || view.getUint32(cursor, true) !== 0x02014b50) invalid()
		const flags = view.getUint16(cursor + 8, true)
		const method = view.getUint16(cursor + 10, true)
		const compressed = view.getUint32(cursor + 20, true)
		const size = view.getUint32(cursor + 24, true)
		const name = view.getUint16(cursor + 28, true),
			extra = view.getUint16(cursor + 30, true),
			comment = view.getUint16(cursor + 32, true)
		const local = view.getUint32(cursor + 42, true)
		expanded += size
		if (
			flags & 1 ||
			![0, 8].includes(method) ||
			size > 8 * 1024 * 1024 ||
			expanded > LIMITS.expanded ||
			size > Math.max(1, compressed) * 200 ||
			local + 30 > buffer.byteLength ||
			view.getUint32(local, true) !== 0x04034b50
		)
			invalid('加密文件或压缩展开大小超出导入限制。')
		const start = local + 30 + view.getUint16(local + 26, true) + view.getUint16(local + 28, true)
		if (
			start + compressed > buffer.byteLength ||
			cursor + 46 + name + extra + comment > directoryEnd
		)
			invalid()
		cursor += 46 + name + extra + comment
	}
	if (cursor !== directoryEnd) invalid()
}

function checkFile(buffer: ArrayBuffer, filename: string): void {
	if (!buffer.byteLength || buffer.byteLength > LIMITS.file)
		invalid('文件须大于 0 且不超过 5 MiB。')
	const kind = filename.toLowerCase().split('.').pop()
	const bytes = new Uint8Array(buffer)
	if (kind === 'xlsx') {
		preflightZip(buffer)
		return
	}
	if (kind === 'xls') {
		const cfb = [0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1].every(
			(value, i) => bytes[i] === value
		)
		const biff = bytes[0] === 0x09 && [0x00, 0x02, 0x04, 0x08].includes(bytes[1])
		if ((!cfb && !biff) || buffer.byteLength < 16) invalid()
		return
	}
	if (kind !== 'csv') invalid('请选择 CSV、XLS 或 XLSX 文件。')
	try {
		const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
		if (text.includes('\0') || text.trimStart().startsWith('<')) invalid()
	} catch {
		invalid('CSV 请保存为 UTF-8 编码后再导入。')
	}
}

export function workbookNames(buffer: ArrayBuffer, filename: string): string[] {
	checkFile(buffer, filename)
	const workbook = XLSX.read(buffer, {
		type: 'array',
		codepage: filename.toLowerCase().endsWith('.csv') ? 65001 : undefined,
		bookSheets: true,
		bookVBA: false,
		bookFiles: false,
		WTF: true,
	})
	if (
		!workbook.SheetNames.length ||
		workbook.SheetNames.length > LIMITS.sheets ||
		workbook.SheetNames.some(name => [...name].length > 100)
	)
		invalid('文件最多支持 10 个工作表。')
	return workbook.SheetNames
}

export function parseSheet(
	buffer: ArrayBuffer,
	filename: string,
	selected: number,
	mode?: 'recipients'
): ParsedSheet {
	const recipients = mode === 'recipients'
	const names = workbookNames(buffer, filename)
	if (!Number.isInteger(selected) || selected < 0 || selected >= names.length)
		invalid('请选择有效工作表。')
	const workbook = XLSX.read(buffer, {
		type: 'array',
		codepage: filename.toLowerCase().endsWith('.csv') ? 65001 : undefined,
		dense: true,
		sheets: selected,
		sheetRows: LIMITS.rows + 2,
		raw: true,
		cellHTML: false,
		cellFormula: recipients,
		cellNF: true,
		cellDates: false,
		cellStyles: false,
		bookVBA: false,
		bookFiles: false,
		WTF: true,
	})
	const sheet = workbook.Sheets[names[selected]]
	if (!sheet || !sheet['!ref']) invalid(`工作表 ${selected + 1} 没有可导入的数据。`)
	const range = XLSX.utils.decode_range(sheet['!fullref'] || sheet['!ref'])
	if (range.s.r !== 0 || range.e.r > LIMITS.rows || range.e.c >= LIMITS.columns)
		invalid(`工作表 ${selected + 1} 须从首行开始，最多 1000 行数据、60 列。`)
	const dense = sheet['!data'] as CellObject[][] | undefined
	const date1904 = workbook.Workbook?.WBProps?.date1904 === true
	const formulaCells: [number, number][] = []
	const readCell = (r: number, c: number): string => {
		const cell =
			dense?.[r]?.[c] || (sheet[XLSX.utils.encode_cell({ r, c })] as CellObject | undefined)
		// Skip even a plausible cached result. Never pass a formula to the UI.
		if (recipients && (cell?.f !== undefined || cell?.F !== undefined)) {
			formulaCells.push([r, c])
			return ''
		}
		const date =
			cell && !filename.toLowerCase().endsWith('.csv')
				? calendarDate(cell, date1904, selected + 1, r + 1)
				: null
		const value = date ?? (cell?.v === undefined || cell?.v === null ? '' : String(cell.v))
		if ([...value].length > LIMITS.cell)
			invalid(`工作表 ${selected + 1} 第 ${r + 1} 行字段超过 2000 字。`)
		// Let the recipient validator see control characters before trimming.
		return recipients ? value : value.trim()
	}
	const firstRow = Array.from({ length: range.e.c + 1 }, (_, c) => readCell(0, c))
	const columns = firstRow.map((text, c) => text || `未命名列 ${c + 1}`)
	const rows: string[][] = []
	for (let r = 1; r <= range.e.r; r++) rows.push(columns.map((_, c) => readCell(r, c)))
	if (recipients) return { columns, rows, sheet: names[selected], firstRow, formulaCells }
	if (!rows.length) invalid(`工作表 ${selected + 1} 只有表头，没有数据。`)
	// Preserve empty physical rows so client-declared row numbers stay stable.
	return { columns, rows, sheet: names[selected] }
}

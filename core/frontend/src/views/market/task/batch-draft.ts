import { readProfiles, type GroupProfile } from '../../mail-groups/groups.ts'
import { validDesign, type MailDesign } from '../../mail-design/design.ts'
import { batchCapacity, validSentTimes, type PersonalCopy } from './amanda'

export interface BatchText {
	design?: MailDesign
	recipients: string[]
	subject: string
	body: string
	individual: boolean
	copies: PersonalCopy[]
}
export interface BatchSummary {
	review_ids: number[]
	updated_at: number
}
type BatchReply = BatchSummary & {
	version: number
	eligible: string[]
	last_sent_at?: number[]
	pending?: string[]
	profiles?: GroupProfile[]
	attempted?: string[]
	draft?: BatchText
}
export type DraftRequest = (input: object) => Promise<BatchReply>
export function isSummary(row: BatchSummary) {
	return (
		!!row &&
		Array.isArray(row.review_ids) &&
		batchCapacity({ review_id: row.review_ids[0], review_ids: row.review_ids }) > 0 &&
		Number.isSafeInteger(row.updated_at) &&
		row.updated_at > 0
	)
}

function checkBinding(row: BatchReply, ids: number[]) {
	if (
		!row ||
		!Number.isSafeInteger(row.version) ||
		row.version < 0 ||
		JSON.stringify(row.review_ids) !== JSON.stringify(ids) ||
		(row.version > 0 && !isSummary(row))
	)
		throw new Error()
}

export function readBatch(row: BatchReply, ids: number[], expected?: string[]) {
	checkBinding(row, ids)
	const eligible = row.eligible
	const exact = (values: string[]) =>
		Array.isArray(values) &&
		new Set(values).size === values.length &&
		values.every(address => eligible.includes(address))
	if (
		!Array.isArray(eligible) ||
		!eligible.length ||
		!validSentTimes(row.last_sent_at, eligible.length) ||
		eligible.length > ids.length * 50 ||
		eligible.some(address => typeof address !== 'string' || !address.includes('@')) ||
		new Set(eligible.map(address => address.toLowerCase())).size !== eligible.length ||
		(expected && JSON.stringify(expected) !== JSON.stringify(eligible)) ||
		(row.pending !== undefined && !exact(row.pending)) ||
		(row.attempted !== undefined && !exact(row.attempted))
	)
		throw new Error()
	if (row.profiles !== undefined) row = { ...row, profiles: readProfiles(row.profiles, eligible) }
	if (!row.version) {
		if (row.draft !== undefined || row.attempted !== undefined) throw new Error()
		return row
	}
	const d = row.draft
	if (
		!d ||
		!exact(d.recipients) ||
		typeof d.subject !== 'string' ||
		typeof d.body !== 'string' ||
		(d.design !== undefined && !validDesign(d.design)) ||
		typeof d.individual !== 'boolean' ||
		!Array.isArray(d.copies) ||
		(!d.individual && d.copies.length) ||
		d.copies.some(c => !c || typeof c.subject !== 'string' || typeof c.body !== 'string') ||
		!exact(d.copies.map(c => c.recipient))
	)
		throw new Error()
	return row
}

// Every editor owns its queue, token and immutable IDs. Deferred writes never
// borrow the next editor's selection, even when switching lists during a save.
export function batchEditor(
	row: BatchReply,
	timers: Pick<Window, 'setTimeout' | 'clearTimeout'>,
	request: DraftRequest,
	notify: (message: string, problem?: boolean) => void
) {
	const ids = [...row.review_ids]
	let version = row.version
	let saved = JSON.stringify(row.draft)
	let desired = saved
	let active: Promise<boolean> | undefined
	let failed = false
	let timer: number | undefined
	let leaving = false
	async function write(input: object) {
		try {
			const reply = await request({ ...input, review_ids: ids, version })
			checkBinding(reply, ids)
			if (reply.version !== version + 1) throw new Error()
			version = reply.version
			return true
		} catch {
			failed = true
			notify('名单草稿或提交进度未确认，已暂停。请保留当前文字并刷新核对其他设备的修改。', true)
			return false
		}
	}
	function flush() {
		timers.clearTimeout(timer)
		if (active) return active
		if (failed) return Promise.resolve(false)
		if (saved === desired) return Promise.resolve(true)
		active = (async () => {
			while (desired !== saved) {
				const value = desired
				if (!(await write({ action: 'save', draft: JSON.parse(value) }))) return false
				saved = value
			}
			notify('名单草稿已加密保存')
			return true
		})().finally(() => {
			active = undefined
		})
		return active
	}
	return {
		queue(text: BatchText) {
			if (failed || leaving) return
			desired = JSON.stringify(text)
			if (active || desired === saved) return
			notify('名单草稿待保存…')
			timers.clearTimeout(timer)
			timer = timers.setTimeout(flush, 500)
		},
		flush,
		async mark(recipient: string) {
			if (failed || active || leaving || !version || desired !== saved) return false
			return write({ action: 'mark', recipient })
		},
		get dirty() {
			return !!active || saved !== desired
		},
		leave() {
			leaving = true
			void flush()
		},
	}
}

import { recipientAddress } from '../market/task/sheet-recipients.ts'

export interface GroupInfo {
	id: number
	name: string
	count: number
	version: number
}

export interface GroupData {
	groups: GroupInfo[]
	group_id: number
	recipients: string[]
}

type Target = { group_id: number; version: number }
export type GroupChange = { confirmed: true } & (
	| { action: 'create'; name: string }
	| (Target & { action: 'rename'; name: string })
	| (Target & { action: 'delete' })
	| (Target & { action: 'add' | 'remove'; recipients: string[] })
)
export type GroupRequest =
	| { action: 'list' }
	| { action: 'members'; group_id: number }
	| GroupChange
export const maxMembers = 1000
export const maxPins = 8

export interface QuickGroupData {
	groups: GroupInfo[]
	pin_ids: number[]
	pin_version: number
}

export function readShortcuts(
	value: unknown,
	saved?: { pin_ids: number[]; pin_version: number }
): QuickGroupData {
	const { groups, group_id } = readGroups(value)
	if (
		!record(value) ||
		group_id !== 0 ||
		!positive(value.pin_version) ||
		!Array.isArray(value.pin_ids)
	)
		throw new Error('Invalid shortcut data')
	const ids = value.pin_ids
	const own = new Set(groups.map(g => g.id))
	if (
		ids.length > maxPins ||
		new Set(ids).size !== ids.length ||
		ids.some(id => !positive(id) || !own.has(id))
	)
		throw new Error('Invalid shortcut references')
	if (
		saved &&
		(value.pin_version !== saved.pin_version + 1 ||
			ids.length !== saved.pin_ids.length ||
			ids.some((id, i) => id !== saved.pin_ids[i]))
	)
		throw new Error('Shortcut update not confirmed')
	return { groups, pin_ids: [...ids], pin_version: value.pin_version }
}

export function validName(value: unknown): value is string {
	return (
		typeof value === 'string' &&
		value === value.trim() &&
		!!value &&
		Array.from(value).length <= 60 &&
		!/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(value)
	)
}

function record(value: unknown): value is Record<string, unknown> {
	return !!value && typeof value === 'object' && !Array.isArray(value)
}

function positive(value: unknown): value is number {
	return typeof value === 'number' && Number.isSafeInteger(value) && value > 0
}

// A table can contain repeated selections. Keep the first delivery spelling,
// and never silently drop an invalid address from a proposed change.
export function uniqueAddresses(input: unknown): string[] | null {
	if (!Array.isArray(input) || input.length > maxMembers) return null
	const seen = new Set<string>()
	const result: string[] = []
	for (const value of input) {
		if (typeof value !== 'string' || !value || recipientAddress(value) !== value) return null
		const key = value.toLowerCase()
		if (!seen.has(key)) result.push(value)
		seen.add(key)
	}
	return result
}

export function readGroups(raw: unknown): GroupData {
	if (!record(raw) || !Array.isArray(raw.groups) || !(raw.group_id === 0 || positive(raw.group_id)))
		throw new Error('Invalid group list')
	const ids = new Set<number>()
	const groups: GroupInfo[] = []
	for (const row of raw.groups) {
		if (
			!record(row) ||
			!positive(row.id) ||
			ids.has(row.id) ||
			!validName(row.name) ||
			!positive(row.version) ||
			!(row.count === 0 || positive(row.count)) ||
			row.count > maxMembers
		)
			throw new Error('Invalid group')
		ids.add(row.id)
		groups.push({ id: row.id, name: row.name, count: row.count, version: row.version })
	}
	const recipients = uniqueAddresses(raw.recipients)
	const count = raw.group_id === 0 ? 0 : groups.find(g => g.id === raw.group_id)?.count
	if (
		!recipients ||
		!Array.isArray(raw.recipients) ||
		recipients.length !== raw.recipients.length ||
		recipients.length !== count
	)
		throw new Error('Invalid group members')
	return { groups, group_id: raw.group_id, recipients }
}

// Reject an unrelated response, a stale revision or a partial membership change.
export function checkResult(raw: unknown, request: GroupRequest, before: GroupData): GroupData {
	const data = readGroups(raw)
	const active = data.groups.find(g => g.id === data.group_id)
	switch (request.action) {
		case 'list':
			if (data.group_id !== 0) throw new Error('Unexpected selection')
			break
		case 'members':
			if (!active || active.id !== request.group_id) throw new Error('Unexpected group')
			break
		case 'create':
			if (
				!active ||
				active.name !== request.name ||
				active.count !== 0 ||
				before.groups.some(g => g.id === active.id)
			)
				throw new Error('Unexpected creation')
			break
		case 'delete':
			if (data.group_id !== 0 || data.groups.some(g => g.id === request.group_id))
				throw new Error('Unexpected deletion')
			break
		default: {
			const previous = before.groups.find(g => g.id === before.group_id)
			if (
				!previous ||
				!active ||
				active.id !== request.group_id ||
				previous.id !== active.id ||
				previous.version !== request.version ||
				active.version <= request.version ||
				active.name !== (request.action === 'rename' ? request.name : previous.name)
			)
				throw new Error('Unexpected revision')
			const expected = new Set(before.recipients)
			if (request.action === 'add') request.recipients.forEach(address => expected.add(address))
			if (request.action === 'remove')
				request.recipients.forEach(address => expected.delete(address))
			if (data.recipients.length !== expected.size || data.recipients.some(a => !expected.has(a)))
				throw new Error('Unexpected members')
		}
	}
	return data
}

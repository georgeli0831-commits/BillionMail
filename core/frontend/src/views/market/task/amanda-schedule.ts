// Use named time zones, never the operating system's UTC offset. A typed
// wall-clock minute must map to exactly one instant, including on DST days.
export const zones = [
	['Asia/Shanghai', '北京时间'],
	['America/New_York', '美东 · 纽约'],
	['America/Chicago', '美中 · 芝加哥'],
	['America/Denver', '山地 · 丹佛'],
	['America/Los_Angeles', '美西 · 洛杉矶'],
	['America/Phoenix', '亚利桑那 · 凤凰城'],
	['America/Anchorage', '阿拉斯加 · 安克雷奇'],
	['Pacific/Honolulu', '夏威夷 · 檀香山'],
] as const
export const beijing = zones[0][0]
export const initialTime = () => ({ scheduled: false, day: '', time: '', zone: String(beijing) })
const formats = new Map<string, Intl.DateTimeFormat>()

function wallTime(t: number, zone: string) {
	let format = formats.get(zone)
	if (!format) {
		format = new Intl.DateTimeFormat('en-GB', {
			timeZone: zone,
			hourCycle: 'h23',
			year: 'numeric',
			month: '2-digit',
			day: '2-digit',
			hour: '2-digit',
			minute: '2-digit',
		})
		formats.set(zone, format)
	}
	const p = Object.fromEntries(format.formatToParts(t * 1000).map(v => [v.type, v.value]))
	return p.year + '-' + p.month + '-' + p.day + 'T' + p.hour + ':' + p.minute
}
export function inZone(t: number, zone: string) {
	const label = zones.find(([id]) => id === zone)?.[1]
	const wall = wallTime(t, zone)
	const day = '日一二三四五六'[new Date(wall + 'Z').getUTCDay()]
	return label + ' ' + wall.slice(0, 10) + ' 周' + day + ' ' + wall.slice(11)
}
export function times(t: number, zone: string) {
	const all = zone === beijing ? [beijing, zones[1][0], zones[4][0]] : [zone, beijing]
	return all.map(z => inZone(t, z))
}
export function validSendAt(t: number, now: number) {
	return Number.isSafeInteger(t) && t >= Math.floor(now) + 60 && t <= Math.floor(now) + 30 * 86400
}
export function resolveTime({ day, time, zone }: ReturnType<typeof initialTime>) {
	if (!day || !time) return { error: '请选择发送日期和时间。' }
	const minute = day + 'T' + time
	if (!zones.some(([id]) => id === zone) || !/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(minute))
		return { error: '请检查日期、时间和时区。' }
	const utc = Date.parse(minute + 'Z') / 1000
	if (!Number.isFinite(utc) || new Date(utc * 1000).toISOString().slice(0, 16) !== minute)
		return { error: '请检查日期和时间。' }
	// Sample offsets on both sides of a possible time change, then round-trip.
	const hits = new Set<number>()
	for (const probe of [utc - 86400, utc + 86400]) {
		const delta = Date.parse(wallTime(probe, zone) + 'Z') / 1000 - probe
		if (wallTime(utc - delta, zone) === minute) hits.add(utc - delta)
	}
	if (hits.size === 0) return { error: '夏令时跳过了这个时间，请换一个时间。' }
	if (hits.size !== 1) return { error: '夏令时切换时这个时间会出现两次，请换用北京时间选择。' }
	return { at: [...hits][0] }
}

// Resolve both wall clock values in the same zone, including DST changes.
export function resolveStop(
	timing: ReturnType<typeof initialTime>,
	time: string
): { at?: number; error?: string } {
	if (!timing.scheduled || !time) return {}
	const start = resolveTime(timing)
	if (!start.at) return { error: start.error }
	const day =
		time < timing.time
			? new Date(Date.parse(timing.day + 'T00:00:00Z') + 86400000).toISOString().slice(0, 10)
			: timing.day
	const end = resolveTime({ ...timing, day, time })
	if (!end.at) return { error: end.error }
	if (end.at <= start.at || end.at - start.at > 14400)
		return { error: '截止时刻应在开始后的 4 小时内。' }
	return { at: end.at }
}

export const states = {
	pending: '等待发送',
	running: '发送中',
	completed: '已完成',
	stopped: '已停止',
	cancelled: '已取消',
}
export type ScheduledItem = {
	channel?: 'directmail'
	stop_at?: number
	id: number
	send_at: number
	subject: string
	total: number
	accepted: number
	state: keyof typeof states
	reason: string
}
export function readSchedules(value: { items: ScheduledItem[]; id?: number }) {
	const items = value?.items
	if (
		!Array.isArray(items) ||
		new Set(items.map(row => row?.id)).size !== items.length ||
		items.some(
			row =>
				!row ||
				!Number.isSafeInteger(row.id) ||
				row.id < 1 ||
				!Number.isSafeInteger(row.send_at) ||
				row.send_at < 1 ||
				row.send_at > 253402300799 ||
				(row.channel !== undefined && row.channel !== 'directmail') ||
				(row.stop_at !== undefined &&
					(!Number.isSafeInteger(row.stop_at) ||
						row.stop_at <= row.send_at ||
						row.stop_at - row.send_at > 14400)) ||
				typeof row.subject !== 'string' ||
				typeof row.reason !== 'string' ||
				typeof row.state !== 'string' ||
				!Object.hasOwn(states, row.state) ||
				!Number.isSafeInteger(row.total) ||
				row.total < 1 ||
				!Number.isSafeInteger(row.accepted) ||
				row.accepted < 0 ||
				row.accepted > row.total
		)
	)
		throw new Error('Invalid schedule')
	return items
}

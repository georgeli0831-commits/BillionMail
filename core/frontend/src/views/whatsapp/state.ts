import type { ConsentStatus, IdentityInput, WhatsAppStatus } from '@/types/whatsapp'
export const PAGE_SIZE = 20
export const consentLabels: Record<ConsentStatus, string> = {
	unknown: '许可未知',
	opted_in: '已登记许可',
	opted_out: '已退出',
}
export const directions = [
	{ label: '来信人工记录', value: 'inbound' },
	{ label: '去信人工记录（本系统未发送）', value: 'outbound' },
	{ label: '内部备注', value: 'note' },
]
export const eventLabels: Record<string, string> = {
	identity_created: '新增人工身份',
	identity_updated: '更新人工资料',
	consent_recorded: '登记渠道许可',
	identity_blocked: '加入 WhatsApp 禁联',
	manual_note: '人工沟通记录',
	draft_saved: '保存草稿',
	task_saved: '保存待办',
	task_completed: '完成待办',
}
export const defaultIdentity = (): IdentityInput => ({
	company_id: 0,
	account_ref: '',
	user_id: '',
	phone: '',
	display_name: '',
	notes: '',
})
export function manualWorkspaceAvailable(status: WhatsAppStatus | null): boolean {
	return (
		status?.enabled === true &&
		status.provider === 'cloud_api' &&
		status.official_window_status === 'unknown' &&
		status.mode === 'manual_workspace' &&
		status.can_send === false &&
		status.connection_status === 'not_configured'
	)
}
export function draftBlockReason(reason: string): string {
	const reasons: Record<string, string> = {
		whatsapp_blocked: '该 WhatsApp 身份已加入禁止联系名单。',
		whatsapp_opted_out: '该 WhatsApp 身份已登记退出。',
		company_excluded: '关联公司已被排除。',
		company_domain_suppressed: '关联公司域名已被全局禁止联系。',
	}
	return reasons[reason] || '当前身份不能准备外发草稿，请刷新核对渠道许可及公司禁联状态。'
}
export function referenceURL(value: string): string | undefined {
	try {
		const url = new URL(value)
		if (
			url.protocol !== 'https:' ||
			url.username ||
			url.password ||
			url.hash ||
			(url.port && url.port !== '443')
		)
			return
		const host = url.hostname.toLowerCase()
		if (
			!host.includes('.') ||
			/^[\d.]+$/.test(host) ||
			host.includes(':') ||
			/\.(localhost|local|internal)$/.test(host)
		)
			return
		return url.href
	} catch {
		return
	}
}
export function pageOffset(page: number): number {
	if (!Number.isSafeInteger(page) || page < 1 || (page - 1) * PAGE_SIZE > 1000000)
		throw new Error('page')
	return (page - 1) * PAGE_SIZE
}
export function secondsFromMillis(value: number | null): number {
	if (value === null) return 0
	if (!Number.isSafeInteger(value) || value < 0) throw new Error('time')
	return Math.floor(value / 1000)
}
const record = (value: unknown): value is Record<string, unknown> =>
	typeof value === 'object' && value !== null && !Array.isArray(value)
export function confirmedWriteRejection(error: unknown): boolean {
	if (!record(error)) return false
	const response = record(error.response) ? error.response : null
	const body = response && record(response.data) ? response.data : error
	if (
		body.success !== true &&
		typeof body.code === 'number' &&
		[1003, 1006, 1009, 400, 401, 403, 404, 409].includes(body.code)
	)
		return true
	const status = response?.status ?? error.status
	return typeof status === 'number' && [400, 401, 403, 404, 409].includes(status)
}

// Okwhip modification, 2026-12-01: WhatsApp Cloud API settings form helpers.
import type { CloudSettings, CloudSettingsSave } from '@/api/modules/whatsapp-cloud'

export interface CloudForm {
	enabled: boolean
	sendEnabled: boolean
	phoneNumberID: string
	wabaID: string
	accessToken: string
	appSecret: string
	clearAccessToken: boolean
	regenerateVerifyToken: boolean
}

export const emptyCloudForm = (): CloudForm => ({
	enabled: false,
	sendEnabled: false,
	phoneNumberID: '',
	wabaID: '',
	accessToken: '',
	appSecret: '',
	clearAccessToken: false,
	regenerateVerifyToken: false,
})

/** Secret fields always start empty: the server never returns them. */
export const formFromCloud = (view: CloudSettings): CloudForm => ({
	...emptyCloudForm(),
	enabled: view.enabled,
	sendEnabled: view.send_enabled,
	phoneNumberID: view.phone_number_id,
	wabaID: view.waba_id,
})

export function cloudPayload(form: CloudForm, password: string): CloudSettingsSave {
	const payload: CloudSettingsSave = {
		enabled: form.enabled,
		send_enabled: form.enabled && form.sendEnabled,
		phone_number_id: form.phoneNumberID.trim(),
		waba_id: form.wabaID.trim(),
		password,
	}
	if (form.accessToken.trim()) payload.access_token = form.accessToken.trim()
	if (form.appSecret.trim()) payload.app_secret = form.appSecret.trim()
	if (form.clearAccessToken && !payload.access_token) payload.clear_access_token = true
	if (form.regenerateVerifyToken) payload.regenerate_verify_token = true
	return payload
}

export const statusText: Record<string, string> = {
	sending: '提交中（结果未确认）',
	accepted: '官方已接收',
	sent: '已发出',
	delivered: '已送达',
	read: '已读',
	failed: '失败',
	unknown: '结果未确认（可能已发出，请勿重发）',
}

export const connectionText = (view: CloudSettings | null) => {
	if (!view) return '未读取'
	if (view.send_ready) return '接收已启用，真实发送已打开'
	if (view.receive_ready) return '接收已启用，真实发送关闭'
	if (view.enabled) return '已保存但配置不完整，未启用'
	return '尚未配置'
}

/** A fresh key per explicit click; a retry of the same click reuses it. */
export const newIdempotencyKey = () =>
	`wa-send-${globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(16).slice(2)}`}`

// Okwhip modification, 2026-12-01: HTTPS email provider form helpers.
import type { MailProviderSave, MailProviderSettings } from '@/api/modules/mail-provider'

export interface ProviderForm {
	enabled: boolean
	apiKey: string
	clearAPIKey: boolean
	domains: string
}

export const emptyProviderForm = (): ProviderForm => ({ enabled: false, apiKey: '', clearAPIKey: false, domains: '' })

/** The API key always starts empty: the server never returns it. */
export const formFromProvider = (view: MailProviderSettings): ProviderForm => ({
	...emptyProviderForm(),
	enabled: view.enabled,
	domains: (view.domains || []).join('\n'),
})

export const splitDomains = (text: string) =>
	text
		.split(/[\s,;，；]+/)
		.map(value => value.trim().toLowerCase())
		.filter(Boolean)

export function providerPayload(form: ProviderForm, password: string): MailProviderSave {
	const payload: MailProviderSave = { enabled: form.enabled, domains: splitDomains(form.domains), password }
	const key = form.apiKey.trim()
	if (key) payload.api_key = key
	else if (form.clearAPIKey) payload.clear_api_key = true
	return payload
}

/** Plain-language status: configured and switched on is not the same as sending. */
export function providerStatus(view: MailProviderSettings | null): string[] {
	if (!view) return ['未读取']
	const lines = [
		view.ready ? '已启用：控制台发信将改走 HTTPS 邮件服务，不再连接 SMTP' : view.enabled ? '已启用但配置不完整' : '未启用（仍按原 SMTP 链路，当前禁发）',
	]
	lines.push(view.broker_ready ? 'HTTPS 出网代理：已部署' : 'HTTPS 出网代理：未部署（需运维开启 mail 用途）')
	lines.push(view.delivery_enabled ? '全局发信开关：已打开' : '全局发信开关：关闭（禁发模式，不会真实发出任何邮件）')
	return lines
}

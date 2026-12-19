// Okwhip modification, 2026-12-01: HTTPS email provider form helpers.
import type {
	MailProviderSave,
	MailProviderSettings,
	MailSenderIdentity,
} from '@/api/modules/mail-provider'

export interface ProviderForm {
	enabled: boolean
	apiKey: string
	clearAPIKey: boolean
	domains: string
	senders: MailSenderIdentity[]
	defaultSender: string | null
	postalAddress: string
}

export const MAX_SENDER_IDENTITIES = 5

export const emptySender = (): MailSenderIdentity => ({
	email: '',
	display_name: '',
	reply_to: '',
	reply_confirmed: false,
})

export const emptyProviderForm = (): ProviderForm => ({
	enabled: false,
	apiKey: '',
	clearAPIKey: false,
	domains: '',
	senders: [],
	defaultSender: null,
	postalAddress: '',
})

/** The API key always starts empty: the server never returns it. */
export const formFromProvider = (view: MailProviderSettings): ProviderForm => ({
	...emptyProviderForm(),
	enabled: view.enabled,
	domains: (view.domains || []).join('\n'),
	senders: (view.sender_identities || []).map(sender => ({ ...sender })),
	defaultSender: view.default_sender_email || null,
	postalAddress: view.postal_address || '',
})

export const confirmedSenderOptions = (senders: MailSenderIdentity[]) =>
	senders.flatMap(sender => {
		const email = sender.email.trim()
		return sender.reply_confirmed && email
			? [
					{
						value: email,
						label: sender.display_name.trim() ? `${sender.display_name.trim()} <${email}>` : email,
					},
				]
			: []
	})

export const splitDomains = (text: string) =>
	text
		.split(/[\s,;，；]+/)
		.map(value => value.trim().toLowerCase())
		.filter(Boolean)

export function providerPayload(form: ProviderForm, password: string): MailProviderSave {
	const payload: MailProviderSave = {
		enabled: form.enabled,
		domains: splitDomains(form.domains),
		sender_identities: form.senders.map(sender => ({ ...sender })),
		default_sender_email:
			confirmedSenderOptions(form.senders).find(option => option.value === form.defaultSender)
				?.value ?? '',
		postal_address: form.postalAddress.trim(),
		password,
	}
	const key = form.apiKey.trim()
	if (key) payload.api_key = key
	else if (form.clearAPIKey) payload.clear_api_key = true
	return payload
}

/** Plain-language status: configured and switched on is not the same as sending. */
export function providerStatus(view: MailProviderSettings | null): string[] {
	if (!view) return ['未读取']
	const lines = [
		view.ready
			? '已启用：控制台发信将改走 HTTPS 邮件服务，不再连接 SMTP'
			: view.enabled
				? '已启用但配置不完整'
				: '未启用（仍按原 SMTP 链路，当前禁发）',
	]
	lines.push(
		view.broker_ready ? 'HTTPS 出网代理：已部署' : 'HTTPS 出网代理：未部署（需运维开启 mail 用途）'
	)
	const httpsAllowed = view.delivery_enabled || view.https_permitted === true
	lines.push(
		httpsAllowed
			? '部署允许 HTTPS 发信：是（启用并填好 Key 和域名后会真实发出；旧 SMTP 出口仍关闭）'
			: '部署允许 HTTPS 发信：否（禁发模式，不会真实发出任何邮件）'
	)
	if (view.ready && view.broker_ready && httpsAllowed) lines.push('当前状态：会真实发出邮件')
	return lines
}

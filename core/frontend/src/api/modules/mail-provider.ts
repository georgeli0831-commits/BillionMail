// Okwhip modification, 2026-12-01: HTTPS email provider settings. The API key
// is write-only; reads report has_api_key only. No endpoint sends mail.
import { instance } from '@/api'

export interface MailSenderIdentity {
	email: string
	display_name: string
	reply_to: string
	reply_confirmed: boolean
}

export interface MailProviderSettings {
	enabled: boolean
	provider: string
	endpoint: string
	has_api_key: boolean
	domains: string[]
	sender_identities?: MailSenderIdentity[]
	default_sender_email?: string
	postal_address?: string
	ready: boolean
	broker_ready: boolean
	delivery_enabled: boolean
	/** Deployment ceiling for this HTTPS provider only (SMTP stays off). */
	https_permitted?: boolean
	updated_at: number
}

export interface MailProviderSave {
	enabled: boolean
	api_key?: string
	clear_api_key?: boolean
	domains: string[]
	sender_identities?: MailSenderIdentity[]
	default_sender_email?: string
	postal_address?: string
	password: string
}

export const getMailProviderSettings = () =>
	instance.get<MailProviderSettings, MailProviderSettings>('/okwhip/mail/provider/settings')

export const saveMailProviderSettings = (payload: MailProviderSave) =>
	instance.post<MailProviderSettings, MailProviderSettings>(
		'/okwhip/mail/provider/settings/save',
		payload,
		{
			headers: { 'X-Okwhip-Login': '1' },
			fetchOptions: { successMessage: true },
		}
	)

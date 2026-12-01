// Okwhip modification, 2026-12-01: optional sign-in settings form. The Google
// client secret is write-only: an empty field keeps the stored secret.
import type { SsoSettings, SsoSettingsSave } from '@/api/modules/okwhip-auth'

export interface SsoForm {
	googleEnabled: boolean
	googleClientId: string
	googleSecret: string
	clearGoogleSecret: boolean
	accessEnabled: boolean
	accessTeamDomain: string
	accessAud: string
	allowedEmails: string
}

export const emptySsoForm = (): SsoForm => ({
	googleEnabled: false,
	googleClientId: '',
	googleSecret: '',
	clearGoogleSecret: false,
	accessEnabled: false,
	accessTeamDomain: '',
	accessAud: '',
	allowedEmails: '',
})

/** Fills the form from a read; the secret field always starts empty. */
export const formFromSettings = (view: SsoSettings): SsoForm => ({
	googleEnabled: view.google.source === 'saved' && view.google.enabled,
	googleClientId: view.google.source === 'saved' ? view.google.client_id : '',
	googleSecret: '',
	clearGoogleSecret: false,
	accessEnabled: view.access.source === 'saved' && view.access.enabled,
	accessTeamDomain: view.access.source === 'saved' ? view.access.team_domain : '',
	accessAud: view.access.source === 'saved' ? view.access.aud : '',
	allowedEmails: (view.allowed_emails || []).join('\n'),
})

export const allowedList = (text: string): string[] =>
	text
		.split(/[\n,，;；\s]+/)
		.map(item => item.trim().toLowerCase())
		.filter(Boolean)

export function savePayload(form: SsoForm, password: string): SsoSettingsSave {
	const payload: SsoSettingsSave = {
		google_enabled: form.googleEnabled,
		google_client_id: form.googleClientId.trim(),
		access_enabled: form.accessEnabled,
		access_team_domain: form.accessTeamDomain.trim().toLowerCase(),
		access_aud: form.accessAud.trim().toLowerCase(),
		allowed_emails: allowedList(form.allowedEmails),
		password,
	}
	const secret = form.googleSecret.trim()
	if (secret) payload.google_client_secret = secret
	if (form.clearGoogleSecret && !secret) payload.clear_google_secret = true
	return payload
}

export const sourceText = (source: string, available: boolean) => {
	if (source === 'deployment')
		return available ? '由部署配置提供，已启用' : '部署配置不完整，未启用'
	if (source === 'saved') return available ? '已保存并启用' : '已保存，未启用'
	return '尚未配置'
}

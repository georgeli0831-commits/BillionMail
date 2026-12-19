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
	perProvider: boolean
	googleEmail: string
	accessEmail: string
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
	perProvider: false,
	googleEmail: '',
	accessEmail: '',
	allowedEmails: '',
})

const emailPattern =
	/^[a-z0-9._%+-]{1,64}@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/
const validAddress = (value: string) => value.length <= 254 && emailPattern.test(value)

function readAllowed(entries: string[] | null) {
	const fields = { perProvider: false, googleEmail: '', accessEmail: '', allowedEmails: '' }
	if (entries === null) return fields
	if (!Array.isArray(entries)) throw new Error('Invalid login policy')
	if (!entries.some(entry => entry.includes(':'))) {
		fields.allowedEmails = entries.join('\n')
		return fields
	}
	// Refuse ambiguous saved policies instead of silently dropping a restriction.
	fields.perProvider = true
	for (const entry of entries) {
		const [provider, email, extra] = entry.toLowerCase().split(':')
		if (!email || extra !== undefined || !validAddress(email))
			throw new Error('Invalid provider email')
		if (provider === 'google' && !fields.googleEmail) fields.googleEmail = email
		else if (provider === 'cloudflare_access' && !fields.accessEmail) fields.accessEmail = email
		else throw new Error('Invalid provider policy')
	}
	return fields
}

/** Fills the form from a read; the secret field always starts empty. */
export const formFromSettings = (view: SsoSettings): SsoForm => ({
	googleEnabled: view.google.source === 'saved' && view.google.enabled,
	googleClientId: view.google.source === 'saved' ? view.google.client_id : '',
	googleSecret: '',
	clearGoogleSecret: false,
	accessEnabled: view.access.source === 'saved' && view.access.enabled,
	accessTeamDomain: view.access.source === 'saved' ? view.access.team_domain : '',
	accessAud: view.access.source === 'saved' ? view.access.aud : '',
	...readAllowed(view.allowed_emails),
})

export const allowedList = (text: string): string[] =>
	text
		.split(/[\n,，;；\s]+/)
		.map(item => item.trim().toLowerCase())
		.filter(Boolean)

export function policyError(form: SsoForm): string {
	if (!form.perProvider)
		return form.allowedEmails.includes(':') ? '共用名单只能填写邮箱或 @域名。' : ''
	const google = form.googleEmail.trim().toLowerCase()
	const access = form.accessEmail.trim().toLowerCase()
	if (!google && !access) return '请至少指定一个登录邮箱。留空的一方将拒绝登录。'
	if (google && !validAddress(google)) return '请为 Google 填写一个完整邮箱。'
	if (access && !validAddress(access)) return '请为 Cloudflare Access 填写一个完整邮箱。'
	return ''
}

export function savePayload(form: SsoForm, password: string): SsoSettingsSave {
	const error = policyError(form)
	if (error) throw new Error(error)
	const allowed = form.perProvider
		? [
				form.googleEmail.trim() && 'google:' + form.googleEmail.trim().toLowerCase(),
				form.accessEmail.trim() && 'cloudflare_access:' + form.accessEmail.trim().toLowerCase(),
			].filter(Boolean)
		: allowedList(form.allowedEmails)
	const payload: SsoSettingsSave = {
		google_enabled: form.googleEnabled,
		google_client_id: form.googleClientId.trim(),
		access_enabled: form.accessEnabled,
		access_team_domain: form.accessTeamDomain.trim().toLowerCase(),
		access_aud: form.accessAud.trim().toLowerCase(),
		allowed_emails: allowed,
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

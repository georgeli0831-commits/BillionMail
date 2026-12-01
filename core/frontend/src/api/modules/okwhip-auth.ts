// Okwhip modification, 2026-11-30: optional Google / Cloudflare Access entry
// points that end in the same account session as password login.
import { instance } from '@/api'

export interface SignInMethods {
	password: boolean
	google: boolean
	access: boolean
}

export interface BoundIdentity {
	provider: 'google' | 'cloudflare_access'
	email: string
	created_at: number
	last_login_at: number
}

// Session-issuing endpoints require this header; a cross-site form cannot send it.
const signIn = { headers: { 'X-Okwhip-Login': '1' } }

export const getSignInMethods = () =>
	instance.get<SignInMethods, SignInMethods>('/okwhip/auth/methods')

export const startGoogleSignIn = () =>
	instance.post<{ url: string }, { url: string }>('/okwhip/auth/google/start', {}, signIn)

export const exchangeSignInTicket = (ticket: string) =>
	instance.post('/okwhip/auth/exchange', { ticket }, signIn)

// Cloudflare Access is reached only by top-level navigation to this path,
// which is the one path the Access application protects.
export const accessSignInPath = '/api/okwhip/auth/cf/login'

export interface AccountSignIn {
	email: string
	methods: SignInMethods
	identities: BoundIdentity[]
}

export const getBoundIdentities = () =>
	instance.get<AccountSignIn, AccountSignIn>('/okwhip/auth/identities')

/** Finishes a bind with the current session after the provider round trip. */
export const commitBind = (ticket: string) =>
	instance.post(
		'/okwhip/auth/bind/commit',
		{ ticket },
		{ ...signIn, fetchOptions: { successMessage: true } }
	)

/** Sets this account's own login email; the current password is re-checked. */
export const setLoginEmail = (email: string, password: string) =>
	instance.post<{ email: string }, { email: string }>(
		'/okwhip/auth/email',
		{ email, password },
		{ ...signIn, fetchOptions: { successMessage: true } }
	)

// Binding or removing a persistent sign-in identity re-checks the current password.
export const startGoogleBind = (password: string) =>
	instance.post<{ url: string }, { url: string }>('/okwhip/auth/google/bind', { password }, signIn)

export const prepareAccessBind = (password: string) =>
	instance.post<{ url: string }, { url: string }>(
		'/okwhip/auth/access/prepare',
		{ password },
		signIn
	)

export const unbindIdentity = (provider: BoundIdentity['provider'], password: string) =>
	instance.post(
		'/okwhip/auth/unbind',
		{ provider, password },
		{ ...signIn, fetchOptions: { successMessage: true } }
	)

// Okwhip modification, 2026-12-01: owner-managed optional sign-in settings.
// The Google client secret is write-only: reads report has_secret only.
export interface SsoSettings {
	google: {
		source: 'none' | 'saved' | 'deployment'
		enabled: boolean
		client_id: string
		has_secret: boolean
		redirect_url: string
		available: boolean
	}
	access: {
		source: 'none' | 'saved' | 'deployment'
		enabled: boolean
		team_domain: string
		aud: string
		login_path: string
		available: boolean
	}
	allowed_emails: string[]
	public_url: string
	updated_at: number
}

export interface SsoSettingsSave {
	google_enabled: boolean
	google_client_id: string
	google_client_secret?: string
	clear_google_secret?: boolean
	access_enabled: boolean
	access_team_domain: string
	access_aud: string
	allowed_emails: string[]
	password: string
}

export const getSsoSettings = () => instance.get<SsoSettings, SsoSettings>('/okwhip/auth/settings')

export const saveSsoSettings = (payload: SsoSettingsSave) =>
	instance.post<SsoSettings, SsoSettings>('/okwhip/auth/settings/save', payload, {
		...signIn,
		fetchOptions: { successMessage: true },
	})

type TicketHolder = { __okwhipSsoTicket?: string; __okwhipBindTicket?: string }

/** Single-use ticket captured and removed from the address bar by index.html. */
export const takeSignInTicket = (): string => {
	const holder = window as unknown as TicketHolder
	const ticket = holder.__okwhipSsoTicket || ''
	delete holder.__okwhipSsoTicket
	return ticket
}

export const takeBindTicket = (): string => {
	const holder = window as unknown as TicketHolder
	const ticket = holder.__okwhipBindTicket || ''
	delete holder.__okwhipBindTicket
	return ticket
}

export const signInErrorText = (code: string | null): string => {
	switch (code) {
		case null:
		case '':
			return ''
		case 'not_bound':
			return '该第三方身份尚未绑定到后台账号。请先用账号密码登录，在“设置 → 账号安全”中绑定。'
		case 'disabled':
			return '该登录方式尚未配置。'
		case 'session':
			return '绑定须由发起绑定的同一管理员账号在同一浏览器完成。'
		case 'already_bound':
			return '该第三方身份已绑定其他账号，或本账号已绑定同类身份。'
		case 'not_allowed':
			return '该第三方身份不在“允许登录的身份”名单中。'
		default:
			return '第三方登录未完成或已过期，请重试。'
	}
}

/**
 * Ends the shared workspace session using only the session cookie, so a stale
 * Bearer token (rotated by another tab) cannot block sign-out.
 * 'disabled' means the mode is off (404) and the original logout applies;
 * 'failed' means the server could not confirm revocation.
 */
export const logoutWorkspaceSession = async (): Promise<'ok' | 'disabled' | 'failed'> => {
	try {
		const response = await fetch('/api/okwhip/auth/workspace/logout', {
			method: 'POST',
			credentials: 'same-origin',
			headers: { 'Content-Type': 'application/json', 'X-Okwhip-Login': '1' },
			body: '{}',
		})
		if (response.status === 404) return 'disabled'
		if (!response.ok) return 'failed'
		const body = await response.json()
		return body && body.success === true && body.data && body.data.logged_out === true
			? 'ok'
			: 'failed'
	} catch {
		return 'failed'
	}
}

export interface RestoredSession {
	token: string
	refreshToken: string
	ttl: number
}

/**
 * Restores the shared workspace session (production single password sign-in)
 * without the axios interceptors, so a 401 never navigates or shows an error.
 */
export const restoreWorkspaceSession = async (): Promise<RestoredSession | null> => {
	try {
		const response = await fetch('/api/okwhip/auth/workspace/restore', {
			method: 'POST',
			credentials: 'same-origin',
			headers: { 'Content-Type': 'application/json', 'X-Okwhip-Login': '1' },
			body: '{}',
		})
		if (!response.ok) return null
		const body = await response.json()
		const data = body && body.success === true && body.code === 0 ? body.data : null
		return data && typeof data.token === 'string' && data.token && typeof data.ttl === 'number'
			? data
			: null
	} catch {
		return null
	}
}

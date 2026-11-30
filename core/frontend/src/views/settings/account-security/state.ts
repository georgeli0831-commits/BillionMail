// Okwhip modification, 2026-11-30: account-security load state. A failed read
// is shown as a retryable error, never as "not set" / "not configured".
import type { AccountSignIn, BoundIdentity, SignInMethods } from '@/api/modules/okwhip-auth'

export interface SecurityState {
	loading: boolean
	/** At least one read has succeeded; actions depend on that data. */
	loaded: boolean
	/** The most recent read failed. Earlier successful data is kept. */
	loadError: boolean
	methods: SignInMethods
	identities: BoundIdentity[]
	email: string
}

export const initialSecurityState = (): SecurityState => ({
	loading: true,
	loaded: false,
	loadError: false,
	methods: { password: true, google: false, access: false },
	identities: [],
	email: '',
})

const providers = new Set(['google', 'cloudflare_access'])

function validResponse(data: unknown): data is AccountSignIn {
	if (data === null || typeof data !== 'object') return false
	const value = data as Record<string, unknown>
	const methods = value.methods as Record<string, unknown> | null | undefined
	return (
		methods !== null &&
		typeof methods === 'object' &&
		typeof methods.google === 'boolean' &&
		typeof methods.access === 'boolean' &&
		(value.email === undefined || value.email === null || typeof value.email === 'string') &&
		(value.identities === undefined ||
			value.identities === null ||
			(Array.isArray(value.identities) &&
				value.identities.every(
					item =>
						item !== null &&
						typeof item === 'object' &&
						providers.has((item as BoundIdentity).provider)
				)))
	)
}

/** Reads identities into state. Resolves true on success; never rejects. */
export async function loadSecurity(
	state: SecurityState,
	read: () => Promise<unknown>
): Promise<boolean> {
	state.loading = true
	try {
		const data = await read()
		if (!validResponse(data)) throw new Error('invalid')
		state.methods = { password: true, google: data.methods.google, access: data.methods.access }
		state.identities = data.identities || []
		state.email = (data.email || '').toLowerCase()
		state.loaded = true
		state.loadError = false
		return true
	} catch {
		state.loadError = true
		return false
	} finally {
		state.loading = false
	}
}

export const loadErrorText = (state: SecurityState) =>
	state.loaded
		? '刷新账号安全信息失败，下面显示的是上次读取的结果。请重试。'
		: '读取账号安全信息失败，暂时无法确认登录邮箱和第三方登录状态。请重试。'

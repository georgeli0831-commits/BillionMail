// The destination is trusted build configuration, never a query/referrer value.
export function resolveAdminReturnUrl(value: unknown, localPreview = false): string {
	if (typeof value !== 'string' || !value) return ''
	if (Array.from(value).some(char => char.charCodeAt(0) <= 32 || char.charCodeAt(0) === 127))
		return ''
	try {
		const url = new URL(value)
		if (
			url.username ||
			url.password ||
			url.search ||
			url.hash ||
			url.pathname !== '/admin/overview'
		)
			return ''
		const secure = url.protocol === 'https:' && Boolean(url.hostname)
		const local = localPreview && url.origin === 'http://127.0.0.1:4350'
		return secure || local ? url.href : ''
	} catch {
		return ''
	}
}

const RETURN_PATH = /^\/admin(?:\/[A-Za-z0-9_-]+)*\/?$/

// return_to from the N2O admin is only a path under /admin, joined to the
// origin of the build-time admin URL. Any other value is ignored.
export function resolveAdminReturnTarget(base: string, path: unknown): string {
	if (!base || typeof path !== 'string' || path.length > 200 || !RETURN_PATH.test(path)) return ''
	try {
		return new URL(base).origin + path
	} catch {
		return ''
	}
}

// Only a same-console route may resume after sign-in. The caller also checks
// that the route is registered; root/login must never become redirect loops.
export function resolveConsoleReturnPath(value: unknown): string {
	if (
		typeof value !== 'string' ||
		!value.startsWith('/') ||
		value.startsWith('//') ||
		value.length > 1000
	)
		return ''
	if (
		Array.from(value).some(char => char.charCodeAt(0) <= 32 || char.charCodeAt(0) === 127) ||
		value.includes('\\')
	)
		return ''
	try {
		const url = new URL(value, 'https://console.invalid')
		if (
			url.origin !== 'https://console.invalid' ||
			url.pathname === '/' ||
			/^\/login\/*$/i.test(url.pathname)
		)
			return ''
		return url.pathname + url.search + url.hash
	} catch {
		return ''
	}
}

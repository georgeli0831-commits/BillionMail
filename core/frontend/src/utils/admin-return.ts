// The destination is trusted build configuration, never a query/referrer value.
export function resolveAdminReturnUrl(value: unknown, localPreview = false): string {
	if (typeof value !== 'string' || !value) return ''
	if (Array.from(value).some(char => char.charCodeAt(0) <= 32 || char.charCodeAt(0) === 127)) return ''
	try {
		const url = new URL(value)
		if (url.username || url.password || url.search || url.hash || url.pathname !== '/admin/overview') return ''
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

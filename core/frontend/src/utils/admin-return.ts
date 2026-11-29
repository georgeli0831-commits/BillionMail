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

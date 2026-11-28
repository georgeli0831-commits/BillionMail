// Runtime capabilities are strict booleans. Older/off servers expose no warning.
export function oneClickEnabled(data: unknown): boolean {
	return typeof data === 'object' && data !== null &&
		'okwhip_u2_enabled' in data && data.okwhip_u2_enabled === true
}

// This is an authoring hint, not a rewrite or send gate. Ignore comments,
// non-rendered content and explicitly hidden elements before inspecting links.
export function hasVisibleUnsubscribeLink(html: string): boolean {
	let visible = html.replace(/<!--[\s\S]*?-->/g, '')
	visible = visible.replace(/<(script|style|template|head)\b[^>]*>[\s\S]*?<\/\1\s*>/gi, '')
	const hidden = /<([a-z][\w:-]*)\b[^>]*(?:\shidden(?=\s|=|>)|\sstyle\s*=\s*["'][^"']*(?:display\s*:\s*none|visibility\s*:\s*hidden)[^"']*["'])[^>]*>[\s\S]*?<\/\1\s*>/gi
	let previous = ''
	while (visible !== previous) {
		previous = visible
		visible = visible.replace(hidden, '')
	}
	const links = visible.matchAll(/<a(?=\s|>)([^>]*)>([\s\S]*?)<\/a\s*>/gi)
	for (const [, attributes, label] of links) {
		const parsed = parseLinkAttributes(attributes)
		if (parsed === null) continue
		const href = parsed.get('href') ?? ''
		const hasURL = /^\s*(?:{{\s*UnsubscribeURL\s+\.\s*}}|__UNSUBSCRIBE_URL__)\s*$/.test(href)
		const text = visibleLabelText(label)
		if (hasURL && text) return true
	}
	return false
}

export function showUnsubscribeWarning(enabled: boolean, templateId: number | null | undefined, html: string): boolean {
	return enabled && typeof templateId === 'number' && templateId > 0 && !hasVisibleUnsubscribeLink(html)
}

// Consume complete attribute values, so data-href and href-looking title text
// cannot impersonate the real attribute. Browsers retain the first duplicate.
function parseLinkAttributes(source: string): Map<string, string> | null {
	const attributes = new Map<string, string>()
	const token = /([^\s"'<>/=`]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/y
	let position = 0
	while (position < source.length) {
		const whitespace = source.slice(position).match(/^\s+/)?.[0] ?? ''
		position += whitespace.length
		if (position === source.length) break
		if (position > 0 && whitespace === '') return null
		token.lastIndex = position
		const match = token.exec(source)
		if (match === null) return null
		const name = match[1].toLowerCase()
		if (!attributes.has(name)) attributes.set(name, match[2] ?? match[3] ?? match[4] ?? '')
		position = token.lastIndex
	}
	return attributes
}

function visibleLabelText(label: string): string {
	const text = label.replace(/<[^>]*>/g, '')
		.replace(/&#(?:x([a-f\d]+)|(\d+));?/gi, (_entity, hex: string | undefined, decimal: string | undefined) => {
			const codePoint = Number.parseInt(hex ?? decimal ?? '', hex === undefined ? 10 : 16)
			if (!Number.isInteger(codePoint) || codePoint <= 0 || codePoint > 0x10ffff || codePoint >= 0xd800 && codePoint <= 0xdfff) return ''
			return String.fromCodePoint(codePoint)
		})
		.replace(/&([a-z][a-z\d]*);/gi, (_entity, name: string) => {
			const visibleEntities: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" }
			// Unrecognised named entities cannot prove a visible link label.
			return visibleEntities[name.toLowerCase()] ?? ''
		})
	return text.replace(/[\s\p{Cf}\p{Cc}]/gu, '')
}

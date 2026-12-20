export type Letter = { subject: string; body: string }
export type Field = 'contact' | 'company'
export const labels = { contact: '【联系人】', company: '【公司】' }

export function showFields(value: string) {
	return value.replace(
		/\{\{\s*(company|contact)\s*\}\}/gi,
		(_, key: string) => labels[key.toLowerCase() as Field]
	)
}

export function readFields(value: string) {
	return value.replaceAll(labels.contact, '{{contact}}').replaceAll(labels.company, '{{company}}')
}

export function incompleteFields(text: string) {
	return /\{\{|\}\}|【(?:联系|公司)|(?:联系人|公司)】/.test(text)
}

export function greeting(body: string) {
	const line = 'Dear {{contact}},'
	// Replace only a greeting on its own line. Keep the user's remaining
	// text even when the opening words are part of a full sentence.
	const trimmed = body.trimStart()
	const [first] = trimmed.split(/\r?\n/, 1)
	const isGreeting =
		/^(?:dear|hi|hello|hola|bonjour|olá|guten tag)(?:[ \t]+(?:\{\{\s*(?:contact|company)\s*\}\}(?: team)?|there))?[,，!！]?$/i.test(
			first.trim()
		) ||
		/^(?:\{\{contact\}\}，)?您好[！!]?$/.test(first.trim()) ||
		/^(?:Dear|Hi|Hello) +[\p{L}\p{M}'’.& -]{1,80}[,，]$/iu.test(first.trim())
	const rest = isGreeting ? trimmed.slice(first.length).replace(/^(?:[ \t]*\r?\n)+/, '') : body
	return line + '\n\n' + rest
}

// Read only text nodes from a detached template. Never attach, navigate to
// or render any of the source elements in the console's live document.
export function letterFromHTML(subject: string, html: string): Letter {
	if (!html || html.length > 1000000) throw new Error()
	const root = document.createElement('template')
	root.innerHTML = html
	const lines: string[] = []
	const block =
		/^(P|DIV|LI|H[1-6]|TR|UL|OL|TD|TH|BLOCKQUOTE|ADDRESS|SECTION|ARTICLE|HEADER|FOOTER|TABLE|PRE|HR)$/
	function read(node: Node, depth: number) {
		if (depth > 80) throw new Error()
		if (node.nodeType === 3) {
			lines.push((node.textContent || '').replace(/[\s\u00a0]+/g, ' '))
			return
		}
		if (node.nodeType !== 1) return
		const el = node as HTMLElement
		if (
			/^(SCRIPT|NOSCRIPT|STYLE|LINK|TEMPLATE|SELECT|FORM|OBJECT|IFRAME|SVG|MATH|TITLE|BUTTON|AUDIO|VIDEO|HEAD|TEXTAREA)$/i.test(
				el.tagName
			) ||
			el.namespaceURI !== 'http://www.w3.org/1999/xhtml' ||
			el.hidden ||
			el.getAttribute('aria-hidden') === 'true' ||
			/(?:display\s*:\s*none|visibility\s*:\s*hidden|mso-hide\s*:\s*all)/i.test(
				el.getAttribute('style') || ''
			)
		)
			return
		if (el.tagName === 'BR') {
			lines.push('\n')
			return
		}
		const section = block.test(el.tagName)
		if (section) lines.push('\n')
		for (const child of el.childNodes) read(child, depth + 1)
		if (section) lines.push('\n')
	}
	for (const node of root.content.childNodes) read(node, 0)
	const body = readFields(
		lines
			.join('')
			.replace(/[ \t]*\n[ \t]*/g, '\n')
			.replace(/\n{3,}/g, '\n\n')
			.trim()
	)
	const title = readFields(subject.trim())
	if (
		!body ||
		/[\r\n]/.test(title) ||
		Array.from(title).length > 160 ||
		new TextEncoder().encode(body).length > 32000
	)
		throw new Error()
	return { subject: title, body }
}

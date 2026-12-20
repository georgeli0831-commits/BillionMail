// Never put imported HTML in the console DOM. The frame always starts with
// trusted, constant markup. No template script, request, popup or form is needed.
export const frameShell = `<!doctype html><html><head>
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<meta name="referrer" content="no-referrer">
<style>
html { background:#fff; color:#222; overflow-wrap:anywhere; font:16px/1.6 system-ui,sans-serif; }
body { box-sizing:border-box; padding:12px; margin:0; min-height:95vh; outline:none; }
body[contenteditable=true]:empty:before { content:"点这里开始写邮件，也可以先插入称呼"; color:#737b86; pointer-events:none }
img { background:#eef1f4; font-size:12px; color:#495463; }
table, img { max-width:100% !important }
a { color:#14763e; text-decoration:underline }
</style></head><body></body></html>`

const elements = new Set(
	(
		'head title style body header footer main article section address div p pre blockquote br hr ' +
		'h1 h2 h3 h4 h5 h6 strong em b i u strike s sub sup small mark span font center code a img ' +
		'table thead tbody tfoot tr td th caption col colgroup ol ul li dl dd dt figure figcaption'
	).split(' ')
)
const attributes = new Set(
	(
		'lang dir style class id role title alt width height border align valign bgcolor color cellpadding ' +
		'cellspacing colspan rowspan face size type start aria-label aria-hidden'
	).split(' ')
)
const marker = 'data-visual-resource'

/** Only copy ordinary email layout nodes to the sandbox. Links and image
 * sources stay in memory until export. Do not fetch customer tracking pixels. */
export function openMail(source: string, frame: Document) {
	const inert = document.implementation.createHTMLDocument('')
	inert.documentElement.innerHTML = source
	const resources: [string, string][] = []
	let omitted = false
	const strip = (item: Element, restoring = false) => {
		for (const attribute of Array.from(item.attributes)) {
			const name = attribute.name
			const value = attribute.value.trim()
			if (attributes.has(name)) continue
			item.removeAttribute(name)
			if (restoring) {
				const original = name === marker && resources[Number(value)]
				if (original) item.setAttribute(original[0], original[1])
			} else if (
				((item.localName === 'a' && name === 'href') ||
					(item.localName === 'img' && name === 'src')) &&
				/^(?:https?:\/\/|mailto:|tel:|cid:|#|\/|\{\{)/i.test(value)
			) {
				item.setAttribute(marker, String(resources.push([name, value]) - 1))
			} else omitted = true
		}
	}
	const clean = (root: Element, restoring = false) => {
		for (const item of Array.from(root.querySelectorAll('*'))) {
			if (item.namespaceURI !== 'http://www.w3.org/1999/xhtml' || !elements.has(item.localName)) {
				// Preserve viewport and encoding on export, never a refresh.
				if (
					item.localName === 'meta' &&
					(item.hasAttribute('charset') || item.getAttribute('name') === 'viewport') &&
					!item.hasAttribute('http-equiv')
				)
					continue
				item.remove()
				omitted = true
			} else strip(item, restoring)
		}
	}
	strip(inert.documentElement)
	clean(inert.documentElement)
	// The head remains inert. Only styles are copied, under the frame CSP.
	frame.head.querySelectorAll('[data-mail-style]').forEach(node => node.remove())
	for (const rule of inert.head.querySelectorAll('style')) {
		const node = frame.createElement('style')
		node.dataset.mailStyle = '1'
		node.textContent = rule.textContent
		frame.head.append(node)
	}
	for (const attr of Array.from(frame.body.attributes)) frame.body.removeAttribute(attr.name)
	for (const attr of Array.from(inert.body.attributes))
		frame.body.setAttribute(attr.name, attr.value)
	frame.body.replaceChildren(
		...Array.from(inert.body.childNodes, node => frame.importNode(node, true))
	)

	return {
		omitted,
		serialize() {
			// Serialize a detached copy, never replace nodes under the caret.
			inert.body.replaceChildren(
				...Array.from(frame.body.childNodes, node => inert.importNode(node, true))
			)
			clean(inert.body, true)
			if (!/<(?:html|head|body)\b/i.test(source)) return inert.body.innerHTML
			return (
				(/<!doctype\s+html/i.test(source) ? '<!DOCTYPE html>\n' : '') +
				inert.documentElement.outerHTML
			)
		},
	}
}

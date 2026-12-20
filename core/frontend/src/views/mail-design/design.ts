export type Kind =
	| 'letter'
	| 'heading'
	| 'text'
	| 'image'
	| 'gif'
	| 'video'
	| 'whatsapp'
	| 'button'
	| 'divider'
export type Block = { kind: Kind; text?: string; src?: string; href?: string }
export const colors = { forest: '#126347', navy: '#234675', clay: '#994321' }
export type MailDesign = { theme: keyof typeof colors; blocks: Block[] }
export type Layout = { subject: string; body: string; design: MailDesign }
export const kinds: Record<Kind, string> = {
	letter: '邮件正文',
	heading: '大标题',
	text: '文字',
	image: '图片',
	gif: '动图',
	video: '视频',
	whatsapp: 'WhatsApp',
	button: '链接按钮',
	divider: '分隔线',
}
export const imageBudget = 240 * 1024
const fixed = (value: string) => !/\{\{|\}\}|【联系人】|【公司】/.test(value)
const printable = (s: string) => !/[\p{C}\p{Zl}\p{Zp}]/u.test(s)
const record = (v: unknown): v is Record<string, unknown> =>
	!!v && typeof v === 'object' && !Array.isArray(v)
export function publicLink(input: unknown): boolean {
	if (
		typeof input !== 'string' ||
		input.length > 1024 ||
		!input.startsWith('https://') ||
		/[^\x21-\x7e]|[<>"\x60{}|^\\]/.test(input)
	)
		return false
	const host = input.slice(8).split(/[/?#]/)[0]
	if (
		host.length > 253 ||
		!/^([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/i.test(host) ||
		/\.(localhost|local|lan|internal|invalid|test|onion|home|corp|localdomain|arpa)$/i.test(host)
	)
		return false
	try {
		const decoded = decodeURIComponent(input)
		return (
			fixed(decoded) &&
			printable(decoded) &&
			!decoded.includes('\\') &&
			new URL(input).hostname === host.toLowerCase()
		)
	} catch {
		return false
	}
}
export function whatsApp(number: string, text: string) {
	const digits = number
		.trim()
		.replace(/^\+/, '')
		.replace(/[ ()-]/g, '')
	if (!/^[1-9][0-9]{7,14}$/.test(digits)) return ''
	try {
		return (
			'https://wa.me/' + digits + (text.trim() ? '?text=' + encodeURIComponent(text.trim()) : '')
		)
	} catch {
		return ''
	}
}
export function chatLink(s: unknown): s is string {
	return (
		typeof s === 'string' &&
		publicLink(s) &&
		/^https:\/\/wa\.me\/[1-9][0-9]{7,14}(\?text=[A-Za-z0-9_.!~*'()%-]+)?$/.test(s)
	)
}
export function inlineSize(src?: string) {
	if (!src?.startsWith('data:')) return 0
	const s = src.slice(src.indexOf(',') + 1)
	return (s.length * 3) / 4 - (s.endsWith('==') ? 2 : s.endsWith('=') ? 1 : 0)
}
export function picture(src: unknown, animated = false): src is string {
	if (publicLink(src)) return true
	if (
		typeof src !== 'string' ||
		src.length > (imageBudget * 4) / 3 + 32 ||
		!/^data:image\/(?:png|gif|jpeg);base64,[A-Za-z0-9+/]+={0,2}$/.test(src)
	)
		return false
	if (animated && !src.startsWith('data:image/gif;')) return false
	const data = src.substring(src.indexOf(',') + 1)
	if (data.length % 4 !== 0 || inlineSize(src) > imageBudget) return false
	try {
		const bytes = atob(data.substring(0, 16))
		return src.startsWith('data:image/gif;')
			? /^GIF8[79]a/.test(bytes)
			: src.startsWith('data:image/jpeg;')
				? bytes.startsWith('\xff\xd8\xff')
				: bytes.startsWith('\x89PNG\r\n\x1a\n')
	} catch {
		return false
	}
}
export function blockIssue(b: Block) {
	if (!Object.hasOwn(kinds, b.kind)) return '请更换这个模块'
	const keys = ['kind']
	if (!['letter', 'divider'].includes(b.kind)) {
		keys.push('text')
		if (typeof b.text !== 'string' || !b.text.trim()) return '请补充文字'
		if (!fixed(b.text)) return '请在邮件正文或邮件标题中插入联系人和公司'
		if (
			Array.from(b.text).length > (b.kind === 'text' ? 1000 : 120) ||
			!printable(b.kind === 'text' ? b.text.replaceAll('\n', '') : b.text)
		)
			return '请检查文字长度和换行'
	}
	if (['image', 'gif', 'video'].includes(b.kind)) {
		keys.push('src')
		if (!picture(b.src, b.kind === 'gif'))
			return b.kind === 'video' ? '请选择视频封面' : '请选择图片或填写公开图片网址'
	}
	if (['whatsapp', 'button', 'video'].includes(b.kind)) {
		keys.push('href')
		if (b.kind === 'whatsapp' && !chatLink(b.href))
			return '请填写含国家区号的 WhatsApp 号码，检查问候语'
		if (!publicLink(b.href))
			return b.kind === 'video' ? '请填写视频播放网址' : '请填写以 https:// 开头的公开网址'
	}
	if (Object.keys(b).some(k => !keys.includes(k))) return '请重新添加这个模块'
	return ''
}
export function validDesign(v: unknown): v is MailDesign {
	if (
		!record(v) ||
		Object.keys(v).length !== 2 ||
		typeof v.theme !== 'string' ||
		!Object.hasOwn(colors, v.theme) ||
		!Array.isArray(v.blocks) ||
		!v.blocks.length ||
		v.blocks.length > 16
	)
		return false
	let size = 0,
		count = 0
	for (const b of v.blocks) {
		if (!record(b) || typeof b.kind !== 'string' || blockIssue(b as Block)) return false
		if (b.kind === 'letter') count++
		size += inlineSize((b as Block).src)
	}
	return count === 1 && size <= imageBudget
}
export function sameDesign(a: unknown, b: unknown) {
	if (a === undefined && b === undefined) return true
	if (
		!validDesign(a) ||
		!validDesign(b) ||
		a.theme !== b.theme ||
		a.blocks.length !== b.blocks.length
	)
		return false
	return a.blocks.every((v, i) => {
		const w = b.blocks[i]
		return v.kind === w.kind && v.text === w.text && v.src === w.src && v.href === w.href
	})
}
const escape = (s: string) =>
	s
		.replaceAll('&', '&amp;')
		.replaceAll('<', '&lt;')
		.replaceAll('>', '&gt;')
		.replaceAll('"', '&quot;')
		.replaceAll("'", '&#39;')
const marker = '<!--okwhip-layout-1-->'
// The standard HTML copy is for the template library. Amanda only consumes the
// independently validated blocks, never user HTML or browser DOM.
export function htmlCopy({ design, body }: Layout) {
	if (!validDesign(design)) throw new Error('请检查图文排版')
	const theme = colors[design.theme]
	const rows = design.blocks.map(b => {
		const text = escape(b.kind === 'letter' ? body : b.text || '').replaceAll('\n', '<br>')
		const url = escape(b.href || '')
		const link =
			'<a href="' +
			url +
			'" style="display:inline-block;text-decoration:none;padding:12px 20px;border-radius:6px;color:#fff;background:' +
			(b.kind === 'whatsapp' ? '#13764e' : theme) +
			'">' +
			text +
			'</a>'
		const img =
			'<img alt="' +
			text +
			'" src="' +
			escape(b.src || '') +
			'" style="width:100%;max-width:552px;display:block;height:auto" width="552">'
		const content =
			b.kind === 'divider'
				? '<hr>'
				: b.kind === 'heading'
					? '<strong style="font-size:24px;color:' + theme + '">' + text + '</strong>'
					: b.kind === 'video'
						? '<a href="' + url + '">' + img + '</a><br>' + link
						: b.src
							? img
							: b.href
								? link
								: text
		return (
			'<tr><td style="padding:10px 24px;font:16px/1.55 Arial,sans-serif;color:#203339">' +
			content +
			'</td></tr>'
		)
	})
	return (
		marker +
		'<table role="presentation" width="100%" align="center" style="max-width:600px;background:white" cellspacing="0" cellpadding="0">' +
		rows.join('') +
		'</table>'
	)
}
export function serialize(value: Layout) {
	const { design, body, subject } = value
	if (
		!body.trim() ||
		!subject.trim() ||
		/[\r\n]/.test(subject) ||
		Array.from(subject).length > 160 ||
		new TextEncoder().encode(body).length > 32000
	)
		throw new Error('请检查邮件标题和正文')
	return {
		subject,
		add_type: 1,
		html_content: htmlCopy(value),
		drag_data: JSON.stringify({ okwhip_layout: 1, body, design }),
	}
}
export function isDesignTemplate(row: unknown) {
	return (
		record(row) &&
		((typeof row.drag_data === 'string' && row.drag_data.startsWith('{"okwhip_layout":')) ||
			(typeof row.html_content === 'string' && row.html_content.startsWith(marker)))
	)
}
export function readTemplate(row: unknown): Layout | undefined {
	if (!record(row) || !isDesignTemplate(row)) return
	if (
		typeof row.drag_data === 'string' &&
		row.drag_data.length <= 560000 &&
		typeof row.subject === 'string'
	) {
		const raw = JSON.parse(row.drag_data)
		if (raw?.okwhip_layout === 1 && typeof raw.body === 'string' && validDesign(raw.design)) {
			const value = { subject: row.subject, body: raw.body, design: raw.design }
			if (serialize(value).html_content === row.html_content) return value
		}
	}
	throw new Error('这份排版不完整，请换一份模板')
}

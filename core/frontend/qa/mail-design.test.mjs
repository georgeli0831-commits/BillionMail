import assert from 'node:assert/strict'
import test from 'node:test'
import {
	serialize,
	readTemplate,
	isDesignTemplate,
	validDesign,
	chatLink,
	whatsApp,
	sameDesign,
	publicLink,
	picture,
	inlineSize,
} from '../src/views/mail-design/design.ts'
import { presets, photos, newBlock } from '../src/views/mail-design/library.ts'
import { personalizeText, personalizeSubject } from '../src/views/market/task/amanda.ts'

const recipient = { contact: 'Alice', company: 'Bridge' }
for (const preset of presets)
	test('design roundtrip, personalized subject and greeting: ' + preset.name, () => {
		const row = serialize(preset)
		const opened = readTemplate(JSON.parse(JSON.stringify(row)))
		assert.equal(opened.body, preset.body)
		assert.equal(opened.subject, preset.subject)
		assert.ok(sameDesign(opened.design, preset.design))
		assert.match(personalizeSubject(opened.subject, recipient, opened.body), /Bridge/)
		assert.match(personalizeText(opened.body, recipient), /^Dear Alice,/)
		assert.ok(photos.every(p => publicLink(p.src)))
		assert.ok(validDesign(opened.design))
	})
test('ordinary HTML never activates a rich layout, corrupted rich copies cannot downgrade silently', () => {
	const row = serialize(presets[1])
	assert.equal(readTemplate({ html_content: '<p>plain</p>', drag_data: '{}' }), undefined)
	for (const bad of [
		{ ...row, drag_data: '' },
		{ ...row, html_content: '<img src=x>' },
		{ ...row, drag_data: '{"okwhip_layout":0}' },
	]) {
		assert.ok(isDesignTemplate(bad))
		assert.throws(() => readTemplate(bad))
	}
})
test('template strings are always text; no arbitrary email attributes, URLs or extra body blocks', () => {
	const value = structuredClone(presets[1])
	value.body = '<script>bad()</script>'
	value.design.blocks[0].text = '<b>hello</b>'
	const html = serialize(value).html_content
	assert.doesNotMatch(html, /<script|<b>/)
	assert.match(html, /&lt;script&gt;/)
	for (const b of [
		{ kind: 'letter' },
		{ kind: 'heading', text: '{{company}}' },
		{ kind: 'image', src: 'file:///tmp/x', text: 'x' },
		{ kind: 'divider', onclick: 'x' },
		{ kind: 'button', href: 'http://example.com', text: 'x' },
		{ kind: 'whatsapp', href: 'https://example.com', text: 'x' },
		{ kind: '__proto__' },
	]) {
		assert.ok(!validDesign({ ...value.design, blocks: [{ kind: 'letter' }, b] }))
	}
	assert.equal(validDesign({ theme: 'navy', blocks: Array(17).fill({ kind: 'divider' }) }), false)
	assert.equal(validDesign({ theme: 'navy', blocks: [{ kind: 'divider' }] }), false)
	assert.equal(validDesign({ theme: 'toString', blocks: [{ kind: 'letter' }] }), false)
	assert.equal(
		validDesign({ theme: 'navy', blocks: [{ kind: 'letter' }, newBlock('video')] }),
		false
	)
})
test('international WhatsApp URL round trips exactly, not an automatic message', () => {
	const w = whatsApp('+1 (202) 555-0123', 'Sample & pricing? 你好')
	assert.equal(w, 'https://wa.me/12025550123?text=Sample%20%26%20pricing%3F%20%E4%BD%A0%E5%A5%BD')
	assert.equal(chatLink(w), true)
	assert.equal(whatsApp('01234567891', ''), '')
	assert.equal(whatsApp('', 'hello'), '')
	assert.equal(chatLink(w + '&to=12345678'), false)
	assert.equal(chatLink(w.replace('wa.me', 'wa.me.example.com')), false)
})
test('only public secure addresses and supported inline images', () => {
	for (const s of [
		'https://x',
		'https://example.com:443/',
		'https://u@example.com',
		'https://10.1.2.3/',
		'javascript:alert(1)',
		'http://example.com',
		'https://x.internal',
		'https://example.com/%0d',
		'https://example.com/?a=%7b%7bname%7d%7d',
		'https://example.com/%99',
		'https://example.com/%5c',
		'https://example.com/' + 'z'.repeat(1010),
	])
		assert.ok(!publicLink(s), s)
	const src = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=='
	assert.equal(inlineSize(src), 34)
	assert.ok(picture(src, true))
	assert.ok(!picture(src.replace('gif', 'svg+xml')))
	assert.ok(!picture(src.replace('gif', 'png')))
	const large = src.slice(0, -2) + 'A'.repeat(172800) + '=='
	const image = { kind: 'gif', src: large, text: 'Sample' }
	assert.ok(picture(large))
	assert.ok(!validDesign({ theme: 'forest', blocks: [{ kind: 'letter' }, image, image] }))
})

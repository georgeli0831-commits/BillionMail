import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
for (const name of [
	'index',
	'entry',
	'CompanyLookup',
	'CompanyPane',
	'Drafts',
	'IdentityEditor',
	'IdentityList',
	'PageNav',
	'Tasks',
	'Timeline',
]) {
	test(`WhatsApp ${name} compiles its actual Vue script and template`, async () => {
		const url = new URL(`../src/views/whatsapp/${name}.vue`, import.meta.url)
		const filename = fileURLToPath(url),
			source = await fs.readFile(url, 'utf8')
		const parsed = parse(source, { filename })
		assert.deepEqual(parsed.errors, [])
		const result = compileScript(parsed.descriptor, {
			id: `whatsapp-${name}`,
			inlineTemplate: true,
		})
		assert.ok(result.content.length > 100)
	})
}

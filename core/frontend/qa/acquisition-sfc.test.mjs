import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
for (const name of [
	'ChannelFilters',
	'ProvenanceRecord',
	'PublicContacts',
	'InputSnapshot',
	'ResearchHost',
	'RunSummary',
	'Conditions',
	'Results',
	'SearchForm',
	'index',
	'TransferDialog',
]) {
	test(`WhatsApp acquisition ${name} compiles its actual Vue script and template`, async () => {
		const url = new URL(`../src/views/whatsapp/acquisition/${name}.vue`, import.meta.url)
		const parsed = parse(await fs.readFile(url, 'utf8'), { filename: fileURLToPath(url) })
		assert.deepEqual(parsed.errors, [])
		const result = compileScript(parsed.descriptor, {
			id: `acquisition-${name}`,
			inlineTemplate: true,
		})
		assert.ok(result.content.length > 100)
	})
}

import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
for (const relative of [
	'outreach/sourcing/CompanyDetail',
	'outreach/sourcing/EvidenceList',
	'outreach/sourcing/imports',
	'outreach/sourcing/MappingEditor',
	'outreach/sourcing/ImportPreview',
	'outreach/mcp/index',
]) {
	test(`acquisition guarded shared ${relative} compiles its actual Vue template`, async () => {
		const url = new URL(`../src/views/${relative}.vue`, import.meta.url)
		const parsed = parse(await fs.readFile(url, 'utf8'), { filename: fileURLToPath(url) })
		assert.deepEqual(parsed.errors, [])
		const result = compileScript(parsed.descriptor, {
			id: `guarded-${relative}`,
			inlineTemplate: true,
		})
		assert.ok(result.content.length > 100)
	})
}

import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'

// U3b stays outside the U3a route/build until its own release. Compile each
// new component now, so route tree-shaking cannot hide a broken template.
for (const name of [
	'index',
	'RunSummary',
	'SearchResults',
	'ConditionEvidence',
	'ProviderStatus',
	'FilterSnapshot',
	'ExternalDiscovery',
	'DiscoveryResults',
]) {
	test(`research ${name} compiles its actual Vue script and template`, async () => {
		const url = new URL(`../src/views/ai-center/research/${name}.vue`, import.meta.url)
		const source = await fs.readFile(url, 'utf8'),
			filename = fileURLToPath(url)
		const parsed = parse(source, { filename })
		assert.deepEqual(parsed.errors, [])
		const script = compileScript(parsed.descriptor, {
			id: `research-${name}`,
			inlineTemplate: true,
		})
		assert.ok(script.content.length > 100)
	})
}

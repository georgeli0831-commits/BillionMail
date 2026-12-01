import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
for (const name of [
	'index',
	'VersionedStrategy',
	'CompanyPicker',
	'ModelStatus',
	'SourceInputs',
	'RunSummary',
	'Results',
	'ScoreCard',
	'FilterResult',
	'OutputDiagnostic',
	'OutputWarnings',
]) {
	test(`assessment ${name} compiles its actual Vue script and template`, async () => {
		const url = new URL(`../src/views/ai-center/assessment/${name}.vue`, import.meta.url)
		const parsed = parse(await fs.readFile(url, 'utf8'), { filename: fileURLToPath(url) })
		assert.deepEqual(parsed.errors, [])
		const script = compileScript(parsed.descriptor, {
			id: `assessment-${name}`,
			inlineTemplate: true,
		})
		assert.ok(script.content.length > 100)
	})
}

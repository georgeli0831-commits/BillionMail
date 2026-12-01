import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { aiOutputErrorLabels, aiOutputErrorText } from '../src/types/ai-output-diagnostics.ts'

test('diagnostic UI covers every closed backend reason without exposing model text', async () => {
	const backend = await fs.readFile(
		new URL('../../internal/service/okwhip/sourcingai/output_reason.go', import.meta.url),
		'utf8'
	)
	const codes = [...backend.matchAll(/OutputErrorReason\s*=\s*"([A-Z_]+)"/g)].map(item => item[1])
	assert.ok(codes.length > 0)
	assert.deepEqual(Object.keys(aiOutputErrorLabels).sort(), codes.sort())
	for (const code of codes) assert.ok(aiOutputErrorText(code).includes(`（${code}）`))
	for (const unsafe of ['synthetic-private-response', '__proto__', 'constructor', null, {}, 1]) {
		const text = aiOutputErrorText(unsafe)
		assert.equal(text.includes(String(unsafe)), false)
	}
})

test('old records without detail remain visible without encouraging blind batch retries', () => {
	for (const reason of ['', undefined]) {
		assert.match(aiOutputErrorText(reason), /未记录细分原因/)
		assert.match(aiOutputErrorText(reason), /单家公司/)
	}
})

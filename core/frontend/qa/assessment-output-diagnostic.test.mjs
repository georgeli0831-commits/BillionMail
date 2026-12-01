import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { aiOutputErrorLabels, aiOutputErrorText, safeAIOutputWarnings } from '../src/types/ai-output-diagnostics.ts'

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

test('partial warnings show only closed field and reason metadata', () => {
	const privateValue = 'synthetic-private-discarded-model-value'
	const visible = safeAIOutputWarnings([
		{ field: 'products', reason: 'FACT_VALUE_NOT_VERBATIM', value: privateValue, quote: privateValue, source_url: privateValue },
		{ field: privateValue, reason: 'FACT_VALUE_NOT_VERBATIM' },
		{ field: '__proto__', reason: 'FACT_VALUE_NOT_VERBATIM' },
		{ field: 'email', reason: privateValue },
		{ field: 'email', reason: 'EMAIL_FACT_REQUIRED' },
		null,
		privateValue,
	])
	assert.equal(visible.length, 1)
	assert.equal(visible[0].fieldLabel, '产品')
	assert.match(visible[0].text, /事实值没有逐字/)
	assert.equal(JSON.stringify(visible).includes(privateValue), false)
	assert.equal(safeAIOutputWarnings(Array.from({ length: 100 }, () => ({ field: 'industry', reason: 'SOURCE_URL_NOT_SEEN' }))).length, 24)
})

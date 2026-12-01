import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import test from 'node:test'
import * as validation from '../src/views/template/translation-validation.ts'
import { componentAt } from './local-ai-fixtures.mjs'

test('translation diagnostics cover every closed backend reason without echoing unknown content', async () => {
	const source = await fs.readFile(new URL('../../internal/service/email_template/language_reason.go', import.meta.url), 'utf8')
	const reasons = [...source.matchAll(/"([A-Z_]+)": true/g)].map(match => match[1])
	assert.equal(reasons.length, 17)
	for (const reason of reasons) assert.ok(validation.translationValidationMessage(reason), reason)
	for (const reason of ['synthetic_private_text', '__proto__', '', undefined])
		assert.equal(validation.translationValidationMessage(reason), '')
})

test('actual language dialog shows a safe diagnostic and retains legacy failed jobs', async () => {
	const dialog = await componentAt('template/components/LanguageVersions.vue', {}, {
		'@/api/modules/market/template-languages': {},
		'../translation-validation': validation,
	})
	dialog.job.value = { state: 'failed', error_code: 'invalid_translation', validation_reason: 'PROTECTED_VALUE' }
	assert.match(dialog.jobMessage.value, /值或顺序发生变化/)
	assert.match(dialog.jobMessage.value, /没有创建新的语言草稿/)
	assert.match(dialog.jobMessage.value, /不会自动重试/)
	dialog.job.value = { state: 'failed', error_code: 'invalid_translation' }
	assert.match(dialog.jobMessage.value, /译文格式或数字／变量校验未通过/)
	dialog.job.value = { state: 'failed', error_code: 'invalid_translation', validation_reason: 'synthetic_private_text' }
	assert.doesNotMatch(dialog.jobMessage.value, /synthetic_private_text/)

	for (const [reason, message] of [
		['JSON_EMPTY', /空内容或只有空白/],
		['JSON_SYNTAX', /语法无效或不完整/],
		['JSON_TYPE', /字段类型/],
		['JSON_UNKNOWN_FIELD', /合同之外的字段/],
	]) {
		dialog.job.value = { state: 'failed', error_code: 'invalid_translation', validation_reason: reason }
		assert.match(dialog.jobMessage.value, message)
		assert.match(dialog.jobMessage.value, /不会自动重试/)
	}
})

import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import test from 'node:test'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'
import * as validation from '../src/views/template/translation-validation.ts'

test('actual language dialog and API send the GF binding fixture and preserve its retry key', async () => {
	const fixture = JSON.parse(
		await fs.readFile(
			new URL('../../internal/controller/email_template/testdata/translation-request.json', import.meta.url),
			'utf8'
		)
	)
	const posts = [], storage = new Map()
	const api = await moduleAt('../api/modules/market/template-languages.ts', {
		'@/api': {
			instance: {
				get: async path => {
					if (path.endsWith('/languages'))
						return [{ template_id: 2, root_id: 2, parent_id: 0, locale: 'source', name: 'Synthetic draft', created_at: 1 }]
					if (path.endsWith('/translation_models'))
						return [{ supplier_name: 'deepseek', model_id: 'deepseek-flash', title: 'DeepSeek Flash' }]
					if (path.endsWith('/get')) return { html_content: '<p>Synthetic draft.</p>' }
					assert.fail(`unexpected read ${path}`)
				},
				post: async (path, body) => {
					posts.push({ path, body: JSON.parse(JSON.stringify(body)) })
					return { key: body.idempotency_key, state: 'started', result_template_id: 0, error_code: '' }
				},
			},
		},
	})
	const dialog = await componentAt(
		'template/components/LanguageVersions.vue',
		{},
		{ '@/api/modules/market/template-languages': api, '../translation-validation': validation },
		{
			crypto: { randomUUID: () => fixture.idempotency_key },
			sessionStorage: {
				getItem: key => storage.get(key) ?? null,
				setItem: (key, value) => storage.set(key, value),
				removeItem: key => storage.delete(key),
			},
		}
	)
	await dialog.open(2)
	dialog.target.value = 'zh-CN'
	assert.equal(dialog.model.value, JSON.stringify(['deepseek', 'deepseek-flash']))
	await dialog.generate()
	assert.deepEqual(posts, [{ path: '/email_template/translate', body: fixture }])
	assert.deepEqual(JSON.parse(storage.get('okwhip-email-translation-2')), fixture)
	assert.equal(dialog.unresolved.value, true)
	await dialog.generate()
	assert.equal(posts.length, 1, 'a pending request must not create another paid attempt')
	await dialog.retrySame()
	assert.deepEqual(posts[1], posts[0], 'explicit resume must retain the original model choice and idempotency key')
})

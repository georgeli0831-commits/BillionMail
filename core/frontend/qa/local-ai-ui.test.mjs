import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import * as vue from 'vue'
import { parse, compileScript } from 'vue/compiler-sfc'
import { ChatEventDecoder } from '../src/views/template/pages/AITemplate/stream-state.ts'
import {
	keyUpdate,
	providerPresets,
	qwenRegions,
} from '../src/views/settings/ai-model/providers.ts'

const base = new URL('../src/views/', import.meta.url)
import { moduleAt, componentAt } from './local-ai-fixtures.mjs'
import * as discovery from '../src/views/settings/ai-model/discovery.ts'
const formStore = () => ({
	currentProvider: vue.ref({
		supplierName: 'openai',
		baseUrl: 'https://api.openai.com/v1',
		hasApiKey: true,
		apiKey: '',
		status: false,
	}),
	providerBusy: vue.ref(false),
	providerError: vue.ref(''),
	providerNotice: vue.ref(''),
	providerList: vue.ref([]),
	modelList: vue.ref([]),
	configurationLoading: vue.ref(false),
})

test('four supplier presets and Qwen regions are explicit; blank secret update omits the field', () => {
	assert.deepEqual(
		providerPresets.map(item => item.value),
		['deepseek', 'qwen', 'openai', 'claude']
	)
	assert.equal(qwenRegions.length, 3)
	assert.deepEqual(keyUpdate('   '), {})
	assert.deepEqual(keyUpdate(' fixture-secret '), { apiKey: 'fixture-secret' })
})
test('settings save retains blank key, clears a new key and discovers models without generating or enabling', async () => {
	const calls = []
	const controller = await moduleAt('settings/ai-model/controller/index.ts', {
		'@/api': {
			instance: {
				post: async (...args) => {
					calls.push(args)
					return { models: [], source: 'account', checked_at: 1 }
				},
			},
		},
		'@/utils': {},
		'@/i18n': { i18n: { global: { t: key => key } } },
		'../providers': { keyUpdate },
		'../discovery': discovery,
	})
	const store = formStore()
	await controller.setProviderConfiguration(store)
	assert.equal(calls[0][0], '/askai/supplier/set_supplier_config')
	assert.equal(Object.hasOwn(calls[0][1], 'apiKey'), false)
	assert.equal(store.currentProvider.value.status, false)
	store.currentProvider.value.apiKey = 'fixture-replacement'
	await controller.setProviderConfiguration(store)
	assert.equal(calls[1][0], '/askai/supplier/discover_models')
	assert.equal(calls[2][1].apiKey, 'fixture-replacement')
	assert.equal(store.currentProvider.value.apiKey, '')
	assert.equal(calls.length, 4)
	assert.ok(!calls.some(call => call[0].includes('generate_test')))
	assert.equal(
		Object.hasOwn(
			controller.publicProvider({ ...store.currentProvider.value, apiKey: 'fixture-secret' }),
			'apiKey'
		),
		false
	)
})
test('adding provider validates before saving and never invokes testing', async () => {
	const order = []
	const controller = await moduleAt('settings/ai-model/controller/index.ts', {
		'@/api': {
			instance: {
				post: async path => {
					order.push(path)
					return []
				},
			},
		},
		'@/utils': {},
		'@/i18n': { i18n: { global: { t: key => key } } },
		'../providers': { keyUpdate },
		'../discovery': discovery,
	})
	const store = {
		...formStore(),
		addProviderFormDataRef: vue.ref({ validate: async () => order.push('validate') }),
		addProviderFormData: vue.ref({
			supplierName: 'qwen',
			baseUrl: 'https://example.invalid/v1',
			apiKey: 'fixture-secret',
		}),
		addProviderRef: vue.ref({ close: () => order.push('close') }),
	}
	await controller.confirmAddProvider(store)
	assert.equal(order[0], 'validate')
	assert.equal(order[1], '/askai/supplier/add_supplier')
	assert.ok(!order.includes('/askai/supplier/testing'))
})
test('generation test does not request on setup; explicit action uses saved supplier/model and handles failure', async () => {
	const calls = []
	let fail = false
	const props = vue.reactive({
		provider: { supplierName: 'claude', hasApiKey: true },
		models: [{ title: 'Account model', modelId: 'account-model', status: true }],
	})
	const state = await componentAt('settings/ai-model/components/GenerationTest.vue', props, {
		'../discovery': discovery,
		'@/api': {
			instance: {
				post: async (...args) => {
					calls.push(args)
					if (fail) throw Error('fixture-error')
					return { model: 'account-model', content: 'Actual response', elapsed_ms: 4 }
				},
			},
		},
	})
	assert.equal(calls.length, 0)
	state.modelId.value = 'account-model'
	await state.generate()
	assert.equal(calls[0][0], '/askai/supplier/generate_test')
	assert.equal(calls[0][1].supplierName, 'claude')
	assert.equal(Object.hasOwn(calls[0][1], 'apiKey'), false)
	assert.equal(state.result.value.content, 'Actual response')
	fail = true
	await state.generate()
	assert.ok(state.error.value)
	assert.equal(state.busy.value, false)
	assert.equal(state.result.value, null)
})
test('Brave settings read metadata only and preserve server key on empty edits', async () => {
	const calls = [],
		config = {
			provider: 'brave',
			enabled: true,
			hasApiKey: true,
			storageRightsConfirmed: true,
			status: 'configured',
		}
	const state = await componentAt(
		'settings/search/components/ProviderConfig.vue',
		{ provider: 'brave' },
		{
			'@/api': {
				instance: {
					post: async (...args) => {
						calls.push(args)
						return config
					},
				},
			},
			'../../ai-model/providers': { keyUpdate },
		}
	)
	await state.load()
	assert.equal(state.apiKey.value, '')
	await state.save()
	assert.equal(calls[1][0], '/askai/local_search/set_config')
	assert.equal(Object.hasOwn(calls[1][1], 'apiKey'), false)
	assert.equal(Object.hasOwn(calls[1][1], 'storageRightsConfirmed'), false)
	assert.deepEqual(Object.keys(calls[1][1]), ['provider', 'enabled'])
	assert.equal(calls[1][1].provider, 'brave')
	assert.equal(calls.length, 2)
})
test('SSE retains every split boundary, UTF-16 content and CRLF events', () => {
	const wire =
		': heartbeat\r\n\r\nid: 1\r\ndata: {"content":"中文🌱"}\r\n\r\ndata: {"content":"done","is_end":true}\r\n\r\n'
	for (let boundary = 0; boundary <= wire.length; boundary++) {
		const decoder = new ChatEventDecoder()
		const events = [...decoder.push(wire.slice(0, boundary)), ...decoder.push(wire.slice(boundary))]
		decoder.finish()
		assert.equal(events.map(item => item.content).join(''), '中文🌱done')
	}
})
test('SSE rejects interrupted, malformed and typed error responses', () => {
	for (const text of [
		'data: {"content":"partial"}\n\n',
		'{"success":false}',
		'data: {"content":"cut',
	]) {
		const decoder = new ChatEventDecoder()
		decoder.push(text)
		assert.throws(() => decoder.finish())
	}
	assert.throws(() => new ChatEventDecoder().push('event: error\ndata: {"error":"failed"}\n\n'))
	assert.throws(() => new ChatEventDecoder().push('data: {"success":false}\n\n'))
})

for (const path of [
	'ai-center/research/SearchPreview.vue',
	'ai-center/research/PreviewResults.vue',
	'settings/search/index.vue',
	'settings/ai-model/index.vue',
	'settings/ai-model/components/AddProvider.vue',
	'settings/ai-model/components/ModelManager.vue',
	'settings/ai-model/components/GenerationTest.vue',
	'settings/search/components/ProviderConfig.vue',
	'template/pages/AITemplate/index.vue',
	'template/components/CreateTplModal.vue',
])
	test(`${path} compiles its complete Vue script and template`, async () => {
		const source = await fs.readFile(new URL(path, base), 'utf8')
		const parsed = parse(source, { filename: path })
		assert.deepEqual(parsed.errors, [])
		assert.ok(compileScript(parsed.descriptor, { id: path, inlineTemplate: true }).content)
	})

test('model markdown escapes raw HTML while preserving the original source for preview and saving', async () => {
	const { default: MarkdownIt } = await import('markdown-it')
	const { default: highlight } = await import('highlight.js')
	const content = '<img src=x onerror="window.fixture=true"><script>window.fixture=true</script>'
	const store = { currentChatRecordKey: vue.ref(''), previewCode: vue.ref('') }
	const state = await componentAt(
		'template/pages/AITemplate/components/MarkdownRender.vue',
		{ content, chatRecordKey: 'fixture' },
		{
			'markdown-it': { default: MarkdownIt },
			'highlight.js': { default: highlight },
			'../highlight.theme.css': {},
			'../controller': {
				removeHtmlCodeBlockMarkers: value => value,
				removeSignCode: value => value,
				saveCodeChange() {},
			},
			'@vueuse/core': { useClipboard: () => ({ copy() {}, copied: false }) },
		},
		{ inject: () => store }
	)
	assert.ok(state.codeHtml.value.includes('&lt;img'))
	assert.ok(!state.codeHtml.value.includes('<img'))
	state.viewCodeRender()
	await vue.nextTick()
	assert.equal(store.previewCode.value, content)
})

test('search storage rights are read-only and actual search/generation actions disclose quota use', async () => {
	const search = await fs.readFile(
		new URL('settings/search/components/ProviderConfig.vue', base),
		'utf8'
	)
	assert.ok(!search.includes('v-model:checked="storageRightsConfirmed"'))
	assert.ok(search.includes('书面套餐名称和确认日期'))
	assert.ok(search.includes('结果存储权利（只读）'))
	const editor = await fs.readFile(new URL('template/pages/AITemplate/index.vue', base), 'utf8')
	assert.ok(editor.includes('仅草稿，发信未开通'))
	assert.ok(editor.includes('消耗模型 token 额度'))
	const discovery = await fs.readFile(
		new URL('ai-center/research/ExternalDiscovery.vue', base),
		'utf8'
	)
	assert.ok(discovery.includes('消耗 1 次请求额度'))
	const generation = await fs.readFile(
		new URL('settings/ai-model/components/GenerationTest.vue', base),
		'utf8'
	)
	assert.ok(generation.includes('消耗所选模型的 token 额度'))
})

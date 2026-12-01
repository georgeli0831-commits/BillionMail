import test from 'node:test'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import * as discovery from '../src/views/settings/ai-model/discovery.ts'
import { keyUpdate } from '../src/views/settings/ai-model/providers.ts'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const model = (id, source = 'account', status = true, supplierName = 'deepseek') => ({
	modelId: id,
	supplierName,
	title: id,
	max_tokens: 8192,
	capability: ['llm'],
	status,
	source,
})
const response = (models, source = 'account', warning) => ({
	models,
	source,
	checked_at: 1,
	...(warning ? { warning } : {}),
})
const store = (name = 'deepseek') => ({
	currentProvider: vue.ref({
		supplierName: name,
		supplierTitle: name,
		baseUrl: 'https://example.invalid/v1',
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
const controller = (post, confirm = () => {}) =>
	moduleAt('settings/ai-model/controller/index.ts', {
		'@/api': { instance: { post } },
		'@/utils': { confirm },
		'@/i18n': { i18n: { global: { t: key => key } } },
		'../providers': { keyUpdate },
		'../discovery': discovery,
	})
const deferred = () => {
	let resolve, reject
	const promise = new Promise((yes, no) => {
		resolve = yes
		reject = no
	})
	return { promise, resolve, reject }
}

test('discovery distinguishes account, saved and unverified presets, stripping unrelated values', () => {
	const value = discovery.decodeDiscovery(
		response([
			{ ...model('account-model'), apiKey: 'SYNTHETIC_NOT_A_KEY' },
			model('manual-model', 'saved', false),
			model('official-model', 'official_preset'),
		]),
		'deepseek'
	)
	assert.equal(Object.hasOwn(value.models[0], 'apiKey'), false)
	assert.equal(discovery.modelSourceLabel(value.models[0]), '账户模型')
	assert.match(discovery.modelSourceLabel(value.models[2]), /未验证/)
	assert.equal(discovery.preferredModelId(value.models), 'account-model')
	assert.equal(discovery.preferredModelId([model('disabled', 'account', false)]), null)
	for (const bad of [
		{ ...value, source: 'verified' },
		{ ...value, checked_at: -1 },
		response([model('one'), model('one')]),
		response([model('bad\nmodel')]),
		response([model('wrong-supplier', 'account', true, 'openai')]),
		response([{ ...model('one'), source: undefined }]),
	])
		assert.throws(() => discovery.decodeDiscovery(bad, 'deepseek'))
})

test('saving uses server-stored key, then discovers without generating or enabling', async () => {
	const calls = [],
		s = store()
	s.currentProvider.value.apiKey = 'SYNTHETIC_REPLACEMENT'
	const c = await controller(async (path, body) => {
		calls.push({ path, body })
		return path.endsWith('discover_models') ? response([model('ready-model')]) : null
	})
	await c.setProviderConfiguration(s)
	assert.deepEqual(
		calls.map(call => call.path),
		['/askai/supplier/set_supplier_config', '/askai/supplier/discover_models']
	)
	assert.equal(calls[0].body.apiKey, 'SYNTHETIC_REPLACEMENT')
	assert.deepEqual(Object.keys(calls[1].body), ['supplierName'])
	assert.equal(s.currentProvider.value.apiKey, '')
	assert.equal(s.currentProvider.value.status, false)
	assert.equal(s.modelList.value[0].modelId, 'ready-model')
	assert.match(s.providerNotice.value, /选择后即可测试/)
})

test('A to B to A and same-provider refresh discard every superseded response', async () => {
	const waiting = [],
		s = store()
	const c = await controller(() => {
		const p = deferred()
		waiting.push(p)
		return p.promise
	})
	const a1 = c.getModelList('deepseek', s)
	s.currentProvider.value.supplierName = 'qwen'
	const b = c.getModelList('qwen', s)
	s.currentProvider.value.supplierName = 'deepseek'
	const a2 = c.getModelList('deepseek', s)
	waiting[2].resolve(response([model('newest-a')]))
	await a2
	waiting[0].resolve(response([model('old-a')]))
	waiting[1].resolve(response([model('other-b', 'account', true, 'qwen')]))
	await Promise.all([a1, b])
	assert.equal(s.modelList.value[0].modelId, 'newest-a')
	assert.equal(s.configurationLoading.value, false)
	const old = c.getModelList('deepseek', s),
		latest = c.getModelList('deepseek', s)
	waiting[4].resolve(response([model('latest-refresh')]))
	await latest
	waiting[3].resolve(response([model('stale-refresh')]))
	await old
	assert.equal(s.modelList.value[0].modelId, 'latest-refresh')
})

test('failed refresh preserves configured models and initial failure can read saved local models', async () => {
	const s = store(),
		calls = []
	s.modelList.value = [model('already-saved', 'saved')]
	const c = await controller(async path => {
		calls.push(path)
		throw Error('synthetic 429')
	})
	await c.getModelList('deepseek', s)
	assert.equal(s.modelList.value[0].modelId, 'already-saved')
	assert.deepEqual(calls, ['/askai/supplier/discover_models'])
	assert.match(s.providerError.value, /已有模型仍保留/)
	const fresh = store()
	const fallback = await controller(async path => {
		if (path.endsWith('discover_models')) throw Error('synthetic unavailable')
		return [{ ...model('local-model', 'saved'), apiKey: 'SYNTHETIC_NOT_A_KEY' }]
	})
	await fallback.getModelList('deepseek', fresh)
	assert.equal(fresh.modelList.value[0].modelId, 'local-model')
	assert.equal(Object.hasOwn(fresh.modelList.value[0], 'apiKey'), false)
})

test('fallback is honest, empty success differs from failure, unmount ignores pending reads', async () => {
	const s = store()
	const c = await controller(async () =>
		response(
			[model('official', 'official_preset')],
			'official_preset',
			'未能读取账号模型，以下官方预设尚未验证。'
		)
	)
	await c.getModelList('deepseek', s)
	assert.match(s.providerNotice.value, /尚未验证/)
	const empty = await controller(async () => response([]))
	await empty.getModelList('deepseek', s)
	assert.deepEqual(s.modelList.value, [])
	assert.equal(s.providerError.value, '')
	const pending = deferred(),
		late = await controller(() => pending.promise)
	const loading = late.getModelList('deepseek', s)
	late.cancelModelDiscovery(s)
	pending.resolve(response([model('late-model')]))
	await loading
	assert.deepEqual(s.modelList.value, [])
})

test('picker defaults to enabled account model and one click probes with saved credentials', async () => {
	const calls = [],
		props = vue.reactive({
			provider: { supplierName: 'deepseek', hasApiKey: true },
			models: [
				model('disabled', 'account', false),
				model('account-model'),
				model('fallback', 'official_preset'),
			],
			modelsLoading: false,
		})
	const state = await componentAt('settings/ai-model/components/GenerationTest.vue', props, {
		'../discovery': discovery,
		'@/api': {
			instance: {
				post: async (path, body) => {
					calls.push({ path, body })
					return { model: body.modelId, content: 'OK', elapsed_ms: 3 }
				},
			},
		},
	})
	assert.equal(state.modelId.value, 'account-model')
	assert.equal(calls.length, 0)
	assert.match(state.options.value[2].label, /未验证/)
	await state.generate()
	assert.equal(calls.length, 1)
	assert.deepEqual(Object.keys(calls[0].body).sort(), ['modelId', 'supplierName'])
	assert.equal(calls[0].path, '/askai/supplier/generate_test')
	assert.equal(state.result.value.content, 'OK')
	state.modelId.value = 'fallback'
	await state.generate()
	assert.match(state.options.value[2].label, /已测试/)
})

test('generation blocks repeated clicks and discards result on model or provider changes', async () => {
	const waits = [],
		props = vue.reactive({
			provider: { supplierName: 'deepseek', hasApiKey: true },
			models: [model('first'), model('second')],
			modelsLoading: false,
		})
	const state = await componentAt('settings/ai-model/components/GenerationTest.vue', props, {
		'../discovery': discovery,
		'@/api': {
			instance: {
				post: () => {
					const p = deferred()
					waits.push(p)
					return p.promise
				},
			},
		},
	})
	const first = state.generate()
	await state.generate()
	assert.equal(waits.length, 1)
	state.modelId.value = 'second'
	waits[0].resolve({ model: 'first', content: 'Old model', elapsed_ms: 3 })
	await first
	assert.equal(state.result.value, null)
	const second = state.generate()
	props.provider.supplierName = 'qwen'
	props.models = [model('new-provider-model', 'account', true, 'qwen')]
	waits[1].resolve({ model: 'second', content: 'Old provider', elapsed_ms: 3 })
	await second
	assert.equal(state.result.value, null)
	assert.equal(state.modelId.value, 'new-provider-model')
	props.modelsLoading = true
	await state.generate()
	assert.equal(waits.length, 2)
})

test('saving configuration while a probe is pending prevents a stale success for replaced credentials', async () => {
	const pending = deferred(),
		calls = []
	const props = vue.reactive({
		provider: { supplierName: 'deepseek', hasApiKey: true },
		models: [model('same-model')],
		configurationBusy: false,
	})
	const state = await componentAt('settings/ai-model/components/GenerationTest.vue', props, {
		'../discovery': discovery,
		'@/api': {
			instance: {
				post: (...args) => {
					calls.push(args)
					return pending.promise
				},
			},
		},
	})
	const probe = state.generate()
	props.configurationBusy = true
	pending.resolve({ model: 'same-model', content: 'Old credential response', elapsed_ms: 3 })
	await probe
	assert.equal(state.result.value, null)
	await state.generate()
	assert.equal(calls.length, 1)
})

test('account models can only be disabled and deleting a saved model does not rediscover it', async () => {
	const calls = [],
		confirmations = [],
		s = store()
	const account = model('account-item'),
		manual = model('manual-item', 'saved')
	s.modelList.value = [account, manual]
	const c = await controller(
		async (path, body) => calls.push({ path, body }),
		value => confirmations.push(value)
	)
	await c.removeModel(account, s)
	assert.equal(calls.length, 0)
	assert.equal(confirmations.length, 0)
	assert.match(s.providerNotice.value, /停用开关/)
	await c.setModelStatus(account, false, s)
	assert.equal(calls[0].path, '/askai/supplier/set_model_status')
	assert.equal(calls[0].body.status, false)
	calls.length = 0
	await c.removeModel(manual, s)
	assert.equal(confirmations.length, 1)
	await confirmations[0].onConfirm()
	assert.deepEqual(JSON.parse(JSON.stringify(calls)), [
		{
			path: '/askai/supplier/remove_model',
			body: {
				supplierName: 'deepseek',
				modelId: 'manual-item',
			},
		},
	])
	assert.deepEqual(
		s.modelList.value.map(item => item.modelId),
		['account-item']
	)
})

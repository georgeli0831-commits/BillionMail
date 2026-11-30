import test from 'node:test'
import assert from 'node:assert/strict'
import { componentAt } from './local-ai-fixtures.mjs'

async function modal(version, configured = true) {
	const calls = [],
		navigations = [],
		emits = [],
		global = { domainSource: '' }
	const noop = () => {}
	const state = await componentAt(
		'template/components/CreateTplModal.vue',
		{ onlyAi: false },
		{
			'@/api': {
				instance: {
					get: async path => {
						calls.push(['get', path])
						return { list: [] }
					},
				},
			},
			'@/api/modules/settings': {
				getVersionInfo: async () => {
					if (version instanceof Error) throw version
					return version
				},
			},
			'../pages/AITemplate/controller': {
				createAiTemplate: async space => {
					calls.push(['create-chat', space])
					return 'fixture-chat'
				},
			},
			'@/store': { useGlobalStore: () => global },
			'@/api/modules/domain': {
				checkAiConfiguration: async () => ({ is_configured: configured }),
				initAiConfiguration: async value => calls.push(['brand-init', value]),
			},
			'@/assets/images/template/model-notice.png': { default: '' },
			'@/assets/images/template/create-brand-info.png': { default: '' },
			'@/utils': {
				isObject: value => value !== null && typeof value === 'object',
				Message: { error: noop },
			},
			'@/views/domain/pages/editDomain/controller/domainConfiguration.controller': {
				updateHasBrandInfo: noop,
			},
			'vue/jsx-runtime': { jsx: noop, jsxs: noop },
		},
		{
			useI18n: () => ({ t: value => value }),
			useRouter: () => ({ push: value => navigations.push(value) }),
		},
		{
			expose: noop,
			emit: (...values) => emits.push(values),
		}
	)
	await state.open()
	return { state, calls, navigations, emits, global }
}

test('explicit local capability creates an AI draft without a sending domain or brand fetch', async () => {
	const { state, calls, navigations, global } = await modal({ local_functional_ai: true })
	assert.equal(state.show.value, true)
	assert.equal(state.localFunctional.value, true)
	assert.equal(state.useLocalDraft.value, true)
	assert.equal(state.domainList.value.length, 0)
	assert.equal(state.canNotUse.value, false)
	assert.equal(state.noticeShowFlag.value, 'local-draft')
	await state.createTemplate()
	assert.equal(calls.filter(value => value[0] === 'create-chat').length, 1)
	assert.equal(calls.find(value => value[0] === 'create-chat')[1], 'draft.local.invalid')
	assert.ok(!calls.some(value => value[0] === 'brand-init'))
	assert.equal(global.domainSource, '')
	assert.equal(navigations[0].name, 'ai-template')
	assert.ok(calls.every(value => value[0] !== 'get' || value[1] === '/domains/list'))
})

test('missing, malformed or failed capability keeps the original sending-domain requirement', async () => {
	for (const version of [
		{},
		{ local_functional_ai: false },
		{ local_functional_ai: 'true' },
		new Error('offline'),
	]) {
		const { state, calls, navigations } = await modal(version)
		assert.equal(state.useLocalDraft.value, false)
		assert.equal(state.canNotUse.value, true)
		await state.createTemplate()
		assert.ok(!calls.some(value => value[0] === 'create-chat'))
		assert.equal(navigations.length, 0)
	}
})

test('local HTML and drag draft creation retains original modes without domains or AI configuration', async () => {
	const { state, calls, emits } = await modal({ local_functional_ai: true }, false)
	assert.equal(state.computedMethodsList.value.join(','), 'Drag,AI,HTML')
	for (const mode of ['HTML', 'Drag']) {
		state.choosedMethod.value = mode
		assert.equal(state.canNotUse.value, false)
		await state.createTemplate()
	}
	assert.equal(emits.length, 2)
	assert.equal(emits[0].join(','), 'confirmType,HTML')
	assert.equal(emits[1].join(','), 'confirmType,Drag')
	assert.ok(!calls.some(value => value[0] === 'create-chat' || value[0] === 'brand-init'))
	state.choosedMethod.value = 'AI'
	assert.equal(state.noticeShowFlag.value, 'local-draft')
	await state.createTemplate()
	assert.equal(emits.length, 2)
	assert.equal(calls.filter(value => value[0] === 'create-chat').length, 1)
	assert.equal(calls.find(value => value[0] === 'create-chat')[1], 'draft.local.invalid')
})

import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import ts from 'typescript'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'
import { keyUpdate } from '../src/views/settings/ai-model/providers.ts'
import { providerLabel, searchProviders } from '../src/views/settings/search/providers.ts'

test('sidebar keeps WhatsApp first and groups marketing, replies and drafts together', async () => {
	const file = ts.createSourceFile(
		'router.ts',
		await fs.readFile(new URL('../src/router/router.ts', import.meta.url), 'utf8'),
		ts.ScriptTarget.Latest,
		true
	)
	let order
	function visit(node) {
		if (ts.isVariableDeclaration(node) && node.name.getText(file) === 'routesReflectList')
			order = node.initializer.elements.map(item => item.text)
		ts.forEachChild(node, visit)
	}
	visit(file)
	assert.deepEqual(order, [
		'WhatsApp',
		'AI Center',
		'Settings',
		'Customer Development',
		'Overview',
		'Email Marketing',
		'Mail Replies',
		'Mail Drafts',
		'Mail Design',
		'template',
		'Send API',
		'Contacts',
		'MailDomain',
		'MailBoxes',
		'SMTP',
		'Logs',
		'Automation',
	])
})

test('search configuration has an independent original settings tab and entry links', async () => {
	const { default: route } = await moduleAt('../router/modules/settings.ts', {
		'@/router/constant': { Layout: {} },
	})
	const tab = route.children
		.find(item => item.name === 'Settings')
		.children.find(item => item.name === 'SettingsSearch')
	assert.equal(tab.path, 'search')
	assert.equal(tab.meta.titleKey, 'settings.search.tab')
	const model = await fs.readFile(
		new URL('../src/views/settings/ai-model/index.vue', import.meta.url),
		'utf8'
	)
	assert.ok(model.includes('to="/settings/search"'))
	assert.ok(!model.includes('<SearchConfig'))
	const status = await fs.readFile(
		new URL('../src/views/ai-center/research/ProviderStatus.vue', import.meta.url),
		'utf8'
	)
	assert.ok(status.includes('to="/settings/search"'))
})

test('only an explicit true local capability mounts search configuration and tests', async () => {
	for (const version of [
		{},
		{ local_functional_ai: false },
		{ local_functional_ai: 'true' },
		{ local_functional_ai: true },
	]) {
		let calls = 0
		const state = await componentAt(
			'settings/search/index.vue',
			{},
			{
				'@/api/modules/settings': {
					getVersionInfo: async () => {
						calls++
						return version
					},
				},
				'./providers': { searchProviders },
				'./components/ProviderConfig.vue': { default: {} },
				'@/views/ai-center/research/SearchPreview.vue': { default: {} },
			}
		)
		assert.equal(state.localFunctional.value, false)
		assert.equal(calls, 0)
		await state.loadCapability()
		assert.equal(state.localFunctional.value, version.local_functional_ai === true)
		assert.equal(calls, 1)
		assert.equal(state.loading.value, false)
	}
	const state = await componentAt(
		'settings/search/index.vue',
		{},
		{
			'@/api/modules/settings': {
				getVersionInfo: async () => {
					throw Error('fixture')
				},
			},
			'./providers': { searchProviders },
			'./components/ProviderConfig.vue': { default: {} },
			'@/views/ai-center/research/SearchPreview.vue': { default: {} },
		}
	)
	await state.loadCapability()
	assert.equal(state.localFunctional.value, false)
	assert.equal(state.failed.value, true)
})

test('each provider loads and saves independent metadata without test requests or secret readback', async () => {
	assert.deepEqual(
		searchProviders.map(item => item.value),
		['brave', 'serper', 'tavily', 'exa', 'hunter']
	)
	for (const { value: provider } of searchProviders) {
		const calls = []
		const state = await componentAt(
			'settings/search/components/ProviderConfig.vue',
			{ provider },
			{
				'@/api': {
					instance: {
						post: async (...args) => {
							calls.push(args)
							return {
								provider,
								enabled: true,
								hasApiKey: true,
								storageRightsConfirmed: false,
								status: 'configured',
							}
						},
					},
				},
				'../../ai-model/providers': { keyUpdate },
				'../providers': { providerLabel },
			}
		)
		assert.equal(calls.length, 0)
		assert.equal(state.apiKey.value, '')
		await state.load()
		assert.equal(calls[0][0], '/askai/local_search/get_config')
		assert.equal(calls[0][1].provider, provider)
		await state.save()
		assert.equal(calls[1][0], '/askai/local_search/set_config')
		assert.equal(calls[1][1].provider, provider)
		assert.equal(Object.hasOwn(calls[1][1], 'apiKey'), false)
		assert.equal(Object.hasOwn(calls[1][1], 'storageRightsConfirmed'), false)
		state.apiKey.value = 'synthetic-new-key'
		await state.save()
		assert.equal(calls[2][1].apiKey, 'synthetic-new-key')
		assert.equal(state.apiKey.value, '')
		assert.equal(calls.length, 3)
	}
})

test('wrong provider metadata cannot enable saving; unmount forgets unsaved secret and ignores late load', async () => {
	let unmount, finish
	const state = await componentAt(
		'settings/search/components/ProviderConfig.vue',
		{ provider: 'hunter' },
		{
			'@/api': {
				instance: {
					post: () =>
						new Promise(resolve => {
							finish = resolve
						}),
				},
			},
			'../../ai-model/providers': { keyUpdate },
			'../providers': { providerLabel },
		},
		{
			onUnmounted: callback => {
				unmount = callback
			},
		}
	)
	const work = state.load()
	finish({
		provider: 'brave',
		enabled: true,
		hasApiKey: true,
		storageRightsConfirmed: false,
		status: 'configured',
	})
	await work
	assert.equal(state.loaded.value, false)
	assert.ok(state.error.value)
	state.apiKey.value = 'synthetic-unsaved-key'
	const late = state.load()
	unmount()
	assert.equal(state.apiKey.value, '')
	finish({
		provider: 'hunter',
		enabled: true,
		hasApiKey: true,
		storageRightsConfirmed: false,
		status: 'configured',
	})
	await late
	assert.equal(state.loaded.value, false)
})

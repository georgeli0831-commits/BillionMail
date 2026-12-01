import test from 'node:test'
import assert from 'node:assert/strict'
import { ref } from 'vue'
import { moduleAt, componentAt } from './local-ai-fixtures.mjs'

test('loading common settings never hydrates installed private keys or legacy API tokens', async () => {
	const { useSettingsStore } = await moduleAt('settings/common/store/index.ts', {
		pinia: { defineStore: (_id, setup) => setup, storeToRefs: value => value },
		'date-fns': { differenceInDays: () => 30 },
		'@/utils': {
			formatTime: () => 'synthetic-date',
			isObject: value => value !== null && typeof value === 'object',
		},
		'@/api/modules/settings/common': {
			getSystemConfig: async () => ({
				ssl: {
					certPem: 'synthetic-public-cert',
					privateKey: 'synthetic-legacy-key',
					has_key: true,
					status: true,
					notAfter: '2099-01-01',
				},
				api_doc_swagger: {
					api_token: 'synthetic-legacy-token',
					has_api_token: true,
					api_doc_enabled: false,
				},
			}),
		},
	})
	const state = useSettingsStore()
	await state.getCommonConfig()
	assert.equal(state.networkForm.sslKey, '')
	assert.equal(state.networkForm.sslCert, 'synthetic-public-cert')
	assert.equal(state.sslInfo.hasKey, true)
	assert.equal(state.apiInfo.api_token, '')
	assert.equal(state.apiInfo.has_api_token, true)
	state.reset()
	assert.equal(state.sslInfo.hasKey, false)
	assert.equal(state.apiInfo.has_api_token, false)
})

test('API regeneration requires explicit confirmation and clears the returned token on exit', async () => {
	let confirmAction,
		onExit,
		calls = 0
	const apiInfo = ref({ api_token: '', has_api_token: true })
	const state = await componentAt(
		'settings/common/components/ApiSettings.vue',
		{},
		{
			'@/utils': {
				confirm: options => {
					confirmAction = options.onConfirm
				},
			},
			'@/api/modules/settings/common': {
				setApiDocEnabled: async () => {},
				regenerateApiToken: async () => {
					calls++
					return { api_token: 'synthetic-new-token' }
				},
			},
			'../store': { getSettingsStore: () => ({ apiInfo, getCommonConfig: async () => {} }) },
		},
		{
			useI18n: () => ({ t: key => key }),
			onBeforeUnmount: callback => {
				onExit = callback
			},
		}
	)
	assert.equal(calls, 0)
	state.onRegenerate()
	assert.equal(calls, 0)
	await confirmAction()
	assert.equal(calls, 1)
	assert.equal(state.issuedToken.value, 'synthetic-new-token')
	assert.equal(apiInfo.value.api_token, '')
	onExit()
	assert.equal(state.issuedToken.value, '')
	assert.equal(apiInfo.value.api_token, '')
})

test('a regeneration response arriving after leaving never restores the credential', async () => {
	let confirmAction,
		onExit,
		finish,
		calls = 0
	const apiInfo = ref({ api_token: '', has_api_token: true })
	const state = await componentAt(
		'settings/common/components/ApiSettings.vue',
		{},
		{
			'@/utils': {
				confirm: options => {
					confirmAction = options.onConfirm
				},
			},
			'@/api/modules/settings/common': {
				setApiDocEnabled: async () => {},
				regenerateApiToken: () => {
					calls++
					return new Promise(resolve => {
						finish = resolve
					})
				},
			},
			'../store': { getSettingsStore: () => ({ apiInfo, getCommonConfig: async () => {} }) },
		},
		{
			useI18n: () => ({ t: key => key }),
			onBeforeUnmount: callback => {
				onExit = callback
			},
		}
	)
	state.onRegenerate()
	const pending = confirmAction()
	await confirmAction()
	assert.equal(calls, 1)
	onExit()
	finish({ api_token: 'synthetic-late-token' })
	await pending
	assert.equal(state.issuedToken.value, '')
	assert.equal(apiInfo.value.api_token, '')
})

test('domain certificate editing starts with no key and cannot submit an untouched form', async () => {
	let writes = 0
	const state = await componentAt(
		'domain/components/DomainSsl/OtherCert.vue',
		{
			domain: {
				domain: 'synthetic.example',
				cert_info: { cert_pem: 'synthetic-cert', key_pem: 'synthetic-legacy-key' },
			},
			refresh() {},
		},
		{
			'@/utils': { isObject: value => value !== null && typeof value === 'object' },
			'@/api/modules/domain': {
				applyCert: async () => {},
				getSsl: async () => ({ cert_pem: 'synthetic-new-cert', key_pem: 'synthetic-server-key' }),
				setSsl: async () => {
					writes++
				},
			},
		}
	)
	assert.equal(state.certInfo.value.key_pem, '')
	await state.saveCertificate()
	assert.equal(writes, 0)
	await state.getInfo()
	assert.equal(state.certInfo.value.key_pem, '')
})

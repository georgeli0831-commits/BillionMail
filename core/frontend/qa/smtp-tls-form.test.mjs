import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import vm from 'node:vm'
import { createRequire } from 'node:module'
import { parse, compileScript } from 'vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'

const require = createRequire(import.meta.url)
async function setupForm() {
	const source = await fs.readFile(new URL('../src/views/smtp/components/SmtpForm.vue', import.meta.url), 'utf8')
	const parsed = parse(source, { filename: 'SmtpForm.vue' })
	assert.deepEqual(parsed.errors, [])
	const script = compileScript(parsed.descriptor, { id: 'smtp-tls-form', inlineTemplate: false })
	const js = ts.transpileModule(script.content, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS } }).outputText
	let modalOptions, modalState = { type: 'custom', isEdit: false, row: null }
	const calls = []
	const apis = {
		getUnbindDomains: async () => [],
		testSmtp: async payload => calls.push(payload),
		addSmtp: async () => {}, editSmtp: async () => {},
	}
	const customRequire = id => {
		if (id === 'vue') return vue
		if (id === '@/utils') return { getNumber: Number, isArray: Array.isArray }
		if (id === '@/api/modules/smtp') return apis
		if (id === '@/hooks/modal/useModal') return { useModal: options => {
			modalOptions = options
			return [{}, { getState: () => modalState }]
		} }
		return require(id)
	}
	const exports = {}
	vm.runInNewContext(js, { exports, require: customRequire, ...vue,
		useI18n: () => ({ t: value => value }),
		useTemplateRef: () => ({ value: { validate: async () => {} } }),
	})
	const state = exports.default.setup({}, { expose() {} })
	return { state, calls, edit(row) { modalState = { type: 'custom', isEdit: true, row }; modalOptions.onChangeState(true) } }
}

test('original SMTP form tests the selected authentication/HELO with verification enforced', async () => {
	const { state, calls } = await setupForm()
	Object.assign(state.form, { relay_host: 'relay.example.invalid', relay_port: 587,
		auth_user: 'fixture-user', auth_password: 'fixture-password', auth_method: 'CRAM-MD5',
		helo_name: 'sender.example.invalid', skip_tls_verify: 1 })
	await state.onTest()
	assert.equal(calls.length, 1)
	assert.equal(calls[0].auth_method, 'CRAM-MD5')
	assert.equal(calls[0].helo_name, 'sender.example.invalid')
	assert.equal(calls[0].skip_tls_verify, 0)
	assert.equal(state.getParams().skip_tls_verify, 0)
	assert.equal(state.tlsOptions.find(option => option.value === 1).disabled, true)
})

test('editing restores the stored mechanism and HELO; legacy skip is cleared', async () => {
	const { state, calls, edit } = await setupForm()
	edit({ id: 7, rtype: 'custom', smtp_name: 'Fixture', sender_domains: ['sender.example.invalid'],
		relay_host: 'relay.example.invalid', relay_port: '465', auth_user: 'fixture-user',
		auth_password: 'fixture-password', remark: '', active: 1, skip_tls_verify: 1,
		auth_method: 'LOGIN', helo_name: 'sender.example.invalid' })
	assert.equal(state.form.auth_method, 'LOGIN')
	assert.equal(state.form.helo_name, 'sender.example.invalid')
	assert.equal(state.form.skip_tls_verify, 0)
	await state.onTest()
	assert.equal(calls[0].auth_method, state.getParams().auth_method)
	assert.equal(calls[0].helo_name, state.getParams().helo_name)
})

test('the original optional authentication default is consistent for test and save', async () => {
	const { state, calls } = await setupForm()
	state.form.auth_user = ''
	await state.onTest()
	assert.equal(calls[0].auth_method, 'NONE')
	state.form.auth_user = 'fixture-user'
	await state.onTest()
	assert.equal(calls[1].auth_method, 'LOGIN')
})

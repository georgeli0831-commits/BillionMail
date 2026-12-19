// Okwhip modification, 2026-11-30: unified sign-in frontend checks. Synthetic
// only: no Google, Cloudflare or server is contacted.
import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import vm from 'node:vm'
import ts from 'typescript'
import { parse, compileScript } from 'vue/compiler-sfc'

const root = new URL('../', import.meta.url)

async function inlineTicketScript() {
	const html = await fs.readFile(new URL('index.html', root), 'utf8')
	const match = html.match(/<script>([\s\S]*?)<\/script>/)
	assert.ok(match, 'index.html must capture the ticket before the app bundle')
	assert.ok(html.indexOf('<meta name="referrer" content="no-referrer" />') !== -1)
	return match[1]
}

function runInline(source, href) {
	const replaced = []
	const window = {
		location: { href },
		history: {
			state: { keep: 1 },
			replaceState: (state, _title, url) => replaced.push({ state, url }),
		},
	}
	vm.runInNewContext(source, { window, URL })
	return { window, replaced }
}

test('index.html removes the single-use ticket from the address bar and keeps it in memory only', async () => {
	const source = await inlineTicketScript()
	const { window, replaced } = runInline(
		source,
		'https://console.example.org/login?sso=synthetic-ticket&lang=zh#x'
	)
	assert.equal(window.__okwhipSsoTicket, 'synthetic-ticket')
	assert.deepEqual(replaced, [{ state: { keep: 1 }, url: '/login?lang=zh#x' }])
	const bind = runInline(
		source,
		'https://console.example.org/settings/account-security?bind_ticket=synthetic-bind'
	)
	assert.equal(bind.window.__okwhipBindTicket, 'synthetic-bind')
	assert.deepEqual(bind.replaced, [{ state: { keep: 1 }, url: '/settings/account-security' }])
	const clean = runInline(source, 'https://console.example.org/login?sso_error=not_bound')
	assert.equal(clean.window.__okwhipSsoTicket, undefined)
	assert.deepEqual(clean.replaced, [])
})

async function authModule(calls, window) {
	const source = await fs.readFile(new URL('src/api/modules/okwhip-auth.ts', root), 'utf8')
	const output = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const exports = {}
	const record =
		method =>
		(url, ...rest) => {
			calls.push({ method, url, rest })
			return Promise.resolve({ url: 'https://accounts.example.invalid/auth' })
		}
	vm.runInNewContext(output, {
		exports,
		window,
		require: id => {
			assert.equal(id, '@/api')
			return { instance: { get: record('get'), post: record('post') } }
		},
	})
	return exports
}

test('session-issuing calls send the login header; Access uses top-level navigation only', async () => {
	const calls = []
	const window = { __okwhipSsoTicket: 'synthetic-ticket', __okwhipBindTicket: 'synthetic-bind' }
	const api = await authModule(calls, window)
	await api.startGoogleSignIn()
	await api.exchangeSignInTicket('synthetic-ticket')
	await api.startGoogleBind('synthetic-current-password')
	await api.prepareAccessBind('synthetic-current-password')
	await api.unbindIdentity('google', 'synthetic-current-password')
	await api.setLoginEmail('owner@example.org', 'synthetic-current-password')
	await api.commitBind('synthetic-bind-ticket')
	for (const call of calls) {
		assert.equal(call.method, 'post')
		assert.equal(call.rest[1].headers['X-Okwhip-Login'], '1', call.url)
	}
	assert.deepEqual(
		calls.map(call => call.url),
		[
			'/okwhip/auth/google/start',
			'/okwhip/auth/exchange',
			'/okwhip/auth/google/bind',
			'/okwhip/auth/access/prepare',
			'/okwhip/auth/unbind',
			'/okwhip/auth/email',
			'/okwhip/auth/bind/commit',
		]
	)
	assert.equal(calls[6].rest[0].ticket, 'synthetic-bind-ticket')
	for (const call of calls.slice(2, 6)) {
		assert.equal(
			call.rest[0].password,
			'synthetic-current-password',
			`${call.url} must carry the current password`
		)
	}
	assert.equal(api.accessSignInPath, '/api/okwhip/auth/cf/login')
	assert.equal(api.takeSignInTicket(), 'synthetic-ticket')
	assert.equal(api.takeSignInTicket(), '', 'ticket is consumed from memory once')
	assert.equal(api.takeBindTicket(), 'synthetic-bind')
	assert.equal(api.takeBindTicket(), '')
	assert.equal(api.signInErrorText(null), '')
	assert.match(api.signInErrorText('not_bound'), /绑定/)
	assert.match(api.signInErrorText('anything-else'), /重试/)
})

test('owner settings: read is a GET, save is a header-carrying POST with the current password', async () => {
	const calls = []
	const api = await authModule(calls, {})
	await api.getSsoSettings()
	await api.saveSsoSettings({ google_enabled: false, password: 'synthetic-current-password' })
	assert.deepEqual(
		calls.map(call => [call.method, call.url]),
		[
			['get', '/okwhip/auth/settings'],
			['post', '/okwhip/auth/settings/save'],
		]
	)
	assert.equal(calls[1].rest[1].headers['X-Okwhip-Login'], '1')
	assert.equal(calls[1].rest[0].password, 'synthetic-current-password')
	assert.match(api.signInErrorText('not_allowed'), /允许登录/)
})

async function ssoForm() {
	const source = await fs.readFile(
		new URL('src/views/settings/account-security/sso-form.ts', root),
		'utf8'
	)
	const output = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const exports = {}
	vm.runInNewContext(output, { exports, require: () => ({}) })
	return exports
}

test('owner settings form: secret is write-only and never prefilled', async () => {
	const { emptySsoForm, formFromSettings, savePayload, allowedList, sourceText } = await ssoForm()
	const view = {
		google: {
			source: 'saved',
			enabled: true,
			client_id: 'id.apps.googleusercontent.com',
			has_secret: true,
			redirect_url: 'x',
			available: true,
		},
		access: {
			source: 'deployment',
			enabled: true,
			team_domain: 'deploy.cloudflareaccess.com',
			aud: 'a'.repeat(64),
			login_path: 'y',
			available: true,
		},
		allowed_emails: ['owner@example.org', '@example.org'],
		public_url: 'https://console.example.org',
		updated_at: 1,
	}
	const form = formFromSettings(view)
	assert.equal(form.googleSecret, '', 'secret field always starts empty')
	assert.equal(form.googleClientId, 'id.apps.googleusercontent.com')
	assert.equal(form.accessTeamDomain, '', 'deployment values are not copied into saved settings')
	assert.equal(form.accessEnabled, false)
	assert.equal(form.allowedEmails, 'owner@example.org\n@example.org')
	let payload = savePayload(form, 'pw')
	assert.equal('google_client_secret' in payload, false, 'empty secret keeps the stored one')
	assert.equal('clear_google_secret' in payload, false)
	assert.deepEqual([...payload.allowed_emails], ['owner@example.org', '@example.org'])
	payload = savePayload({ ...form, googleSecret: '  new-secret-value ' }, 'pw')
	assert.equal(payload.google_client_secret, 'new-secret-value')
	payload = savePayload({ ...form, clearGoogleSecret: true }, 'pw')
	assert.equal(payload.clear_google_secret, true)
	assert.deepEqual(
		[...allowedList(' A@Example.org,\n\n@Example.org ； b@x.io ')],
		['a@example.org', '@example.org', 'b@x.io']
	)
	assert.equal(emptySsoForm().googleEnabled, false, 'default is unconfigured and disabled')
	assert.equal(emptySsoForm().accessEnabled, false)
	assert.match(sourceText('none', false), /尚未配置/)
	assert.match(sourceText('saved', false), /未启用/)
	assert.match(sourceText('deployment', true), /部署/)
})

test('pin a single email per provider and preserve common mode when explicitly selected', async () => {
	const { emptySsoForm, formFromSettings, savePayload, policyError } = await ssoForm()
	const view = { google: { source: 'none' }, access: { source: 'none' }, allowed_emails: null }
	assert.equal(formFromSettings(view).perProvider, false)
	const form = { ...emptySsoForm(), allowedEmails: '@example.org', perProvider: true }
	const allowed = () => [...savePayload(form, 'fixture').allowed_emails]
	assert.match(policyError(form), /至少/)
	assert.throws(allowed)
	form.googleEmail = ' Owner+1@Example.org '
	assert.deepEqual(allowed(), ['google:owner+1@example.org'])
	form.accessEmail = 'cf@example.net'
	assert.deepEqual(allowed(), ['google:owner+1@example.org', 'cloudflare_access:cf@example.net'])
	const saved = formFromSettings({ ...view, allowed_emails: allowed().reverse() })
	assert.equal(saved.perProvider, true)
	assert.equal(saved.googleEmail, 'owner+1@example.org')
	assert.equal(saved.accessEmail, 'cf@example.net')
	assert.equal(saved.allowedEmails, '')
	assert.equal(saved.googleSecret, '')
	assert.deepEqual([...savePayload(saved, 'fixture').allowed_emails], allowed())
	form.googleEmail = '  '
	assert.deepEqual(allowed(), ['cloudflare_access:cf@example.net'])
	form.perProvider = false
	assert.deepEqual(allowed(), ['@example.org'])
	form.allowedEmails = 'google:owner@example.org'
	assert.throws(allowed)
})

test('provider restrictions reject invalid, mixed or ambiguous addresses', async () => {
	const { emptySsoForm, formFromSettings, savePayload, policyError } = await ssoForm()
	const form = { ...emptySsoForm(), perProvider: true }
	for (const field of ['googleEmail', 'accessEmail']) {
		for (const address of [
			'@example.org',
			'person',
			'name@-bad.example',
			'google:owner@example.org',
			'a@example.org, b@example.org',
			'a@example.org\nb@example.org',
			'a'.repeat(65) + '@example.org',
		]) {
			const invalid = { ...form, googleEmail: 'a@example.org', [field]: address }
			assert.match(policyError(invalid), /完整邮箱/)
			assert.throws(() => savePayload(invalid, 'fixture'))
		}
	}
	for (const entries of [
		['google:a@example.org', '@example.org'],
		['google:a@example.org', 'google:b@example.org'],
		['unknown:a@example.org'],
		['cloudflare_access:@example.org'],
		['google:'],
		['cloudflare_access:a@example.org:extra'],
	]) {
		assert.throws(() => formFromSettings({ google: {}, access: {}, allowed_emails: entries }))
	}
})

for (const path of [
	'src/views/login/index.vue',
	'src/views/settings/account-security/index.vue',
	'src/views/settings/account-security/sso-settings.vue',
]) {
	test(`${path} compiles and keeps the original password form`, async () => {
		const source = await fs.readFile(new URL(path, root), 'utf8')
		const parsed = parse(source, { filename: path })
		assert.deepEqual(parsed.errors, [])
		compileScript(parsed.descriptor, { id: path, inlineTemplate: true })
		if (path.includes('sso-settings')) {
			assert.doesNotMatch(
				source,
				/has_secret \?[^:]*google\.secret|v-model:value="view/,
				'secret is never bound from a read'
			)
			assert.match(source, /form.googleSecret = ''/)
			assert.match(source, /saveSsoSettings\(savePayload\(form, current\)\)/)
			return
		}
		if (path.includes('login')) {
			assert.match(source, /path="username"/)
			assert.match(source, /path="password"/)
			// Unconfigured entries stay visible but disabled and labelled.
			assert.match(source, /:disabled="!methods.google \|\| ssoLoading"/)
			assert.match(source, /:disabled="!methods.access \|\| ssoLoading"/)
			assert.match(source, /尚未配置/)
			assert.match(source, /if \(!methods.google\) return/)
			assert.match(source, /if \(!methods.access\) return/)
			assert.doesNotMatch(
				source,
				/onMounted\([^)]*accessSignInPath/,
				'no automatic Access redirect'
			)
		}
	})
}

async function securityState() {
	const source = await fs.readFile(
		new URL('src/views/settings/account-security/state.ts', root),
		'utf8'
	)
	const output = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const exports = {}
	vm.runInNewContext(output, { exports, require: () => ({}) })
	return exports
}

test('account security: a failed read is a retryable error, never "not set" or "not configured"', async () => {
	const { initialSecurityState, loadSecurity, loadErrorText } = await securityState()
	const state = initialSecurityState()
	assert.equal(state.loaded, false)
	// First read rejects: error shown, nothing claimed, never an unhandled rejection.
	assert.equal(await loadSecurity(state, () => Promise.reject(new Error('network'))), false)
	assert.equal(state.loading, false)
	assert.equal(state.loadError, true)
	assert.equal(state.loaded, false, 'actions stay disabled until a read succeeds')
	assert.match(loadErrorText(state), /读取.*失败.*重试/)
	// A malformed success is also treated as a failure.
	assert.equal(await loadSecurity(state, () => Promise.resolve({ methods: null })), false)
	assert.equal(state.loaded, false)
	// Retry succeeds: data loaded and the error cleared.
	const good = {
		email: 'Owner@Example.org',
		methods: { password: true, google: true, access: false },
		identities: [
			{ provider: 'google', email: 'owner@example.org', created_at: 1, last_login_at: 0 },
		],
	}
	assert.equal(await loadSecurity(state, () => Promise.resolve(good)), true)
	assert.equal(state.loadError, false)
	assert.equal(state.loaded, true)
	assert.equal(state.email, 'owner@example.org')
	assert.equal(state.methods.google, true)
	assert.equal(state.identities.length, 1)
	// A later refresh fails: the last good data is kept, the error is shown.
	assert.equal(await loadSecurity(state, () => Promise.reject(new Error('500'))), false)
	assert.equal(state.loadError, true)
	assert.equal(state.loaded, true)
	assert.equal(state.email, 'owner@example.org')
	assert.equal(state.methods.google, true)
	assert.equal(state.identities.length, 1)
	assert.match(loadErrorText(state), /上次读取/)
	// And recovers again.
	assert.equal(await loadSecurity(state, () => Promise.resolve({ ...good, identities: [] })), true)
	assert.equal(state.loadError, false)
	assert.equal(state.identities.length, 0)
})

test('account security page gates actions and labels on a successful read', async () => {
	const source = await fs.readFile(
		new URL('src/views/settings/account-security/index.vue', root),
		'utf8'
	)
	assert.match(source, /v-if="state.loadError"/)
	assert.match(source, /@click="load">重试</)
	assert.match(source, /共用同一个后台密码/)
	assert.match(source, /后台无需输入邮箱服务的密码/)
	assert.match(source, /<span v-if="!state.loaded">未读取<\/span>/)
	assert.match(source, /state.loaded \? state.email \|\| '未设置' : '未读取'/)
	assert.equal((source.match(/!state.loaded \|\|/g) || []).length, 3, 'email save, unbind, bind')
	assert.match(source, /:disabled="!state.loaded \|\| !item.configured \|\| busy !== ''"/)
	assert.doesNotMatch(source, /\bvoid load\(\)|\n\tload\(\)\n/)
})

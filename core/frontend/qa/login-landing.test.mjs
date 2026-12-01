// Execute the real login script and guard with synthetic sessions only.
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import { parse } from 'vue/compiler-sfc'
import { createMemoryHistory, createRouter } from 'vue-router'
import * as returns from '../src/utils/admin-return.ts'

const root = new URL('../', import.meta.url)
const admin = 'https://workspace.example.test/admin/overview'
const compilerOptions = { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
const env = value => ({ ADMIN_RETURN_URL: value, ADMIN_RETURN_LOCAL_PREVIEW: false })

function execute(source, imports, globals = {}) {
	const output = ts.transpileModule(source.replaceAll('import.meta', '__importMeta'), {
		compilerOptions,
	}).outputText
	const exports = {}
	vm.runInNewContext(output, {
		exports,
		require: id => {
			assert.ok(id in imports, `unexpected import ${id}`)
			return imports[id]
		},
		...globals,
	})
	return exports
}

async function rootRedirect(adminUrl) {
	const source = await fs.readFile(new URL('src/router/router.ts', root), 'utf8')
	const modules = Object.assign(() => {}, { keys: () => [] })
	const value = execute(
		source,
		{
			'vue-router': { createRouter: options => options, createWebHistory: () => '/' },
			'@/utils': { is: () => false, isDev: false },
			'@/utils/admin-return': returns,
		},
		{ __importMeta: { env: env(adminUrl), webpackContext: () => modules } }
	)
	return value.routes.find(route => route.path === '/').redirect
}

async function guard(adminUrl, loggedIn) {
	const source = await fs.readFile(new URL('src/router/index.ts', root), 'utf8')
	let before
	const router = {
		beforeEach: fn => {
			before = fn
		},
		afterEach() {},
	}
	execute(
		source,
		{
			'@/store': {
				useGlobalStore: () => ({ lang: 'zh', getLang: async () => {} }),
				useUserStore: () => ({ isLogin: loggedIn }),
			},
			'@/i18n': { setLanguage() {} },
			'@/api': { clearPendingRequests() {} },
			'@/router/router': { default: router },
			'@/config/loadingBar': { default: { start() {}, finish() {} } },
			'@/utils/admin-return': returns,
		},
		{ __importMeta: { env: env(adminUrl) } }
	)
	return async (path, query = {}, matched = [{}]) => {
		let destination
		await before({ path: path.split('?')[0], fullPath: path, query, matched }, {}, next => {
			destination = next
		})
		return destination === undefined ? undefined : JSON.parse(JSON.stringify(destination))
	}
}

async function login(adminUrl, query = '', restored = false) {
	const source = await fs.readFile(new URL('src/views/login/index.vue', root), 'utf8')
	const script = parse(source).descriptor.scriptSetup.content
	const events = []
	const session = { token: 'synthetic-login-token', ttl: 3600 }
	const registered = ['/overview', '/settings/ai-model', '/outreach/companies']
	const value = execute(
		script + '\nexports.finishLogin = finishLogin',
		{
			'@/store': {
				useUserStore: () => ({ setLoginInfo: () => events.push(['session']), resetLoginInfo() {} }),
			},
			'@/utils': { isObject: value => Boolean(value && typeof value === 'object') },
			'@/api/modules/user': {},
			'@/api/modules/okwhip-auth': {
				restoreWorkspaceSession: () =>
					restored ? Promise.resolve(session) : new Promise(() => {}),
			},
			'@/utils/admin-return': returns,
		},
		{
			__importMeta: { env: env(adminUrl) },
			URLSearchParams,
			useI18n: () => ({ t: value => value }),
			useRouter: () => ({
				resolve: path => ({ matched: registered.includes(path.split(/[?#]/)[0]) ? [{}] : [] }),
				push: path => events.push(['console', path]),
			}),
			ref: value => ({ value }),
			reactive: value => value,
			useTemplateRef: () => ({ value: null }),
			window: { location: { search: query, assign: path => events.push(['admin', path]) } },
			setTimeout: fn => fn(),
		}
	)
	if (restored) await new Promise(setImmediate)
	else value.finishLogin(session, 0)
	return events
}

test('the configured canonical root reaches login restoration, then the sales overview', async () => {
	assert.equal(await rootRedirect(admin), '/login')
	assert.equal(await (await guard(admin, false))('/login'), undefined)
	assert.equal(
		await (
			await guard(admin, true)
		)('/login'),
		undefined,
		'cached login must still restore the shared server session'
	)
	assert.deepEqual(await login(admin), [['session'], ['admin', admin]])
})

test('without a configured admin workspace the original console home remains the default', async () => {
	for (const value of ['', 'https://evil.example/admin/overview?x=1']) {
		assert.equal(await rootRedirect(value), '/overview')
		assert.deepEqual(await login(value), [['session'], ['console', '/overview']])
	}
})

test('an allowed explicit website path is preserved and takes precedence over a console resume', async () => {
	const query = '?return_to=%2Fadmin%2Finquiries&console_to=%2Foverview'
	assert.deepEqual(await login(admin, query), [
		['session'],
		['admin', 'https://workspace.example.test/admin/inquiries'],
	])
})

test('the customer-development entry /overview stays in the console for an authenticated worker', async () => {
	assert.equal(await (await guard(admin, true))('/overview'), undefined)
	assert.deepEqual(await (await guard(admin, false))('/overview'), {
		path: '/login',
		query: { console_to: '/overview' },
	})
	assert.deepEqual(await login(admin, '?console_to=%2Foverview'), [
		['session'],
		['console', '/overview'],
	])
	assert.deepEqual(
		await login(admin, '?console_to=%2Foverview', true),
		[['session'], ['console', '/overview']],
		'a server-restored shared cookie with no local token must not bounce to the main admin'
	)
})

test('nested module deep links retain their path and query while a shared session is restored', async () => {
	const path = '/settings/ai-model?tab=test#model'
	assert.deepEqual(await (await guard(admin, false))(path), {
		path: '/login',
		query: { console_to: path },
	})
	assert.deepEqual(await login(admin, '?console_to=' + encodeURIComponent(path)), [
		['session'],
		['console', path],
	])
})

test('external, looping and unknown console targets never redirect away from the trusted default', async () => {
	for (const path of [
		'https://evil.example',
		'//evil.example',
		'/\\evil.example',
		'/login',
		'/login/',
		'/LOGIN',
		'/',
		'/overview/../login',
		'/not-a-module',
		'/overview\n',
		'javascript:alert(1)',
	]) {
		assert.deepEqual(
			await login(admin, '?console_to=' + encodeURIComponent(path)),
			[['session'], ['admin', admin]],
			path
		)
	}
	assert.deepEqual(await login(admin, '?return_to=https%3A%2F%2Fevil.example'), [
		['session'],
		['admin', admin],
	])
})

test('real Vue Router login aliases cannot be accepted as module resumes', () => {
	const router = createRouter({
		history: createMemoryHistory(),
		strict: false,
		routes: [{ path: '/login', name: 'Login', component: {} }],
	})
	for (const path of ['/login/', '/LOGIN', '/Login/?x=1']) {
		assert.equal(router.resolve(path).name, 'Login')
		assert.equal(returns.resolveConsoleReturnPath(path), '')
	}
})

test('unregistered routes retain the existing not-found behavior', async () => {
	assert.equal(await (await guard(admin, false))('/unknown', {}, []), undefined)
})

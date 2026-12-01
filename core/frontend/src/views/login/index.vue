<template>
	<div class="login-container">
		<div class="login-card">
			<div class="logo-container">
				<div class="logo">
					<img class="w-full" src="/okwhip-mark.svg" alt="OK Whip" />
				</div>
			</div>

			<h2 class="login-title">OK Whip</h2>

			<n-form v-show="!restoring" ref="formRef" size="large" :model="form" :rules="rules">
				<n-form-item :show-label="false" path="username">
					<n-input v-model:value="form.username" :placeholder="t('login.form.usernamePlaceholder')">
					</n-input>
				</n-form-item>
				<n-form-item :show-label="false" path="password">
					<n-input
						v-model:value="form.password"
						class="password-input"
						type="password"
						show-password-on="click"
						:placeholder="t('login.form.passwordPlaceholder')"
						@keyup.enter="handleLogin">
					</n-input>
				</n-form-item>
				<n-form-item v-if="isCode" :show-label="false" path="validate_code">
					<n-input
						v-model:value="form.validate_code"
						class="flex-1"
						:placeholder="t('login.form.captcha')"
						:input-props="{ spellcheck: false }"
						@keydown.enter="handleLogin">
					</n-input>
					<n-spin size="small" :show="codeLoading">
						<div class="code" @click="getCode()">
							<img
								class="w-full h-full"
								:src="codeUrl"
								:title="t('login.form.changeCaptcha')"
								:alt="t('login.form.captcha')" />
						</div>
					</n-spin>
				</n-form-item>
				<n-form-item :show-label="false" :show-feedback="false">
					<n-button
						type="primary"
						size="large"
						class="font-bold"
						:loading="loading"
						:disabled="loading"
						:block="true"
						@click="handleLogin">
						{{ t('login.form.loginButton') }}
					</n-button>
				</n-form-item>
			</n-form>
			<n-alert v-if="ssoError" class="mt-16px" type="warning" role="alert">{{ ssoError }}</n-alert>
			<div class="sso-entries">
				<n-divider class="sso-divider">其他登录方式</n-divider>
				<n-space vertical>
					<n-button
						:block="true"
						:loading="ssoLoading"
						:disabled="!methods.google || ssoLoading"
						@click="handleGoogle">
						使用 Google 登录{{ methods.google ? '' : '（尚未配置）' }}
					</n-button>
					<n-button :block="true" :disabled="!methods.access || ssoLoading" @click="handleAccess">
						使用 Cloudflare Access 登录{{ methods.access ? '' : '（尚未配置）' }}
					</n-button>
				</n-space>
			</div>
		</div>
	</div>
</template>

<script lang="ts" setup>
import { useUserStore } from '@/store'
import { isObject } from '@/utils'
import { getValidateCode, login } from '@/api/modules/user'
import {
	accessSignInPath,
	exchangeSignInTicket,
	getSignInMethods,
	restoreWorkspaceSession,
	signInErrorText,
	startGoogleSignIn,
	takeSignInTicket,
	type SignInMethods,
} from '@/api/modules/okwhip-auth'
import {
	resolveAdminReturnTarget,
	resolveAdminReturnUrl,
	resolveConsoleReturnPath,
} from '@/utils/admin-return'

const { t } = useI18n()

const router = useRouter()
const userStore = useUserStore()

const formRef = useTemplateRef('formRef')

const isCode = ref(false)

const codeUrl = ref('')

const codeLoading = ref(false)

const form = reactive({
	username: '',
	password: '',
	validate_code: '',
	validate_code_id: '',
})

const rules = {
	username: {
		required: true,
		message: t('login.validation.usernameRequired'),
		trigger: ['blur', 'input'],
	},
	password: {
		required: true,
		message: t('login.validation.passwordRequired'),
		trigger: ['blur', 'input'],
	},
	validate_code: {
		required: true,
		trigger: ['blur', 'input'],
		message: t('login.validation.captchaRequired'),
	},
}

interface CodeResponse {
	mustValidateCode: boolean
	validateCodeBase64: string
	validateCodeId: string
}

const getCode = async () => {
	try {
		codeLoading.value = true
		const res = await getValidateCode()
		if (isObject<CodeResponse>(res)) {
			isCode.value = res.mustValidateCode
			if (res.mustValidateCode) {
				codeUrl.value = res.validateCodeBase64
				form.validate_code_id = res.validateCodeId
			}
		}
	} finally {
		codeLoading.value = false
	}
}

const loading = ref(false)

interface LoginResponse {
	token: string
	refresh_token?: string
	refreshToken?: string
	ttl: number
}

// The main sales overview is the default workspace entrance. Only an
// explicitly requested, registered module resumes inside this console.
const adminReturnUrl = resolveAdminReturnUrl(
	import.meta.env.ADMIN_RETURN_URL,
	import.meta.env.ADMIN_RETURN_LOCAL_PREVIEW === true
)
const signInQuery = new URLSearchParams(window.location.search)
const requestedConsolePath = resolveConsoleReturnPath(signInQuery.get('console_to'))
const consoleReturnPath =
	requestedConsolePath && router.resolve(requestedConsolePath).matched.length
		? requestedConsolePath
		: ''
const returnTarget =
	resolveAdminReturnTarget(adminReturnUrl, signInQuery.get('return_to')) ||
	(consoleReturnPath ? '' : adminReturnUrl)

const finishLogin = (res: unknown, delay = 1000) => {
	if (isObject<LoginResponse>(res)) {
		userStore.setLoginInfo({
			token: res.token,
			refresh_token: res.refresh_token || res.refreshToken || '',
			ttl: res.ttl,
		})
		setTimeout(() => {
			if (returnTarget) window.location.assign(returnTarget)
			else router.push(consoleReturnPath || '/overview')
		}, delay)
	}
}

// One password sign-in serves the console and the N2O admin: an existing
// workspace session is restored without asking for the password again.
const restoring = ref(true)
const tryRestore = async () => {
	const restored = await restoreWorkspaceSession()
	if (restored) {
		finishLogin(restored, 0)
		return true
	}
	userStore.resetLoginInfo()
	restoring.value = false
	return false
}

// Google and Cloudflare Access end in the same account session; there is no
// second application password after a successful third-party sign-in.
const methods = reactive<SignInMethods>({ password: true, google: false, access: false })
const ssoLoading = ref(false)
const ssoError = ref('')

const handleGoogle = async () => {
	if (!methods.google) return
	ssoLoading.value = true
	try {
		const { url } = await startGoogleSignIn()
		window.location.assign(url)
	} catch {
		ssoLoading.value = false
	}
}

const handleAccess = () => {
	if (!methods.access) return
	ssoLoading.value = true
	window.location.assign(accessSignInPath)
}

const initSignIn = async () => {
	const query = new URLSearchParams(window.location.search)
	const error = query.get('sso_error')
	if (error !== null) {
		ssoError.value = signInErrorText(error)
		query.delete('sso_error')
		const rest = query.toString()
		window.history.replaceState(
			window.history.state,
			'',
			window.location.pathname + (rest ? `?${rest}` : '')
		)
	}
	const ticket = takeSignInTicket()
	if (ticket) {
		ssoLoading.value = true
		try {
			finishLogin(await exchangeSignInTicket(ticket))
		} catch {
			ssoError.value = signInErrorText('invalid')
		} finally {
			ssoLoading.value = false
		}
	}
	try {
		Object.assign(methods, await getSignInMethods())
	} catch {
		// Third-party buttons stay hidden; password login is unaffected.
	}
}

const handleLogin = async () => {
	try {
		await formRef.value?.validate()
		loading.value = true
		const res = await login(toRaw(form))
		finishLogin(res)
	} catch {
		getCode()
	} finally {
		loading.value = false
	}
}

tryRestore().then(restored => {
	if (restored) return
	getCode()
	initSignIn()
})
</script>

<style lang="scss" scoped>
.login-container {
	--text-dark: var(--color-text-1);
	--text-light: var(--color-text-2);
	--accent-green: #25cdb1;
	--accent-purple: #7e6ed5;
	--border-light: #ddd;
}

.login-container {
	display: flex;
	position: relative;
	justify-content: center;
	align-items: center;
	min-height: 100%;
	background: var(--color-bg-3);
	overflow: hidden;
	&::before {
		content: '';
		position: absolute;
		top: -15%;
		right: -15%;
		width: 40vw;
		height: 40vw;
		border-radius: 50%;
		background-color: var(--accent-green);
		z-index: 0;
	}
	&::after {
		content: '';
		position: absolute;
		left: -15%;
		bottom: -15%;
		width: 40vw;
		height: 40vw;
		border-radius: 50%;
		background-color: var(--accent-purple);
		z-index: 0;
	}
}

.login-card {
	width: 100%;
	max-width: 400px;
	background-color: var(--color-bg-1);
	padding: 52px 32px 62px;
	border-radius: 8px;
	box-shadow: 0 4px 20px rgba(0, 0, 0, 0.1);
	z-index: 1;
}

.logo {
	display: flex;
	align-items: center;
	justify-content: center;
	width: 70px;

	&-container {
		display: flex;
		align-items: center;
		justify-content: center;
	}

	&-icon {
		width: 24px;
		height: 24px;
		color: white;
	}

	&-text {
		font-size: 20px;
		font-weight: 600;
		color: var(--text-dark);
	}
}

.login-title {
	margin-top: 0;
	margin-bottom: 32px;
	text-align: center;
	font-weight: 500;
	color: var(--text-dark);
}

.sso-entries {
	margin-top: 8px;
}

.sso-divider {
	font-size: 13px;
	color: var(--text-light);
}

.code {
	width: 120px;
	height: 40px;
	margin-left: 12px;
	border-radius: 4px;
	border: 1px solid #dcdfe6;
	overflow: hidden;
	cursor: pointer;
}
</style>

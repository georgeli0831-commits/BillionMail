<template>
	<div>
		<n-card class="mb-16px" :title="$t('settings.accountSecurity.tab')">
			<p>
				用户名和已设置的登录邮箱共用同一个后台密码。登录后台无需输入邮箱服务的密码。 Google 和
				Cloudflare Access
				都需由管理员在这里绑定后才能登录同一账号，权限不变。系统不会按邮箱自动匹配或创建账号。
			</p>
		</n-card>
		<n-alert v-if="notice" class="mb-16px" :type="noticeType" role="status">{{ notice }}</n-alert>
		<n-alert v-if="state.loadError" class="mb-16px" type="error" role="alert">
			{{ loadErrorText(state) }}
			<n-button class="ml-8px" size="small" :loading="state.loading" @click="load">重试</n-button>
		</n-alert>
		<n-spin :show="state.loading">
			<n-card class="mb-16px" title="登录邮箱">
				<p class="mb-12px">
					设置后，登录时可以用邮箱代替用户名，后台密码不变。邮箱不区分大小写，不能与其他账号的邮箱或用户名相同。
				</p>
				<n-space align="center">
					<n-input
						v-model:value="emailInput"
						class="w-320px"
						placeholder="name@example.com"
						:input-props="{ autocomplete: 'email', 'aria-label': '登录邮箱' }" />
					<n-button
						type="primary"
						:disabled="
							!state.loaded ||
							!emailInput ||
							emailInput.trim().toLowerCase() === state.email ||
							busy !== ''
						"
						:loading="busy === 'email'"
						@click="ask('email', 'email')">
						保存
					</n-button>
				</n-space>
				<p class="mt-8px">当前：{{ state.loaded ? state.email || '未设置' : '未读取' }}</p>
			</n-card>
			<n-card title="第三方登录">
				<n-list>
					<n-list-item v-for="item in rows" :key="item.provider">
						<n-thing :title="item.label">
							<template #description>
								<span v-if="!state.loaded">未读取</span>
								<span v-else-if="!item.configured"
									>尚未配置（管理员可在下方“登录方式配置”中填写并启用）</span
								>
								<span v-else-if="item.bound">已绑定{{ item.email ? `：${item.email}` : '' }}</span>
								<span v-else>未绑定</span>
							</template>
						</n-thing>
						<template #suffix>
							<n-button
								v-if="item.bound"
								size="small"
								:disabled="!state.loaded || busy !== ''"
								:loading="busy === item.provider"
								@click="ask(item.provider, 'unbind')">
								解绑
							</n-button>
							<n-button
								v-else
								size="small"
								type="primary"
								:disabled="!state.loaded || !item.configured || busy !== ''"
								:loading="busy === item.provider"
								@click="ask(item.provider, 'bind')">
								绑定
							</n-button>
						</template>
					</n-list-item>
				</n-list>
			</n-card>
		</n-spin>
		<sso-settings-card class="mt-16px" @saved="load" />
		<n-modal
			v-model:show="confirmVisible"
			preset="dialog"
			:title="confirmTitle"
			positive-text="确认"
			negative-text="取消"
			:positive-button-props="{ disabled: !password }"
			@positive-click="confirm"
			@after-leave="password = ''">
			<n-input
				v-model:value="password"
				type="password"
				show-password-on="click"
				placeholder="当前登录密码"
				:input-props="{ autocomplete: 'current-password' }" />
		</n-modal>
	</div>
</template>

<script setup lang="ts">
// Okwhip modification, 2026-11-30: explicit third-party sign-in binding.
import {
	commitBind,
	getBoundIdentities,
	prepareAccessBind,
	setLoginEmail,
	signInErrorText,
	startGoogleBind,
	takeBindTicket,
	unbindIdentity,
	type BoundIdentity,
} from '@/api/modules/okwhip-auth'
import { initialSecurityState, loadErrorText, loadSecurity } from './state'
import SsoSettingsCard from './sso-settings.vue'

type Provider = BoundIdentity['provider']
type Action = 'bind' | 'unbind' | 'email'
const state = reactive(initialSecurityState())
const busy = ref<Provider | 'email' | ''>(''),
	notice = ref(''),
	noticeType = ref<'success' | 'warning'>('success')
const emailInput = ref('')

const rows = computed(() =>
	(
		[
			{ provider: 'google', label: 'Google', configured: state.methods.google },
			{
				provider: 'cloudflare_access',
				label: 'Cloudflare Access',
				configured: state.methods.access,
			},
		] as const
	).map(row => {
		const found = state.identities.find(item => item.provider === row.provider)
		return { ...row, bound: Boolean(found), email: found?.email || '' }
	})
)

async function load() {
	if (await loadSecurity(state, getBoundIdentities)) emailInput.value = state.email
}

const confirmVisible = ref(false),
	password = ref(''),
	pendingProvider = ref<Provider | 'email'>('google'),
	pendingAction = ref<Action>('bind')

const confirmTitle = computed(
	() =>
		({
			bind: '绑定前请确认当前密码',
			unbind: '解绑前请确认当前密码',
			email: '修改登录邮箱前请确认当前密码',
		})[pendingAction.value]
)

function ask(provider: Provider | 'email', action: Action) {
	pendingProvider.value = provider
	pendingAction.value = action
	password.value = ''
	confirmVisible.value = true
}

function confirm() {
	const current = password.value
	password.value = ''
	if (pendingAction.value === 'email') saveEmail(current)
	else if (pendingAction.value === 'bind') bind(pendingProvider.value as Provider, current)
	else unbind(pendingProvider.value as Provider, current)
}

async function saveEmail(current: string) {
	busy.value = 'email'
	try {
		const { email } = await setLoginEmail(emailInput.value, current)
		state.email = email
		emailInput.value = email
	} catch {
		// The request layer shows the server's message; keep the input for retry.
	} finally {
		busy.value = ''
	}
}

async function bind(provider: Provider, current: string) {
	busy.value = provider
	try {
		const { url } =
			provider === 'google' ? await startGoogleBind(current) : await prepareAccessBind(current)
		window.location.assign(url)
	} catch {
		busy.value = ''
	}
}

async function unbind(provider: Provider, current: string) {
	busy.value = provider
	try {
		await unbindIdentity(provider, current)
		await load()
	} catch {
		// The request layer shows the server's message; state is unchanged.
	} finally {
		busy.value = ''
	}
}

onMounted(async () => {
	const query = new URLSearchParams(window.location.search)
	const error = query.get('bind_error') ?? query.get('sso_error')
	if (error !== null) {
		noticeType.value = 'warning'
		notice.value = signInErrorText(error)
		window.history.replaceState(window.history.state, '', window.location.pathname)
	}
	// After the provider round trip, commit with this page's current session.
	const ticket = takeBindTicket()
	if (ticket) {
		try {
			await commitBind(ticket)
			noticeType.value = 'success'
			notice.value = '已绑定。'
		} catch {
			noticeType.value = 'warning'
			notice.value = signInErrorText('session')
		}
	}
	await load()
})
</script>

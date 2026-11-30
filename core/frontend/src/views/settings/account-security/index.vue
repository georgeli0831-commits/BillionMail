<template>
	<div>
		<n-card class="mb-16px" :title="$t('settings.accountSecurity.tab')">
			<p>
				账号密码、邮箱密码、Google 与 Cloudflare Access
				都登录同一个后台账号，权限不变。第三方身份必须由管理员在这里明确绑定后才能登录，不会按邮箱自动匹配或自动创建账号。
			</p>
		</n-card>
		<n-alert v-if="notice" class="mb-16px" :type="noticeType" role="status">{{ notice }}</n-alert>
		<n-spin :show="loading">
			<n-card>
				<n-list>
					<n-list-item v-for="item in rows" :key="item.provider">
						<n-thing :title="item.label">
							<template #description>
								<span v-if="!item.configured">尚未配置（需在本机部署配置中填写后才能启用）</span>
								<span v-else-if="item.bound">已绑定{{ item.email ? `：${item.email}` : '' }}</span>
								<span v-else>未绑定</span>
							</template>
						</n-thing>
						<template #suffix>
							<n-button
								v-if="item.bound"
								size="small"
								:loading="busy === item.provider"
								@click="ask(item.provider, 'unbind')">
								解绑
							</n-button>
							<n-button
								v-else
								size="small"
								type="primary"
								:disabled="!item.configured || busy !== ''"
								:loading="busy === item.provider"
								@click="ask(item.provider, 'bind')">
								绑定
							</n-button>
						</template>
					</n-list-item>
				</n-list>
			</n-card>
		</n-spin>
		<n-modal
			v-model:show="confirmVisible"
			preset="dialog"
			:title="pendingAction === 'bind' ? '绑定前请确认当前密码' : '解绑前请确认当前密码'"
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
	getBoundIdentities,
	prepareAccessBind,
	signInErrorText,
	startGoogleBind,
	unbindIdentity,
	type BoundIdentity,
	type SignInMethods,
} from '@/api/modules/okwhip-auth'

type Provider = BoundIdentity['provider']
const loading = ref(true),
	busy = ref<Provider | ''>(''),
	notice = ref(''),
	noticeType = ref<'success' | 'warning'>('success')
const methods = ref<SignInMethods>({ password: true, google: false, access: false })
const identities = ref<BoundIdentity[]>([])

const rows = computed(() =>
	(
		[
			{ provider: 'google', label: 'Google', configured: methods.value.google },
			{
				provider: 'cloudflare_access',
				label: 'Cloudflare Access',
				configured: methods.value.access,
			},
		] as const
	).map(row => {
		const found = identities.value.find(item => item.provider === row.provider)
		return { ...row, bound: Boolean(found), email: found?.email || '' }
	})
)

async function load() {
	loading.value = true
	try {
		const data = await getBoundIdentities()
		methods.value = data.methods
		identities.value = data.identities || []
	} finally {
		loading.value = false
	}
}

const confirmVisible = ref(false),
	password = ref(''),
	pendingProvider = ref<Provider>('google'),
	pendingAction = ref<'bind' | 'unbind'>('bind')

function ask(provider: Provider, action: 'bind' | 'unbind') {
	pendingProvider.value = provider
	pendingAction.value = action
	password.value = ''
	confirmVisible.value = true
}

function confirm() {
	const current = password.value
	password.value = ''
	if (pendingAction.value === 'bind') bind(pendingProvider.value, current)
	else unbind(pendingProvider.value, current)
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
	} finally {
		busy.value = ''
	}
}

onMounted(() => {
	const query = new URLSearchParams(window.location.search)
	const bound = query.get('bound')
	const error = query.get('bind_error') ?? query.get('sso_error')
	if (bound) {
		noticeType.value = 'success'
		notice.value = bound === 'google' ? '已绑定 Google。' : '已绑定 Cloudflare Access。'
	} else if (error !== null) {
		noticeType.value = 'warning'
		notice.value = signInErrorText(error)
	}
	if (bound || error !== null)
		window.history.replaceState(window.history.state, '', window.location.pathname)
	load()
})
</script>

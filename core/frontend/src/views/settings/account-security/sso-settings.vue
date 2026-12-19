<template>
	<n-card class="sso-settings" title="登录方式配置（管理员）">
		<p class="mb-12px">
			这里只保存配置，不会联系 Google 或
			Cloudflare。默认不启用：填写完整并打开开关后，登录页才会出现对应入口。
			任何第三方身份仍须先在上方明确绑定到后台账号才能登录。Client Secret
			加密保存，保存后不会再显示。
		</p>
		<n-alert v-if="loadError" class="mb-12px" type="error" role="alert">
			{{ loadError }}
			<n-button class="ml-8px" size="small" :loading="loading" @click="load">重试</n-button>
		</n-alert>
		<n-spin :show="loading">
			<n-form label-placement="top" :disabled="!view || busy">
				<n-h4 class="mt-0">Google</n-h4>
				<p class="mb-8px">
					状态：{{ view ? sourceText(view.google.source, view.google.available) : '未读取' }}
				</p>
				<template v-if="view && view.google.source !== 'deployment'">
					<n-form-item label="在 Google Cloud 控制台登记的回调地址（Authorized redirect URI）">
						<n-input
							:value="view.google.redirect_url || '请先在部署配置中设置控制台公开地址'"
							readonly />
					</n-form-item>
					<n-form-item label="Client ID">
						<n-input
							v-model:value="form.googleClientId"
							placeholder="xxxxxxxxxxxx-xxxxxxxx.apps.googleusercontent.com"
							:input-props="{ autocomplete: 'off', spellcheck: false }" />
					</n-form-item>
					<n-form-item label="Client Secret">
						<n-input
							v-model:value="form.googleSecret"
							type="password"
							show-password-on="click"
							:placeholder="view.google.has_secret ? '已保存（留空表示不修改）' : '尚未保存'"
							:input-props="{ autocomplete: 'new-password', spellcheck: false }" />
					</n-form-item>
					<n-space class="mb-16px" align="center">
						<n-checkbox v-if="view.google.has_secret" v-model:checked="form.clearGoogleSecret">
							删除已保存的 Secret
						</n-checkbox>
						<n-switch v-model:value="form.googleEnabled" />
						<span>启用 Google 登录</span>
					</n-space>
				</template>
				<n-h4>Cloudflare Access</n-h4>
				<p class="mb-8px">
					状态：{{ view ? sourceText(view.access.source, view.access.available) : '未读取' }}
				</p>
				<template v-if="view && view.access.source !== 'deployment'">
					<n-form-item label="Access 需保护的登录地址">
						<n-input
							:value="view.access.login_path || '请先在部署配置中设置控制台公开地址'"
							readonly />
					</n-form-item>
					<n-form-item label="Access 还需保护的绑定地址">
						<n-input
							:value="
								view.access.login_path?.replace(/\/login$/, '/bind') ||
								'请先在部署配置中设置控制台公开地址'
							"
							readonly />
					</n-form-item>
					<n-form-item label="团队域名">
						<n-input
							v-model:value="form.accessTeamDomain"
							placeholder="your-team.cloudflareaccess.com"
							:input-props="{ autocomplete: 'off', spellcheck: false }" />
					</n-form-item>
					<n-form-item label="应用 AUD（64 位十六进制）">
						<n-input
							v-model:value="form.accessAud"
							:input-props="{ autocomplete: 'off', spellcheck: false }" />
					</n-form-item>
					<n-space class="mb-16px" align="center">
						<n-switch v-model:value="form.accessEnabled" />
						<span>启用 Cloudflare Access 登录</span>
					</n-space>
				</template>
				<n-h4>允许登录的身份</n-h4>
				<n-radio-group v-model:value="form.perProvider" aria-label="登录邮箱限制">
					<n-space>
						<n-radio :value="false">共用名单</n-radio>
						<n-radio :value="true">分别指定邮箱</n-radio>
					</n-space>
				</n-radio-group>
				<template v-if="form.perProvider">
					<p class="my-12px">
						每种登录方式只允许一个完整邮箱。留空的方式禁止绑定和登录。保存名单后，还需在上方绑定对应账号。
					</p>
					<n-form-item label="Google 登录邮箱">
						<n-input
							v-model:value="form.googleEmail"
							placeholder="留空将禁止 Google 登录"
							:input-props="{ ...emailProps, 'aria-label': 'Google 登录邮箱' }" />
					</n-form-item>
					<n-form-item label="Cloudflare Access 登录邮箱">
						<n-input
							v-model:value="form.accessEmail"
							placeholder="留空将禁止 Cloudflare Access 登录"
							:input-props="{ ...emailProps, 'aria-label': 'Cloudflare Access 登录邮箱' }" />
					</n-form-item>
				</template>
				<n-form-item v-else class="mt-12px" label="每行一个邮箱或 @域名。留空仅检查绑定。">
					<n-input
						v-model:value="form.allowedEmails"
						type="textarea"
						:autosize="{ minRows: 2, maxRows: 6 }"
						placeholder="owner@example.com&#10;@example.com" />
				</n-form-item>
				<n-alert v-if="warning" class="mb-12px" role="alert" type="warning">
					{{ warning }}
				</n-alert>
				<n-button
					type="primary"
					:disabled="!view || busy || !!warning"
					:loading="busy"
					@click="confirmVisible = true">
					保存配置
				</n-button>
			</n-form>
		</n-spin>
		<n-modal
			v-model:show="confirmVisible"
			style="max-width: calc(100vw - 24px)"
			preset="dialog"
			title="保存前请确认当前密码"
			positive-text="确认"
			negative-text="取消"
			:positive-button-props="{ disabled: !password || !!warning || busy }"
			@positive-click="save"
			@after-leave="password = ''">
			<p v-if="form.perProvider" class="mb-12px" style="overflow-wrap: anywhere">
				Google {{ form.googleEmail.trim() ? '仅允许 ' + form.googleEmail.trim() : '禁止登录'
				}}<br />
				Cloudflare Access
				{{ form.accessEmail.trim() ? '仅允许 ' + form.accessEmail.trim() : '禁止登录' }}
			</p>
			<p v-else-if="wasPerProvider" class="mb-12px">
				将取消各登录方式的单独限制，改用共用名单。名单为空时仅检查账号绑定。
			</p>
			<n-input
				v-model:value="password"
				type="password"
				show-password-on="click"
				placeholder="当前登录密码"
				:input-props="{ autocomplete: 'current-password' }" />
		</n-modal>
	</n-card>
</template>

<script setup lang="ts">
// Okwhip modification, 2026-12-01: owner configuration of optional sign-in.
import { getSsoSettings, saveSsoSettings, type SsoSettings } from '@/api/modules/okwhip-auth'
import { useGlobalStore } from '@/store'
import { emptySsoForm, formFromSettings, policyError, savePayload, sourceText } from './sso-form'

const emit = defineEmits<{ saved: [] }>()
const view = ref<SsoSettings | null>(null)
const form = reactive(emptySsoForm())
const warning = computed(() => policyError(form))
const wasPerProvider = ref(false)
const emailProps = { autocomplete: 'off', spellcheck: false, inputmode: 'email' } as const
const loading = ref(true),
	loadError = ref(''),
	busy = ref(false),
	confirmVisible = ref(false),
	password = ref('')

function displaySettings(data: SsoSettings) {
	const values = formFromSettings(data)
	Object.assign(form, values)
	wasPerProvider.value = values.perProvider
	view.value = data
	loadError.value = ''
}

async function load() {
	loading.value = true
	try {
		displaySettings(await getSsoSettings())
	} catch {
		view.value = null
		loadError.value = '读取登录方式配置失败（仅管理员可查看）。请重试。'
	} finally {
		loading.value = false
	}
}

async function save() {
	if (!view.value || busy.value || warning.value || !password.value) return false
	const current = password.value
	password.value = ''
	busy.value = true
	try {
		const data = await saveSsoSettings(savePayload(form, current))
		try {
			displaySettings(data)
		} catch {
			view.value = null
			loadError.value = '无法核对保存后的登录限制，请重新读取。'
			return
		}
		emit('saved')
	} catch {
		// The request layer shows the server's message; the form keeps its values.
	} finally {
		form.googleSecret = ''
		busy.value = false
	}
}

const layout = useGlobalStore()
const compact = window.matchMedia('(max-width: 640px)')
let autoCollapsed = false
function fitSidebar() {
	if (compact.matches && !layout.isCollapse) {
		layout.setCollapse()
		autoCollapsed = true
	} else if (!compact.matches) restoreSidebar()
}
function restoreSidebar() {
	if (autoCollapsed && layout.isCollapse) layout.setCollapse()
	autoCollapsed = false
}
onMounted(() => {
	fitSidebar()
	compact.addEventListener('change', fitSidebar)
	load()
})
onUnmounted(() => {
	compact.removeEventListener('change', fitSidebar)
	restoreSidebar()
})
</script>

<style scoped>
/* Limit the desktop minimum-width exception to the account security page. */
:global(body:has(.sso-settings)) {
	min-width: 0;
}
@media (max-width: 640px) {
	:global(.p-24px:has(.sso-settings)) {
		padding: 10px;
		overflow-wrap: anywhere;
	}
	:global(.p-24px:has(.sso-settings) .n-card > .n-card__content),
	:global(.p-24px:has(.sso-settings) .n-card > .n-card-header) {
		padding-inline: 12px;
	}
	:global(.p-24px:has(.sso-settings) .w-320px) {
		max-width: calc(100vw - 112px);
	}
	:global(body:has(.sso-settings) .n-layout-header) {
		padding-inline: 6px;
	}
	:global(body:has(.sso-settings) .header-left > :not(:first-child)) {
		display: none;
	}
	:global(body:has(.sso-settings) .header-right) {
		gap: 2px;
	}
	:global(body:has(.sso-settings) .n-layout-header .icon-btn) {
		width: 32px;
	}
}
</style>

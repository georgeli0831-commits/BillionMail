<template>
	<n-card title="登录方式配置（管理员）">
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
					<n-form-item label="Access 应用只需保护这一路径">
						<n-input
							:value="view.access.login_path || '请先在部署配置中设置控制台公开地址'"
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
				<n-form-item label="允许登录的身份（可选，每行一个邮箱或 @域名；留空表示只看绑定）">
					<n-input
						v-model:value="form.allowedEmails"
						type="textarea"
						:autosize="{ minRows: 2, maxRows: 6 }"
						placeholder="owner@example.com&#10;@example.com" />
				</n-form-item>
				<n-button
					type="primary"
					:disabled="!view || busy"
					:loading="busy"
					@click="confirmVisible = true">
					保存配置
				</n-button>
			</n-form>
		</n-spin>
		<n-modal
			v-model:show="confirmVisible"
			preset="dialog"
			title="保存前请确认当前密码"
			positive-text="确认"
			negative-text="取消"
			:positive-button-props="{ disabled: !password }"
			@positive-click="save"
			@after-leave="password = ''">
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
import { emptySsoForm, formFromSettings, savePayload, sourceText } from './sso-form'

const emit = defineEmits<{ saved: [] }>()
const view = ref<SsoSettings | null>(null)
const form = reactive(emptySsoForm())
const loading = ref(true),
	loadError = ref(''),
	busy = ref(false),
	confirmVisible = ref(false),
	password = ref('')

async function load() {
	loading.value = true
	try {
		const data = await getSsoSettings()
		if (!data || !data.google || !data.access) throw new Error('invalid')
		view.value = data
		Object.assign(form, formFromSettings(data))
		loadError.value = ''
	} catch {
		loadError.value = '读取登录方式配置失败（仅管理员可查看）。请重试。'
	} finally {
		loading.value = false
	}
}

async function save() {
	const current = password.value
	password.value = ''
	busy.value = true
	try {
		const data = await saveSsoSettings(savePayload(form, current))
		view.value = data
		Object.assign(form, formFromSettings(data))
		emit('saved')
	} catch {
		// The request layer shows the server's message; the form keeps its values.
	} finally {
		form.googleSecret = ''
		busy.value = false
	}
}

onMounted(load)
</script>

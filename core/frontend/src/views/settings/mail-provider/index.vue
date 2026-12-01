<template>
	<n-card title="HTTPS 邮件服务（管理员）">
		<p class="mb-12px">
			用 HTTPS 邮件服务（Resend）代替 SMTP 发送控制台邮件。默认未配置、未启用。API Key
			加密保存，保存后不再显示。启用后所有发信改走这里、不会回落到 SMTP；只能用下面列出、已在服务商验证过的域名作为发件人。真实发出还需要运维打开全局发信开关和
			HTTPS 出网代理，当前两者都由部署控制，这个页面改不了。
		</p>
		<n-alert v-if="loadError" type="error" class="mb-12px" role="alert"
			>{{ loadError }}
			<n-button class="ml-8px" size="small" :loading="loading" @click="load">重试</n-button></n-alert
		>
		<n-spin :show="loading">
			<ul class="mb-12px pl-20px">
				<li v-for="line in providerStatus(view)" :key="line">{{ line }}</li>
			</ul>
			<n-form label-placement="top" :disabled="!view || busy">
				<n-form-item label="服务商"><n-input value="Resend（api.resend.com）" readonly /></n-form-item>
				<n-form-item label="API Key（只需发送权限 Sending access）"
					><n-input
						v-model:value="form.apiKey"
						type="password"
						show-password-on="click"
						:placeholder="view?.has_api_key ? '已保存（留空表示不修改）' : '尚未保存'"
						:input-props="{ autocomplete: 'new-password' }"
				/></n-form-item>
				<n-form-item label="允许的发件域名（每行一个，最多 10 个）"
					><n-input
						v-model:value="form.domains"
						type="textarea"
						:autosize="{ minRows: 2, maxRows: 6 }"
						placeholder="example.com"
				/></n-form-item>
				<n-space vertical class="mb-16px">
					<n-checkbox v-if="view?.has_api_key" v-model:checked="form.clearAPIKey">删除已保存的 API Key</n-checkbox>
					<n-space align="center"
						><n-switch v-model:value="form.enabled" /><span>启用 HTTPS 发信（替代 SMTP）</span></n-space
					>
				</n-space>
				<n-button type="primary" :disabled="!view || busy" :loading="busy" @click="confirmVisible = true"
					>保存配置</n-button
				>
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
// Okwhip modification, 2026-12-01: owner configuration of the HTTPS email provider.
import {
	getMailProviderSettings,
	saveMailProviderSettings,
	type MailProviderSettings,
} from '@/api/modules/mail-provider'
import { emptyProviderForm, formFromProvider, providerPayload, providerStatus } from './form'

const view = ref<MailProviderSettings | null>(null)
const form = reactive(emptyProviderForm())
const loading = ref(true),
	loadError = ref(''),
	busy = ref(false),
	confirmVisible = ref(false),
	password = ref('')

async function load() {
	loading.value = true
	try {
		const data = await getMailProviderSettings()
		if (!data || typeof data.ready !== 'boolean') throw new Error('invalid')
		view.value = data
		Object.assign(form, formFromProvider(data))
		loadError.value = ''
	} catch {
		loadError.value = '读取 HTTPS 邮件服务配置失败（仅管理员可查看）。请重试。'
	} finally {
		loading.value = false
	}
}

async function save() {
	const current = password.value
	password.value = ''
	busy.value = true
	try {
		const data = await saveMailProviderSettings(providerPayload(form, current))
		view.value = data
		Object.assign(form, formFromProvider(data))
	} catch {
		// The request layer shows the server's message.
	} finally {
		form.apiKey = ''
		busy.value = false
	}
}

onMounted(load)
</script>

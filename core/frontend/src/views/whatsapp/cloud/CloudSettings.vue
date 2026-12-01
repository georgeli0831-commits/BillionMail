<template>
	<n-card title="WhatsApp 官方接口配置（管理员）" size="small">
		<p class="mb-12px">
			使用 Meta 官方 WhatsApp Business Cloud API（Graph {{ view?.graph_version || 'v26.0' }}）。默认未配置、不接收也不发送。访问令牌和
			App Secret 加密保存，保存后不再显示。真实发送另有开关，默认关闭；只能在对方最近 24 小时内发来消息后，人工回复已保存的文字草稿。
		</p>
		<n-alert v-if="loadError" type="error" class="mb-12px" role="alert"
			>{{ loadError }}
			<n-button class="ml-8px" size="small" :loading="loading" @click="load">重试</n-button></n-alert
		>
		<n-alert v-if="verifyToken" type="warning" class="mb-12px" role="status"
			>Webhook 验证令牌只显示这一次，请复制到 Meta 后台的 Verify token：<code class="break-all">{{
				verifyToken
			}}</code></n-alert
		>
		<n-spin :show="loading">
			<p class="mb-8px">状态：{{ connectionText(view) }}</p>
			<n-form label-placement="top" :disabled="!view || busy">
				<n-form-item label="在 Meta 后台登记的回调地址（Callback URL）"
					><n-input :value="view?.webhook_url || '请先在部署配置中设置控制台公开地址'" readonly
				/></n-form-item>
				<n-form-item label="Phone Number ID"
					><n-input v-model:value="form.phoneNumberID" :input-props="{ autocomplete: 'off', inputmode: 'numeric' }"
				/></n-form-item>
				<n-form-item label="WhatsApp Business Account ID"
					><n-input v-model:value="form.wabaID" :input-props="{ autocomplete: 'off', inputmode: 'numeric' }"
				/></n-form-item>
				<n-form-item label="App Secret（用于校验 Webhook 签名）"
					><n-input
						v-model:value="form.appSecret"
						type="password"
						show-password-on="click"
						:placeholder="view?.has_app_secret ? '已保存（留空表示不修改）' : '尚未保存'"
						:input-props="{ autocomplete: 'new-password' }"
				/></n-form-item>
				<n-form-item label="System User 访问令牌（仅发送需要）"
					><n-input
						v-model:value="form.accessToken"
						type="password"
						show-password-on="click"
						:placeholder="view?.has_access_token ? '已保存（留空表示不修改）' : '尚未保存'"
						:input-props="{ autocomplete: 'new-password' }"
				/></n-form-item>
				<n-space vertical class="mb-16px">
					<n-checkbox v-if="view?.has_access_token" v-model:checked="form.clearAccessToken"
						>删除已保存的访问令牌</n-checkbox
					>
					<n-checkbox v-if="view?.has_verify_token" v-model:checked="form.regenerateVerifyToken"
						>重新生成 Webhook 验证令牌（旧令牌立即失效）</n-checkbox
					>
					<n-space align="center"><n-switch v-model:value="form.enabled" /><span>启用接收（Webhook）</span></n-space>
					<n-space align="center"
						><n-switch v-model:value="form.sendEnabled" :disabled="!form.enabled" /><span
							>允许真实发送（每条仍需人工点击确认）</span
						></n-space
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
// Okwhip modification, 2026-12-01: owner configuration of the official API.
import { getCloudSettings, saveCloudSettings, type CloudSettings } from '@/api/modules/whatsapp-cloud'
import { cloudPayload, connectionText, emptyCloudForm, formFromCloud } from './form'

const emit = defineEmits<{ saved: [view: CloudSettings] }>()
const view = ref<CloudSettings | null>(null)
const form = reactive(emptyCloudForm())
const loading = ref(true),
	loadError = ref(''),
	busy = ref(false),
	confirmVisible = ref(false),
	password = ref(''),
	verifyToken = ref('')

async function load() {
	loading.value = true
	try {
		const data = await getCloudSettings()
		if (!data || typeof data.receive_ready !== 'boolean') throw new Error('invalid')
		view.value = data
		Object.assign(form, formFromCloud(data))
		loadError.value = ''
	} catch {
		loadError.value = '读取 WhatsApp 官方接口配置失败（仅管理员可查看）。请重试。'
	} finally {
		loading.value = false
	}
}

async function save() {
	const current = password.value
	password.value = ''
	busy.value = true
	try {
		const data = await saveCloudSettings(cloudPayload(form, current))
		verifyToken.value = data.verify_token || ''
		view.value = { ...data, verify_token: undefined }
		Object.assign(form, formFromCloud(data))
		emit('saved', view.value)
	} catch {
		// The request layer shows the server's message.
	} finally {
		form.accessToken = ''
		form.appSecret = ''
		busy.value = false
	}
}

onMounted(load)
</script>

<template>
	<n-card title="HTTPS 邮件服务（管理员）">
		<p class="mb-12px">
			用 HTTPS 邮件服务（Resend）代替 SMTP 发送控制台邮件。默认未配置、未启用。API Key
			加密保存，保存后不再显示。启用后所有发信改走这里、不会回落到
			SMTP；只能用下面列出、已在服务商验证过的域名作为发件人。真实发出还需要运维打开全局发信开关和
			HTTPS 出网代理，当前两者都由部署控制，这个页面改不了。
		</p>
		<n-alert v-if="loadError" type="error" class="mb-12px" role="alert"
			>{{ loadError }}
			<n-button class="ml-8px" size="small" :loading="loading" @click="load"
				>重试</n-button
			></n-alert
		>
		<n-spin :show="loading">
			<ul class="mb-12px pl-20px">
				<li v-for="line in providerStatus(view)" :key="line">{{ line }}</li>
			</ul>
			<n-form label-placement="top" :disabled="!view || busy">
				<n-form-item label="服务商"
					><n-input value="Resend（api.resend.com）" readonly
				/></n-form-item>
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
				<n-h3>群发发件身份</n-h3>
				<p class="mb-12px">
					发件邮箱须使用已在 Resend 验证并列在上方的域名。请先实际测试回复地址能收信，再勾选确认。
				</p>
				<n-card v-for="(sender, index) in form.senders" :key="index" class="mb-12px" size="small">
					<n-grid cols="1 s:3" responsive="screen" :x-gap="12">
						<n-form-item-gi label="发件邮箱">
							<n-input
								v-model:value="sender.email"
								:maxlength="254"
								:input-props="{ type: 'email', autocomplete: 'off' }"
								placeholder="sales@example.com"
								@update:value="sender.reply_confirmed = false" />
						</n-form-item-gi>
						<n-form-item-gi label="发件显示名">
							<n-input v-model:value="sender.display_name" :maxlength="80" />
						</n-form-item-gi>
						<n-form-item-gi label="回复地址">
							<n-input
								v-model:value="sender.reply_to"
								:maxlength="254"
								:input-props="{ type: 'email', autocomplete: 'off' }"
								@update:value="sender.reply_confirmed = false" />
						</n-form-item-gi>
					</n-grid>
					<n-space align="center" justify="space-between">
						<n-checkbox
							v-model:checked="sender.reply_confirmed"
							:disabled="!view || busy || !sender.reply_to">
							已确认回复地址可以收信
						</n-checkbox>
						<n-button size="small" :disabled="!view || busy" @click="form.senders.splice(index, 1)"
							>移除</n-button
						>
					</n-space>
				</n-card>
				<n-button
					class="mb-16px"
					size="small"
					:disabled="!view || busy || form.senders.length >= MAX_SENDER_IDENTITIES"
					@click="form.senders.push(emptySender())"
					>添加发件身份</n-button
				>
				<n-form-item label="默认发件人">
					<n-select
						v-model:value="form.defaultSender"
						:options="senderOptions"
						:disabled="!view || busy || !senderOptions.length"
						clearable
						placeholder="选择已确认的发件身份"
						aria-label="默认发件人" />
					<template #feedback>只有一个已确认的发件身份时，新建邮件会自动使用它。</template>
				</n-form-item>
				<n-form-item label="企业邮寄地址">
					<n-input
						v-model:value="form.postalAddress"
						type="textarea"
						:maxlength="600"
						:autosize="{ minRows: 2, maxRows: 4 }"
						:input-props="{ 'aria-label': '企业邮寄地址' }"
						placeholder="街道或邮政信箱、城市、州／省、邮编、国家／地区" />
					<template #feedback
						>填写能接收纸质邮件的企业地址。保存后，群发邮件页脚会使用这个地址。</template
					>
				</n-form-item>
				<n-space vertical class="mb-16px">
					<n-checkbox v-if="view?.has_api_key" v-model:checked="form.clearAPIKey"
						>删除已保存的 API Key</n-checkbox
					>
					<n-space align="center"
						><n-switch v-model:value="form.enabled" /><span
							>启用 HTTPS 发信（替代 SMTP）</span
						></n-space
					>
				</n-space>
				<n-button
					type="primary"
					:disabled="!view || busy"
					:loading="busy"
					@click="confirmVisible = true"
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
import {
	confirmedSenderOptions,
	emptyProviderForm,
	emptySender,
	formFromProvider,
	MAX_SENDER_IDENTITIES,
	providerPayload,
	providerStatus,
} from './form'

const view = ref<MailProviderSettings | null>(null)
const form = reactive(emptyProviderForm())
const senderOptions = computed(() => confirmedSenderOptions(form.senders))
const loading = ref(true),
	loadError = ref(''),
	busy = ref(false),
	confirmVisible = ref(false),
	password = ref('')

watch(senderOptions, options => {
	if (form.defaultSender && !options.some(option => option.value === form.defaultSender))
		form.defaultSender = null
})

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

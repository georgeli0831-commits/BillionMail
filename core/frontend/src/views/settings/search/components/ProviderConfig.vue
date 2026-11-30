<template>
	<n-card :title="`${providerLabel(provider)} · 独立 API 配置`" class="mt-20px">
		<n-spin :show="loading">
			<p>
				保存只更新当前提供方的独立配置，不证明 API
				可用，不会调用外部服务。使用下方临时测试明确发起一次请求；每家 Key 互不代用。
			</p>
			<n-alert v-if="error" type="error" class="mb-12px" role="alert">{{ error }}</n-alert>
			<n-alert v-if="notice" type="info" class="mb-12px" role="status">{{ notice }}</n-alert>
			<n-form label-placement="top" :disabled="busy || loading || !loaded">
				<n-form-item label="启用外部搜索"><n-switch v-model:value="enabled" /></n-form-item>
				<n-form-item :label="`${providerLabel(provider)} API Key`">
					<n-input
						v-model:value="apiKey"
						type="password"
						show-password-on="click"
						autocomplete="new-password"
						:placeholder="hasApiKey ? '已配置；留空保留原 Key' : '尚未配置 API Key'" />
				</n-form-item>
				<n-form-item v-if="provider === 'brave'" label="结果存储权利（只读）">
					<n-tag :type="storageRightsConfirmed ? 'success' : 'warning'">{{
						storageRightsConfirmed ? '后台已确认' : '待后台确认'
					}}</n-tag>
				</n-form-item>
				<p v-if="provider === 'brave'">
					需先提供书面套餐名称和确认日期，再由后台核对并配置结果存储权利；本页不能修改此状态。
				</p>
				<p v-if="provider !== 'brave'">当前仅支持临时结果，不持久保存客户或联系方式。</p>
			</n-form>
			<p>
				当前编辑：{{ enabled ? '已启用' : '未启用' }} · Key {{ hasApiKey ? '已保存' : '未配置' }} ·
				<span v-if="provider === 'brave'"
					>存储权利{{ storageRightsConfirmed ? '已确认' : '未确认' }} ·
				</span>
				服务器状态：{{ statusText }}
			</p>
			<n-space
				><n-button
					type="primary"
					:loading="busy"
					:disabled="!loaded || loading || busy"
					@click="save"
					>保存搜索配置</n-button
				><n-button :disabled="busy || loading" @click="load">重新读取状态</n-button></n-space
			>
		</n-spin>
	</n-card>
</template>
<script setup lang="ts">
import { instance } from '@/api'
import { keyUpdate } from '../../ai-model/providers'
import { providerLabel } from '../providers'
import type { LocalSearchConfig, SearchProvider } from '@/types/local-search'
const props = defineProps<{ provider: SearchProvider }>()
const enabled = ref(false),
	hasApiKey = ref(false),
	apiKey = ref(''),
	storageRightsConfirmed = ref(false)
const loading = ref(false),
	busy = ref(false),
	loaded = ref(false),
	status = ref(''),
	error = ref(''),
	notice = ref('')
const statusText = computed(() => {
	if (!status.value) return '未读取'
	if (status.value === 'configured') return '已保存配置（待测试）'
	return status.value === 'not_configured' ? '尚未就绪' : '状态未知'
})
let active = true
function apply(value: LocalSearchConfig) {
	if (
		value?.provider !== props.provider ||
		typeof value.status !== 'string' ||
		[value.enabled, value.hasApiKey, value.storageRightsConfirmed].some(
			item => typeof item !== 'boolean'
		)
	)
		throw new Error('invalid')
	enabled.value = value.enabled
	hasApiKey.value = value.hasApiKey
	storageRightsConfirmed.value = value.storageRightsConfirmed
	status.value = value.status
	apiKey.value = ''
	loaded.value = true
}
async function load() {
	loading.value = true
	error.value = ''
	notice.value = ''
	loaded.value = false
	apiKey.value = ''
	try {
		const value = await instance.post<LocalSearchConfig, LocalSearchConfig>(
			'/askai/local_search/get_config',
			{ provider: props.provider }
		)
		if (active) apply(value)
	} catch {
		if (active)
			error.value = '搜索配置不可读取；本地功能 profile 未启用或服务暂不可用。不会展示模拟状态。'
	} finally {
		if (active) loading.value = false
	}
}
async function save() {
	if (busy.value || !loaded.value) return
	busy.value = true
	error.value = ''
	notice.value = ''
	try {
		const value = await instance.post<LocalSearchConfig, LocalSearchConfig>(
			'/askai/local_search/set_config',
			{
				provider: props.provider,
				enabled: enabled.value,
				...keyUpdate(apiKey.value),
			}
		)
		if (active) {
			apply(value)
			notice.value = '配置已保存，尚未验证外部搜索。'
		}
	} catch {
		if (active) error.value = '保存未成功；请确认本地功能 profile、权限及配置后重试。'
	} finally {
		if (active) busy.value = false
	}
}
onMounted(load)
onUnmounted(() => {
	active = false
	apiKey.value = ''
})
</script>

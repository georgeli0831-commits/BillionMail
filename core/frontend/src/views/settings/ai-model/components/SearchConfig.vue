<template>
	<n-card title="搜索服务配置（Brave）" class="mt-20px">
		<n-spin :show="loading">
			<p>
				保存只更新本地配置，不证明搜索可用，也不会调用搜索服务。真实测试请到<router-link
					to="/ai-center/research"
					>找客研究</router-link
				>明确搜索一页，消耗一次请求。
			</p>
			<n-alert v-if="error" type="error" class="mb-12px" role="alert">{{ error }}</n-alert>
			<n-alert v-if="notice" type="info" class="mb-12px" role="status">{{ notice }}</n-alert>
			<n-form label-placement="top" :disabled="busy || loading || !loaded">
				<n-form-item label="启用外部搜索"><n-switch v-model:value="enabled" /></n-form-item>
				<n-form-item label="Brave API Key">
					<n-input
						v-model:value="apiKey"
						type="password"
						show-password-on="click"
						autocomplete="new-password"
						:placeholder="hasApiKey ? '已配置；留空保留原 Key' : '尚未配置 API Key'" />
				</n-form-item>
				<n-form-item label="结果存储权利（只读）">
					<n-tag :type="storageRightsConfirmed ? 'success' : 'warning'">{{
						storageRightsConfirmed ? '后台已确认' : '待后台确认'
					}}</n-tag>
				</n-form-item>
				<p>需先提供书面套餐名称和确认日期，再由后台核对并配置结果存储权利；本页不能修改此状态。</p>
			</n-form>
			<p>
				当前编辑：{{ enabled ? '已启用' : '未启用' }} · Key {{ hasApiKey ? '已保存' : '未配置' }} ·
				存储权利{{ storageRightsConfirmed ? '已确认' : '未确认' }} · 服务器状态：{{
					status || '未读取'
				}}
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
import { keyUpdate } from '../providers'
interface SearchConfig {
	provider: 'brave'
	enabled: boolean
	hasApiKey: boolean
	storageRightsConfirmed: boolean
	status: string
}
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
let active = true
function apply(value: SearchConfig) {
	if (
		value?.provider !== 'brave' ||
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
		const value = await instance.post<SearchConfig, SearchConfig>(
			'/askai/local_search/get_config',
			{}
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
		const value = await instance.post<SearchConfig, SearchConfig>(
			'/askai/local_search/set_config',
			{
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

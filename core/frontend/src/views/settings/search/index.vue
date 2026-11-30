<template>
	<div>
		<n-card class="mb-16px" :title="$t('settings.search.title')">
			<p>
				各服务使用独立
				Key。保存不会调用提供方；测试需要明确点击并消耗所选服务额度。联系方式均待核实，不代表发送许可。
			</p>
		</n-card>
		<n-spin v-if="loading" description="正在核对本地功能模式" />
		<n-alert v-else-if="!localFunctional" type="warning" role="alert">{{
			failed
				? '无法确认本地功能模式，未读取或显示任何服务配置。'
				: '搜索与获客 API 配置仅在本地真实功能模式开放。'
		}}</n-alert>
		<template v-else>
			<n-form-item label="服务供应商"
				><n-select
					v-model:value="selectedProvider"
					:options="searchProviders"
					aria-label="搜索与获客 API 供应商"
			/></n-form-item>
			<ProviderConfig :key="selectedProvider" :provider="selectedProvider" />
			<SearchPreview :key="`preview-${selectedProvider}`" :fixed-provider="selectedProvider" />
		</template>
	</div>
</template>
<script setup lang="ts">
import { getVersionInfo } from '@/api/modules/settings'
import ProviderConfig from './components/ProviderConfig.vue'
import SearchPreview from '@/views/ai-center/research/SearchPreview.vue'
import { searchProviders } from './providers'
import type { SearchProvider } from '@/types/local-search'
const selectedProvider = ref<SearchProvider>('brave')
const localFunctional = ref(false),
	loading = ref(true),
	failed = ref(false)
let active = true
async function loadCapability() {
	loading.value = true
	localFunctional.value = false
	failed.value = false
	try {
		const version = await getVersionInfo()
		if (active) localFunctional.value = version.local_functional_ai === true
	} catch {
		if (active) failed.value = true
	} finally {
		if (active) loading.value = false
	}
}
onMounted(loadCapability)
onUnmounted(() => {
	active = false
	localFunctional.value = false
})
</script>

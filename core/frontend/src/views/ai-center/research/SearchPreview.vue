<template>
	<n-card :title="`${providerLabel(provider)} · 临时获客 API 测试（不入库）`" class="mb-16px">
		<p>
			明确点击才调用一次所选提供方。结果仅在本页临时展示，离页清除；不会写入搜索记录、候选公司或联系人。
		</p>
		<n-form label-placement="top" @submit.prevent="search">
			<n-form-item v-if="!fixedProvider" label="搜索 / 获客引擎"
				><n-select
					v-model:value="selectedProvider"
					:options="searchProviders"
					:disabled="busy"
					aria-label="临时搜索引擎"
			/></n-form-item>
			<n-form-item v-if="provider === 'hunter'" label="公司域名（明确提供，不从公司名猜测）"
				><n-input
					v-model:value="domain"
					:disabled="busy"
					:maxlength="253"
					placeholder="example.com，不含 https:// 或路径"
					aria-label="Hunter 公司域名"
			/></n-form-item>
			<n-form-item v-else label="关键词（最多 600 字符 / 75 个词）"
				><n-input
					v-model:value="query"
					:disabled="busy"
					:maxlength="600"
					aria-label="临时搜索关键词"
			/></n-form-item>
			<n-flex>
				<n-form-item label="国家 / 地区代码（可选）"
					><n-input
						v-model:value="country"
						:disabled="busy"
						:maxlength="2"
						placeholder="例如 US；未支持的条件会列明"
						aria-label="临时搜索国家代码"
				/></n-form-item>
				<n-form-item :label="`数量（1–${maxCount}）`"
					><n-input-number
						v-model:value="count"
						:disabled="busy"
						:min="1"
						:max="maxCount"
						:precision="0"
						aria-label="临时搜索数量"
				/></n-form-item>
				<n-form-item label="搜索语言"
					><n-select
						v-model:value="searchLang"
						:disabled="busy"
						:options="languages"
						style="width: 160px"
						aria-label="临时搜索语言"
				/></n-form-item>
				<n-form-item label="联系方式线索意图"
					><n-select
						v-model:value="contactChannel"
						:disabled="busy"
						:options="contactOptions"
						style="width: 180px"
						aria-label="联系方式线索意图"
				/></n-form-item>
			</n-flex>
			<n-flex align="center">
				<n-button type="primary" attr-type="submit" :loading="busy" :disabled="!canSearch"
					>单次临时测试</n-button
				>
				<span class="text-secondary"
					>消耗所选提供方 1 次请求额度；失败也可能计费，不会自动重试。</span
				>
				<n-button :disabled="busy || !result" @click="clearResults">清除临时结果</n-button>
			</n-flex>
		</n-form>
		<n-alert v-if="error" type="error" class="mt-12px" role="alert">{{ error }}</n-alert>
		<PreviewResults
			v-if="result"
			:result="result"
			:protect-whats-app-links="textOnlyWhatsAppLinks || contactChannel === 'whatsapp'" />
	</n-card>
</template>
<script setup lang="ts">
import { instance } from '@/api'
import type { ContactChannel, LocalSearchPreview, SearchProvider } from '@/types/local-search'
import { providerLabel, searchProviders } from '@/views/settings/search/providers'
import PreviewResults from './PreviewResults.vue'
const props = defineProps<{ fixedProvider?: SearchProvider; textOnlyWhatsAppLinks?: boolean }>()
const selectedProvider = ref<SearchProvider>('brave')
const provider = computed(() => props.fixedProvider || selectedProvider.value)
const maxCount = computed(() => (provider.value === 'brave' ? 20 : 10))
const query = ref(''),
	domain = ref(''),
	country = ref(''),
	count = ref<number | null>(5),
	searchLang = ref('en'),
	contactChannel = ref<ContactChannel>('any')
const busy = ref(false),
	error = ref(''),
	result = ref<LocalSearchPreview | null>(null)
const languages = [
	{ label: 'English', value: 'en' },
	{ label: '简体中文', value: 'zh-hans' },
	{ label: 'Español', value: 'es' },
	{ label: 'Français', value: 'fr' },
]
const contactOptions = [
	{ label: '不限联系方式', value: 'any' },
	{ label: '邮箱线索', value: 'email' },
	{ label: 'WhatsApp 线索（未核验）', value: 'whatsapp' },
]
const canSearch = computed(
	() =>
		!busy.value &&
		!!(provider.value === 'hunter' ? domain.value.trim() : query.value.trim()) &&
		Number.isInteger(count.value) &&
		count.value !== null &&
		count.value >= 1 &&
		count.value <= maxCount.value &&
		/^([A-Za-z]{2})?$/.test(country.value.trim())
)
let sequence = 0,
	controller: AbortController | null = null
function clearResults() {
	sequence++
	controller?.abort()
	controller = null
	result.value = null
	error.value = ''
	busy.value = false
}
watch(
	provider,
	() => {
		clearResults()
		if (count.value !== null && count.value > maxCount.value) count.value = maxCount.value
	},
	{ flush: 'sync' }
)
async function search() {
	if (!canSearch.value || count.value === null) return
	const text = query.value.trim(),
		companyDomain = domain.value.trim().toLowerCase()
	if (provider.value !== 'hunter' && (text.length > 600 || text.split(/\s+/).length > 75)) {
		error.value = '请输入最多 600 字符 / 75 个词的关键词。'
		return
	}
	if (
		provider.value === 'hunter' &&
		(!companyDomain.includes('.') || companyDomain.length > 253 || /[\s/:@?#]/.test(companyDomain))
	) {
		error.value = '请明确填写公司域名，不含协议、路径或账号。'
		return
	}
	const ticket = ++sequence,
		selected = provider.value
	controller = new AbortController()
	busy.value = true
	error.value = ''
	result.value = null
	try {
		const value = await instance.post<LocalSearchPreview, LocalSearchPreview>(
			'/askai/local_search/preview',
			{
				request_id: crypto.randomUUID(),
				provider: selected,
				...(selected === 'hunter' ? { domain: companyDomain } : { query: text }),
				count: count.value,
				search_lang: searchLang.value,
				contact_channel: contactChannel.value,
				...(country.value.trim() ? { country: country.value.trim().toUpperCase() } : {}),
			},
			{ signal: controller.signal, timeout: 15000 }
		)
		if (ticket !== sequence) return
		if (
			value?.provider !== selected ||
			value.provider_status !== 'completed' ||
			value.ephemeral !== true ||
			!Array.isArray(value.results) ||
			value.results.length > count.value ||
			value.requests_used !== 1 ||
			!Number.isInteger(value.excluded_results) ||
			value.excluded_results < 0 ||
			!Array.isArray(value.unsupported_filters) ||
			value.unsupported_filters.some(item => typeof item !== 'string') ||
			value.contact_channel !== contactChannel.value
		)
			throw new Error('invalid-preview')
		if (
			value.results.some(
				item =>
					typeof item.url !== 'string' ||
					typeof item.title !== 'string' ||
					typeof item.description !== 'string' ||
					(item.contacts &&
						(!Array.isArray(item.contacts) ||
							item.contacts.some(
								contact =>
									!['email', 'whatsapp'].includes(contact.channel) ||
									typeof contact.value !== 'string' ||
									!['provider_reported', 'unverified_search_result'].includes(contact.status) ||
									(contact.provider_status !== undefined &&
										typeof contact.provider_status !== 'string') ||
									!Array.isArray(contact.sources) ||
									contact.sources.some(source => typeof source !== 'string')
							)))
			)
		)
			throw new Error('invalid-contacts')
		result.value = value
	} catch {
		if (ticket === sequence)
			error.value =
				'临时测试未完成。请检查所选提供方的 Key、启用状态、配额或网络；不会展示模拟结果或自动重试。'
	} finally {
		if (ticket === sequence) {
			busy.value = false
			controller = null
		}
	}
}
onBeforeRouteLeave(clearResults)
onUnmounted(clearResults)
</script>

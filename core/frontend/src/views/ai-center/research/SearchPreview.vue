<template>
	<n-card title="临时公网搜客测试（不入库）" class="mb-16px">
		<p>
			即使尚未取得结果存储权利，也可明确测试一次搜索。结果仅在本页临时展示，离页清除；不会写入搜索记录、候选公司或联系人。
		</p>
		<n-form label-placement="top" @submit.prevent="search">
			<n-form-item label="关键词（最多 600 字符 / 75 个词）"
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
						placeholder="例如 US；留空使用提供方默认地区"
						aria-label="临时搜索国家代码"
				/></n-form-item>
				<n-form-item label="数量（1–10）"
					><n-input-number
						v-model:value="count"
						:disabled="busy"
						:min="1"
						:max="10"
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
			</n-flex>
			<n-flex align="center">
				<n-button type="primary" attr-type="submit" :loading="busy" :disabled="!canSearch"
					>临时搜索一页</n-button
				>
				<span class="text-secondary">消耗 1 次搜索请求额度；失败也可能计费，不会自动重试。</span>
				<n-button :disabled="busy || !result" @click="clearResults">清除临时结果</n-button>
			</n-flex>
		</n-form>
		<n-alert v-if="error" type="error" class="mt-12px" role="alert">{{ error }}</n-alert>
		<template v-if="result">
			<p role="status">
				临时结果 {{ result.results.length }} 条 · 请求 {{ result.requests_used }} 次 · 已过滤
				{{ result.excluded_results }} 条。仅作线索，客户类型、采购意向及联系方式仍待核实。
			</p>
			<n-empty
				v-if="!result.results.length"
				description="本次没有可展示结果，可检查关键词或地区。" />
			<n-list v-else bordered
				><n-list-item v-for="item in result.results" :key="item.url">
					<a
						v-if="safeURL(item.url)"
						:href="safeURL(item.url)"
						target="_blank"
						rel="noopener noreferrer"
						>{{ item.title || item.url }}</a
					>
					<strong v-else>{{ item.title || '已过滤的链接' }}</strong>
					<p>{{ item.description || '没有摘要' }}</p>
				</n-list-item></n-list
			>
			<p>临时结果无保存入口。需要持久发现和候选入库时，须先由后台确认书面套餐及结果存储权利。</p>
		</template>
	</n-card>
</template>
<script setup lang="ts">
import { instance } from '@/api'
interface PreviewResult {
	results: { url: string; title: string; description: string }[]
	requests_used: number
	ephemeral: true
	excluded_results: number
}
const query = ref(''),
	country = ref(''),
	count = ref<number | null>(5),
	searchLang = ref('en')
const busy = ref(false),
	error = ref(''),
	result = ref<PreviewResult | null>(null)
const languages = [
	{ label: 'English', value: 'en' },
	{ label: '简体中文', value: 'zh-hans' },
	{ label: 'Español', value: 'es' },
	{ label: 'Français', value: 'fr' },
]
const canSearch = computed(
	() =>
		!busy.value &&
		!!query.value.trim() &&
		!!count.value &&
		/^([A-Za-z]{2})?$/.test(country.value.trim())
)
let sequence = 0,
	controller: AbortController | null = null
function safeURL(value: string) {
	try {
		const u = new URL(value)
		return u.protocol === 'https:' && !u.username && !u.password && (!u.port || u.port === '443')
			? u.href
			: ''
	} catch {
		return ''
	}
}
function clearResults() {
	sequence++
	controller?.abort()
	controller = null
	result.value = null
	error.value = ''
	busy.value = false
}
async function search() {
	if (!canSearch.value || count.value === null) return
	const text = query.value.trim()
	if (text.length > 600 || text.split(/\s+/).length > 75) {
		error.value = '请输入最多 600 字符 / 75 个词的关键词。'
		return
	}
	const ticket = ++sequence
	controller = new AbortController()
	busy.value = true
	error.value = ''
	result.value = null
	try {
		const value = await instance.post<PreviewResult, PreviewResult>(
			'/askai/local_search/preview',
			{
				query: text,
				count: count.value,
				search_lang: searchLang.value,
				...(country.value.trim() ? { country: country.value.trim().toUpperCase() } : {}),
			},
			{ signal: controller.signal, timeout: 12000 }
		)
		if (ticket !== sequence) return
		if (
			value?.ephemeral !== true ||
			!Array.isArray(value.results) ||
			value.results.length > count.value ||
			value.requests_used !== 1 ||
			!Number.isInteger(value.excluded_results) ||
			value.excluded_results < 0 ||
			value.results.some(
				item =>
					typeof item.url !== 'string' ||
					typeof item.title !== 'string' ||
					typeof item.description !== 'string'
			)
		)
			throw new Error('invalid-preview')
		result.value = value
	} catch {
		if (ticket === sequence)
			error.value =
				'临时搜索未完成。请检查搜索 Key、启用状态、配额或网络；不会展示模拟结果或自动重试。'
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

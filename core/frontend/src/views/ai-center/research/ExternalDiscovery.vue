<template>
	<provider-status @status="status = $event" />
	<section ref="previewSection" tabindex="-1" aria-label="临时搜客" style="scroll-margin-top: 64px">
		<n-alert v-if="temporaryOnly" class="mb-12px" type="info">
			Brave
			已配置，尚未确认结果保存权。可在下方临时搜索，离开页面后结果清除。需要保存的搜索将保持关闭。
		</n-alert>
		<SearchPreview :text-only-whats-app-links="textOnlyWhatsAppLinks" />
	</section>
	<n-card title="搜索公网并保存记录" class="mb-16px">
		<p>
			使用上方选定的策略版本。每次只请求一页，最多 20
			条；请求失败也可能已消耗供应商额度，不会自动重试。
		</p>
		<n-alert type="info" class="mb-16px">
			外部搜索应用查询语句及受支持的单一国家参数。客户类型、规模、HS
			编码、采购日期等条件保存在快照中，并列明未执行；搜到的网页不等于符合条件的客户。
		</n-alert>
		<n-form label-placement="top" @submit.prevent="search(0)">
			<n-form-item label="公网搜索语句（最多 600 字符 / 75 个词）">
				<n-input
					v-model:value="query"
					:maxlength="600"
					:disabled="busy"
					placeholder="例如 foodservice distributor cream chargers USA"
					aria-label="公网搜索语句" />
			</n-form-item>
			<n-flex>
				<n-form-item label="每页结果数"
					><n-input-number
						v-model:value="count"
						:min="1"
						:max="20"
						:precision="0"
						:disabled="busy"
						aria-label="外部每页结果数"
				/></n-form-item>
				<n-form-item label="搜索语言"
					><n-select
						v-model:value="searchLang"
						:options="languages"
						:disabled="busy"
						style="width: 160px"
						aria-label="外部搜索语言"
				/></n-form-item>
			</n-flex>
			<n-flex align="center">
				<n-button type="primary" attr-type="submit" :loading="busy" :disabled="!canSearch"
					>搜索公网一页</n-button
				>
				<span class="text-secondary">本页搜索消耗 1 次请求额度；查询下一页另计。</span>
				<n-button v-if="busy" @click="stop">停止本页等待</n-button>
				<n-button v-if="temporaryOnly" type="primary" text attr-type="button" @click="focusPreview">
					保存权待确认，改用临时搜客
				</n-button>
				<span v-else-if="!canStore">请先核对搜索服务与结果保存权限。</span>
				<span v-else-if="!strategy">请先在上方选择开发策略。</span>
			</n-flex>
		</n-form>
		<n-alert v-if="error" type="error" class="mt-16px">{{ error }}</n-alert>
		<n-flex class="mt-16px">
			<n-input
				v-model:value="recordID"
				:maxlength="32"
				placeholder="外部搜索记录编号"
				aria-label="外部搜索记录编号"
				style="max-width: 360px" />
			<n-button :disabled="busy || !recordID.trim()" @click="resume(recordID.trim())"
				>读取搜索记录</n-button
			>
		</n-flex>
		<p class="text-secondary">停止等待或离开页面不会撤销已排队请求；可凭记录编号回来查看。</p>
	</n-card>
	<discovery-results
		v-if="run"
		:run="run"
		:busy="busy"
		:text-only-whats-app-links="textOnlyWhatsAppLinks"
		@next="nextPage" />
</template>
<script setup lang="ts">
import type { Strategy, SourcingFilters } from '@/types/sourcing'
import type { SearchProviderStatus } from '@/types/sourcing-search'
import ProviderStatus from './ProviderStatus.vue'
import SearchPreview from './SearchPreview.vue'
import DiscoveryResults from './DiscoveryResults.vue'
import { useDiscovery } from './use-discovery'
import { copyFilters } from './state'
const props = withDefaults(
	defineProps<{
		strategy: Strategy | null
		filters: SourcingFilters
		textOnlyWhatsAppLinks?: boolean
	}>(),
	{ textOnlyWhatsAppLinks: false }
)
const query = ref(''),
	count = ref<number | null>(10),
	searchLang = ref('en'),
	recordID = ref('')
const status = ref<SearchProviderStatus | null>(null)
const previewSection = ref<HTMLElement | null>(null)
function focusPreview() {
	previewSection.value?.focus({ preventScroll: true })
	previewSection.value?.scrollIntoView({ block: 'start' })
}
defineExpose({ focusPreview })
const canStore = computed(
	() =>
		status.value?.status === 'ready' &&
		status.value.enabled === true &&
		status.value.configured === true &&
		status.value.storage_rights_confirmed === true
)
const temporaryOnly = computed(
	() =>
		status.value?.status === 'storage_rights_required' &&
		status.value.enabled === true &&
		status.value.configured === true &&
		status.value.storage_rights_confirmed === false
)
const { run, busy, error, start, resume, stop } = useDiscovery()
const route = useRoute()
watch(
	() => route.query.discovery_id,
	id => {
		if (typeof id === 'string' && /^[a-f0-9]{32}$/.test(id)) {
			recordID.value = id
			resume(id)
		}
	},
	{ immediate: true }
)
const languages = [
	{ label: 'English', value: 'en' },
	{ label: '简体中文', value: 'zh-hans' },
	{ label: 'Español', value: 'es' },
	{ label: 'Français', value: 'fr' },
	{ label: 'Deutsch', value: 'de' },
	{ label: 'Português', value: 'pt-br' },
]
const canSearch = computed(
	() => !busy.value && !!props.strategy && !!count.value && !!query.value.trim() && canStore.value
)
watch(
	() => run.value?.id,
	id => {
		if (id) recordID.value = id
	}
)
async function search(offset: number) {
	if (!canSearch.value || !props.strategy || !count.value) return
	await start({
		strategy_id: props.strategy.id,
		strategy_version: props.strategy.version,
		filters: copyFilters(props.filters),
		query: query.value.trim(),
		count: count.value,
		offset,
		search_lang: searchLang.value,
		ui_lang: 'zh-CN',
	})
}
async function nextPage(offset: number) {
	if (!run.value || busy.value || !canStore.value) return
	await start({ ...structuredClone(toRaw(run.value.input)), offset })
}
</script>

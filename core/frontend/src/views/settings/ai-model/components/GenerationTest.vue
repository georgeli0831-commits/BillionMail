<template>
	<n-card title="选择模型并测试" size="small" class="mt-16px">
		<div class="flex flex-wrap gap-8px items-start">
			<n-select
				v-model:value="modelId"
				:options="options"
				:loading="modelsLoading"
				:disabled="busy || modelsLoading || configurationBusy"
				filterable
				class="flex-1 min-w-220px"
				placeholder="选择模型"
				aria-label="生成测试模型" />
			<n-button
				type="primary"
				:loading="busy"
				:disabled="!modelId || busy || modelsLoading || configurationBusy || !provider.hasApiKey"
				@click="generate"
				>测试连接</n-button
			>
			<n-button :loading="modelsLoading" :disabled="busy || modelsLoading" @click="emit('refresh')">
				刷新模型
			</n-button>
		</div>
		<p class="text-secondary mb-0">测试会消耗所选模型的 token 额度，不会发送邮件。</p>
		<p v-if="!provider.hasApiKey">请先填写并保存 API Key，再选择模型测试。</p>
		<p v-else-if="!modelsLoading && !options.length">暂无可选模型，请点击“刷新模型”。</p>
		<details class="mt-12px">
			<summary class="cursor-pointer">高级测试选项</summary>
			<n-input
				v-model:value="prompt"
				type="textarea"
				:maxlength="500"
				:disabled="busy"
				class="my-12px"
				placeholder="可选：自定义测试内容，留空使用默认短测试"
				aria-label="测试提示词" />
		</details>
		<n-alert v-if="error" type="error" class="mt-12px" role="alert">{{ error }}</n-alert>
		<template v-if="result">
			<p role="status">连接成功 · 模型：{{ result.model }} · 耗时 {{ result.elapsed_ms }} ms</p>
			<pre class="whitespace-pre-wrap break-all">{{ result.content }}</pre>
			<p v-if="result.model_saved">已保存此模型。</p>
			<n-alert v-if="result.warning" type="warning" class="mt-12px">{{ result.warning }}</n-alert>
			<p v-if="result.usage">模型报告用量：{{ JSON.stringify(result.usage) }}</p>
		</template>
	</n-card>
</template>
<script setup lang="ts">
import { instance } from '@/api'
import type { Model, Provider } from '../dto'
import { modelSourceLabel, preferredModelId } from '../discovery'
interface GenerationResult {
	model: string
	content: string
	usage?: Record<string, number>
	elapsed_ms: number
	model_saved?: boolean
	warning?: string
}
const props = defineProps<{
	provider: Provider
	models: Model[]
	modelsLoading?: boolean
	configurationBusy?: boolean
}>()
const emit = defineEmits<{ refresh: [] }>()
const modelId = ref<string | null>(null),
	prompt = ref(''),
	busy = ref(false),
	error = ref('')
const result = ref<GenerationResult | null>(null)
const options = computed(() =>
	props.models.map(item => ({
		label: `${item.title || item.modelId} · ${item.source === 'official_preset' && result.value?.model === item.modelId ? '官方预设 · 已测试' : modelSourceLabel(item)}${item.status ? '' : ' · 已停用'}`,
		value: item.modelId,
	}))
)
let sequence = 0
function clearResult() {
	sequence++
	result.value = null
	error.value = ''
	busy.value = false
}
watch(
	() => props.provider.supplierName,
	() => {
		clearResult()
		prompt.value = ''
		modelId.value = null
	},
	{ flush: 'sync' }
)
watch(
	() => props.models,
	models => {
		clearResult()
		if (!models.some(model => model.modelId === modelId.value))
			modelId.value = preferredModelId(models)
	},
	{ immediate: true, deep: true, flush: 'sync' }
)
watch(modelId, clearResult, { flush: 'sync' })
watch(
	() => props.configurationBusy,
	busy => {
		if (busy) clearResult()
	},
	{ flush: 'sync' }
)
async function generate() {
	if (
		busy.value ||
		props.modelsLoading ||
		props.configurationBusy ||
		!modelId.value ||
		!props.provider.hasApiKey
	)
		return
	const supplierName = props.provider.supplierName
	const selectedModel = modelId.value
	const ticket = ++sequence
	busy.value = true
	error.value = ''
	result.value = null
	try {
		const value = await instance.post<GenerationResult, GenerationResult>(
			'/askai/supplier/generate_test',
			{
				supplierName,
				modelId: selectedModel,
				...(prompt.value.trim() ? { prompt: prompt.value.trim() } : {}),
			},
			{ timeout: 65000 }
		)
		if (ticket !== sequence) return
		if (
			!value ||
			typeof value.content !== 'string' ||
			!value.content.trim() ||
			typeof value.model !== 'string'
		)
			throw new Error('empty')
		result.value = value
	} catch {
		if (ticket === sequence) error.value = '测试未成功，请检查模型权限、地域、Key 或额度后重试。'
	} finally {
		if (ticket === sequence) busy.value = false
	}
}
onUnmounted(() => sequence++)
</script>

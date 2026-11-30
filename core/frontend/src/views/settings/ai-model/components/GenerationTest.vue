<template>
	<n-card title="真实模型生成测试" size="small" class="mt-16px">
		<p>
			使用已保存的供应商配置。点击后实际调用所选模型，可能产生费用；不会发送邮件，不会自动重试。
		</p>
		<n-select
			v-model:value="modelId"
			:options="options"
			:disabled="busy"
			placeholder="选择已启用的模型；模型 ID 以供应商账号可用列表为准"
			aria-label="生成测试模型" />
		<n-input
			v-model:value="prompt"
			type="textarea"
			:maxlength="500"
			:disabled="busy"
			class="my-12px"
			placeholder="可选测试提示词；不填写客户隐私"
			aria-label="测试提示词" />
		<n-button
			type="primary"
			:loading="busy"
			:disabled="!modelId || busy || !provider.hasApiKey"
			@click="generate"
			>生成测试（实际调用）</n-button
		>
		<span class="ml-12px text-secondary">会消耗所选模型的 token 额度；费用以提供方计费为准。</span>
		<p v-if="!provider.hasApiKey">请先保存 API Key。留空输入会保留已保存的 Key。</p>
		<n-alert v-if="error" type="error" class="mt-12px" role="alert">{{ error }}</n-alert>
		<template v-if="result">
			<p role="status">模型：{{ result.model }} · 耗时 {{ result.elapsed_ms }} ms</p>
			<pre class="whitespace-pre-wrap break-all">{{ result.content }}</pre>
			<p v-if="result.usage">模型报告用量：{{ JSON.stringify(result.usage) }}</p>
		</template>
	</n-card>
</template>
<script setup lang="ts">
import { instance } from '@/api'
import type { Model, Provider } from '../dto'
interface GenerationResult {
	model: string
	content: string
	usage?: Record<string, number>
	elapsed_ms: number
}
const props = defineProps<{ provider: Provider; models: Model[] }>()
const modelId = ref<string | null>(null),
	prompt = ref(''),
	busy = ref(false),
	error = ref('')
const result = ref<GenerationResult | null>(null)
const options = computed(() =>
	props.models
		.filter(item => item.status)
		.map(item => ({ label: item.title || item.modelId, value: item.modelId }))
)
let sequence = 0
watch(
	() => props.provider.supplierName,
	() => {
		sequence++
		modelId.value = null
		result.value = null
		error.value = ''
		busy.value = false
	}
)
watch(options, value => {
	if (!value.some(item => item.value === modelId.value)) modelId.value = null
})
async function generate() {
	if (busy.value || !modelId.value || !props.provider.hasApiKey) return
	const ticket = ++sequence
	busy.value = true
	error.value = ''
	result.value = null
	try {
		const value = await instance.post<GenerationResult, GenerationResult>(
			'/askai/supplier/generate_test',
			{
				supplierName: props.provider.supplierName,
				modelId: modelId.value,
				...(prompt.value.trim() ? { prompt: prompt.value.trim() } : {}),
			},
			{ timeout: 45000 }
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
		if (ticket === sequence)
			error.value = '模型生成未成功。请检查模型权限、地域、Key、额度或服务端错误；不会自动重试。'
	} finally {
		if (ticket === sequence) busy.value = false
	}
}
onUnmounted(() => sequence++)
</script>

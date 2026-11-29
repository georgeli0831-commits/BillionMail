<template>
	<n-card title="原版模型配置" size="small">
		<n-alert v-if="failed" type="error">模型状态读取失败，请刷新后确认。</n-alert>
		<n-alert v-else-if="!status?.research_enabled || !status?.configured" type="warning">
			AI 网页研究未配置或未启用。请到<router-link to="/settings/ai-model"
				>原版 AI 模型设置</router-link
			>配置供应商和模型，并由管理员启用研究。 本地规则筛选仍可使用，不会调用模型。
		</n-alert>
		<n-select
			v-if="mode === 'research'"
			:value="selectedKey"
			:options="options"
			:loading="loading"
			:disabled="disabled || !status?.research_enabled"
			placeholder="选择已配置的原版供应商与模型"
			aria-label="研究模型"
			class="my-12px"
			@update:value="selectModel" />
		<p v-if="status?.research_enabled && status?.configured">
			AI 研究仅使用下方选定的模型，页面不会显示 API 密钥。
		</p>
		<n-button size="small" :disabled="disabled" :loading="loading" @click="load"
			>刷新模型状态</n-button
		>
	</n-card>
</template>
<script setup lang="ts">
import type { AIStatus, AIModelChoice, AIMode } from '@/types/sourcing-ai'
import { sourcingAIMetadata } from '@/api/modules/sourcing-ai'
defineProps<{ mode: AIMode; disabled: boolean }>()
const model = defineModel<AIModelChoice | null>({ required: true })
const emit = defineEmits<{ status: [value: AIStatus | null] }>()
const status = ref<AIStatus | null>(null),
	loading = ref(false),
	failed = ref(false)
const key = (item: AIModelChoice) => JSON.stringify([item.supplier_name, item.model_id])
const selectedKey = computed(() => (model.value ? key(model.value) : null))
const options = computed(() =>
	(status.value?.models || []).map(item => ({
		label: `${item.supplier_name} · ${item.title || item.model_id}${item.configured ? '' : '（未配置）'}`,
		value: key(item),
		disabled: !item.configured,
	}))
)
let active = true
function selectModel(value: string) {
	model.value = status.value?.models.find(item => key(item) === value) || null
}
async function load() {
	if (loading.value) return
	loading.value = true
	failed.value = false
	try {
		const value = await sourcingAIMetadata()
		if (!active) return
		status.value = value
		const retained = (value.models || []).find(
			item => item.configured && model.value && key(item) === key(model.value)
		)
		model.value = retained || null
		emit('status', value)
	} catch {
		if (active) {
			status.value = null
			model.value = null
			failed.value = true
			emit('status', null)
		}
	} finally {
		if (active) loading.value = false
	}
}
onMounted(load)
onUnmounted(() => {
	active = false
})
</script>

<template>
	<n-space vertical>
		<n-flex v-for="(entry, index) in model" :key="index" :wrap="false">
			<n-input
				v-model:value="entry.term"
				:maxlength="FILTER_TERM_LENGTH"
				:aria-label="`${label} ${index + 1}`"
				placeholder="关键词或短语" />
			<n-select
				v-model:value="entry.match"
				:options="options"
				style="width: 110px; flex-shrink: 0"
				:aria-label="`${label} 匹配方式`" />
			<n-button :aria-label="`移除${label} ${index + 1}`" @click="model.splice(index, 1)"
				>移除</n-button
			>
		</n-flex>
		<n-button
			size="small"
			:disabled="model.length >= FILTER_MAX_TERMS"
			@click="model.push({ term: '', match: 'exact' })"
			>添加关键词（{{ model.length }}/{{ FILTER_MAX_TERMS }}）</n-button
		>
	</n-space>
</template>
<script setup lang="ts">
import type { Keyword } from '@/types/sourcing'
import { FILTER_MAX_TERMS, FILTER_TERM_LENGTH } from '@/types/sourcing-schema'
defineProps<{ label: string }>()
const model = defineModel<Keyword[]>({ required: true })
const options = [
	{ label: '精确短语', value: 'exact' },
	{ label: '近似匹配', value: 'fuzzy' },
]
</script>

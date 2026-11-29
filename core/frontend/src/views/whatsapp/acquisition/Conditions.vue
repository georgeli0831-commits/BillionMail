<template>
	<condition-evidence :conditions="displayConditions" />
	<p v-for="(source, index) in textOnlySources" :key="index" class="text-only">
		原始引用地址（仅文本，不打开聊天）：{{ source }}
	</p>
</template>
<script setup lang="ts">
import type { SearchCondition } from '@/types/sourcing-search'
import ConditionEvidence from '@/views/ai-center/research/ConditionEvidence.vue'
import { acquisitionFieldLabel, sourceReferenceURL } from './filter-state'
const props = defineProps<{ conditions: SearchCondition[] }>()
const displayConditions = computed(() =>
	props.conditions.map(item => ({
		...item,
		field: acquisitionFieldLabel(item.field),
		source_field: item.source_field ? acquisitionFieldLabel(item.source_field) : '',
		evidence: item.evidence.map(source => ({
			...source,
			source_url: sourceReferenceURL(source.source_url) || '',
		})),
	}))
)
const textOnlySources = computed(() => [
	...new Set(
		props.conditions.flatMap(item =>
			item.evidence
				.map(source => source.source_url)
				.filter(value => value && !sourceReferenceURL(value))
		)
	),
])
</script>
<style scoped>
.text-only {
	overflow-wrap: anywhere;
}
</style>

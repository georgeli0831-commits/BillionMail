<template>
	<n-input
		:value="draft"
		type="textarea"
		:aria-label="label"
		:placeholder="placeholder || '每行一项，也可用逗号分隔'"
		:autosize="{ minRows: 2, maxRows: 5 }"
		@update:value="update" />
	<small v-if="error" class="text-red-600" role="alert">最多 20 项，每项不超过 100 字。</small>
</template>
<script setup lang="ts">
import { lines } from './state'
import { FILTER_MAX_TERMS, FILTER_TERM_LENGTH } from '@/types/sourcing-schema'
defineProps<{ label: string; placeholder?: string }>()
const model = defineModel<string[]>({ required: true })
const error = ref(false)
const draft = ref(model.value.join('\n'))
watch(model, value => {
	if (JSON.stringify(lines(draft.value)) !== JSON.stringify(value)) draft.value = value.join('\n')
})
function update(value: string) {
	draft.value = value
	const values = lines(value)
	error.value =
		values.length > FILTER_MAX_TERMS || values.some(item => [...item].length > FILTER_TERM_LENGTH)
	model.value = values
}
</script>

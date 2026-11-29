<template>
	<n-flex justify="space-between" align="center" class="mt-12px">
		<n-button size="small" :disabled="busy || page === 1" @click="emit('change', page - 1)"
			>上一页</n-button
		>
		<span
			>第 {{ page }} / {{ Math.max(1, Math.ceil(total / PAGE_SIZE)) }} 页 · 共 {{ total }} 条</span
		>
		<n-button
			size="small"
			:disabled="busy || page * PAGE_SIZE >= total"
			@click="emit('change', page + 1)"
			>下一页</n-button
		>
	</n-flex>
</template>
<script setup lang="ts">
import { PAGE_SIZE } from './state'
defineProps<{ page: number; total: number; busy: boolean }>()
const emit = defineEmits<{ change: [page: number] }>()
</script>

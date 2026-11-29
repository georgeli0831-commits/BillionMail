<template>
	<div class="grid">
		<n-form-item v-for="field in importFields" :key="field.value" :label="field.label">
			<n-select
				v-model:value="mapping[field.value]"
				:options="columns.map((label, value) => ({ label: `${value + 1}. ${label}`, value }))"
				clearable
				:disabled="disabled"
				:aria-label="`映射${field.label}`"
				placeholder="不导入此字段" />
		</n-form-item>
	</div>
</template>
<script setup lang="ts">
import { importFields } from './import-fields'
defineProps<{ columns: string[]; disabled: boolean }>()
const mapping = defineModel<Record<string, number | null>>({ required: true })
</script>
<style scoped>
.grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
	gap: 0 20px;
}
</style>

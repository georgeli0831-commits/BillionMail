<template>
	<n-collapse>
		<n-collapse-item title="指定网页来源（可选）" name="sources">
			<p>
				留空时按企业官网、联系页、关于页依次补充缺失资料。每家最多 3 个 HTTPS
				地址，一行一个；服务端还会检查公开地址和 robots 规则。
			</p>
			<n-form-item v-for="item in companies" :key="item.id" :label="item.name">
				<n-input
					:value="model[item.id] || ''"
					type="textarea"
					:rows="2"
					:maxlength="6146"
					:disabled="disabled"
					:aria-label="`${item.name} 的网页来源`"
					placeholder="https://公司官网/contact"
					@update:value="value => update(item.id, value)" />
			</n-form-item>
		</n-collapse-item>
	</n-collapse>
</template>
<script setup lang="ts">
import type { Company } from '@/types/sourcing'
defineProps<{ companies: Company[]; disabled: boolean }>()
const model = defineModel<Record<number, string>>({ required: true })
function update(id: number, value: string) {
	model.value = { ...model.value, [id]: value }
}
</script>

<template>
	<n-form label-placement="top">
		<div class="channel-grid">
			<n-form-item v-for="field in fields" :key="field" :label="channelFieldLabels[field]">
				<n-select
					v-model:value="model[field]"
					:options="channelOptions[field]"
					:disabled="disabled"
					:aria-label="`WhatsApp 获客${channelFieldLabels[field]}`" />
			</n-form-item>
		</div>
		<n-alert type="info"
			>公开 WhatsApp
			链接、普通电话与内部人工身份分别筛选。任何命中都不表示平台已核验、对方同意营销或可以发送。</n-alert
		>
	</n-form>
</template>
<script setup lang="ts">
import type { ChannelFilters } from '@/types/whatsapp-acquisition'
import { channelFieldLabels, channelOptions } from './filter-state'
defineProps<{ disabled: boolean }>()
const model = defineModel<ChannelFilters>({ required: true })
const fields: (keyof ChannelFilters)[] = ['availability', 'provenance', 'identity', 'followup']
</script>
<style scoped>
.channel-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
	gap: 0 20px;
}
</style>

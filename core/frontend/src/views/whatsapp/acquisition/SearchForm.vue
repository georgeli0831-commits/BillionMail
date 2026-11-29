<template>
	<n-card title="关键词、客户类型与 WhatsApp 资料筛选" class="mb-16px">
		<div :inert="busy">
			<n-form label-placement="top"
				><div class="form-grid">
					<n-form-item label="开发策略与完整版本"
						><strategy-select
							v-model="strategy"
							label="WhatsApp 获客策略"
							:disabled="busy" /></n-form-item
					><n-form-item label="每页结果数（匹配 + 未知）"
						><n-input-number
							v-model:value="limit"
							:min="1"
							:max="50"
							:precision="0"
							:disabled="busy"
							aria-label="WhatsApp 筛选每页数量"
					/></n-form-item></div
			></n-form>
			<n-alert v-if="strategy" type="info" class="mb-16px"
				>{{ strategy.name }} · v{{ strategy.version }}；最多扫描
				{{ strategy.config.max_companies }} 家。这里只修改本次快照，不覆盖保存的策略。</n-alert
			>
			<n-collapse :default-expanded-names="['keywords', 'channels']"
				><n-collapse-item title="关键词与完整客户参数" name="keywords"
					><filters-editor v-model="filters" /></n-collapse-item
				><n-collapse-item title="WhatsApp 公开资料与跟进参数" name="channels"
					><channel-filters v-model="channel" :disabled="busy" /></n-collapse-item
			></n-collapse>
		</div>
		<n-flex class="mt-16px" align="center"
			><n-button
				type="primary"
				:loading="busy"
				:disabled="busy || !strategy || !limit"
				@click="emit('search')"
				>筛选已导入候选</n-button
			><n-button v-if="busy" @click="emit('stop')">停止本页等待</n-button
			><span class="text-secondary"
				>本地筛选不调用模型或公网服务。AI 补充在选择公司后手动启动。</span
			></n-flex
		>
	</n-card>
</template>
<script setup lang="ts">
import type { Strategy, SourcingFilters } from '@/types/sourcing'
import type { ChannelFilters as ChannelFilterValues } from '@/types/whatsapp-acquisition'
import StrategySelect from '@/views/outreach/sourcing/StrategySelect.vue'
import FiltersEditor from '@/views/outreach/sourcing/FiltersEditor.vue'
import ChannelFilters from './ChannelFilters.vue'
defineProps<{ busy: boolean }>()
const emit = defineEmits<{ search: []; stop: [] }>()
const strategy = defineModel<Strategy | null>('strategy', { required: true })
const filters = defineModel<SourcingFilters>('filters', { required: true })
const channel = defineModel<ChannelFilterValues>('channel', { required: true })
const limit = defineModel<number | null>('limit', { required: true })
</script>
<style scoped>
.form-grid {
	display: grid;
	grid-template-columns: minmax(240px, 1fr) minmax(180px, 280px);
	gap: 20px;
}
@media (max-width: 650px) {
	.form-grid {
		grid-template-columns: minmax(0, 1fr);
		gap: 0;
	}
}
</style>

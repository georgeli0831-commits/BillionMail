<template>
	<n-collapse
		><n-collapse-item title="查看本次完整关键词与渠道筛选快照" name="input">
			<p>
				开发策略 #{{ input.strategy_id }} · v{{
					input.strategy_version
				}}。以下为运行时保存条件，不随上方编辑变化。
			</p>
			<n-descriptions :column="2" bordered label-placement="top" class="mb-16px">
				<n-descriptions-item
					v-for="field in fields"
					:key="field"
					:label="channelFieldLabels[field]"
					>{{
						channelOptions[field].find(item => item.value === input.channel_filters[field])
							?.label || '条件值待核对'
					}}</n-descriptions-item
				>
			</n-descriptions>
			<filter-snapshot :filters="input.filters" />
			<p class="text-secondary">
				是否实际执行以上条件，以当前运行的“已执行 /
				不支持”说明为准。公开来源与人工身份不代表已获营销同意。
			</p>
		</n-collapse-item></n-collapse
	>
</template>
<script setup lang="ts">
import type { AcquisitionInput, ChannelFilters } from '@/types/whatsapp-acquisition'
import FilterSnapshot from '@/views/ai-center/research/FilterSnapshot.vue'
import { channelFieldLabels, channelOptions } from './filter-state'
defineProps<{ input: AcquisitionInput }>()
const fields: (keyof ChannelFilters)[] = ['availability', 'provenance', 'identity', 'followup']
</script>

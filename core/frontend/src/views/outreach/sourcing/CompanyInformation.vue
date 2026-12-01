<template>
	<n-descriptions label-placement="top" :column="2" bordered class="mb-16px">
		<n-descriptions-item label="企业域名"
			>{{ company.domain || '未知'
			}}<n-tag v-if="company.domain_suppressed" type="error" size="small"
				>域名禁止联系</n-tag
			></n-descriptions-item
		>
		<n-descriptions-item label="地区">{{
			[company.country, company.state].filter(Boolean).join(' / ') || '未知'
		}}</n-descriptions-item>
		<n-descriptions-item label="企业身份">{{
			roleOptions.find(item => item.value === company.entity_role)?.label || '待核实'
		}}</n-descriptions-item>
		<n-descriptions-item label="客户类型">{{
			companyTypeOptions.find(item => item.value === company.company_type)?.label || '待核实'
		}}</n-descriptions-item>
		<n-descriptions-item label="自定义企业类型（手动标签）">{{
			company.company_type_label || '未提供'
		}}</n-descriptions-item>
		<n-descriptions-item label="行业 / 规模">{{
			[company.industry, company.size_band].filter(Boolean).join(' / ') || '未知'
		}}</n-descriptions-item>
		<n-descriptions-item label="产品">{{
			company.products.join('、') || '未知'
		}}</n-descriptions-item>
		<n-descriptions-item label="HS 编码">{{
			company.hs_codes.join('、') || '未知'
		}}</n-descriptions-item>
		<n-descriptions-item label="出货日期 / 次数"
			>{{ company.shipment_date || '日期未知' }} /
			{{ company.shipment_count || '次数未知' }}</n-descriptions-item
		>
		<n-descriptions-item label="进入时策略版本"
			>#{{ company.strategy_id }} · v{{ company.strategy_version }}</n-descriptions-item
		>
		<n-descriptions-item label="入库目标分组">{{
			strategy ? `#${strategy.config.group_id}` : '不可用'
		}}</n-descriptions-item>
		<n-descriptions-item label="创建时间">{{ timeText(company.created_at) }}</n-descriptions-item>
		<n-descriptions-item label="备注（不作为核实事实）">{{
			company.notes || '未提供'
		}}</n-descriptions-item>
	</n-descriptions>
</template>
<script setup lang="ts">
import type { Company, Strategy } from '@/types/sourcing'
import { roleOptions, companyTypeOptions, timeText } from './state'
defineProps<{ company: Company; strategy: Strategy | null }>()
</script>

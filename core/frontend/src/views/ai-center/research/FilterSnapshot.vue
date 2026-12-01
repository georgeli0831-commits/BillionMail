<template>
	<n-descriptions :column="2" label-placement="top" bordered>
		<n-descriptions-item v-for="item in keywords" :key="item.key" :label="item.label">{{
			filters[item.key]
				.map(term => `${term.term}（${term.match === 'exact' ? '精确短语' : '近似匹配'}）`)
				.join('；') || '不限'
		}}</n-descriptions-item>
		<n-descriptions-item label="国家 / 地区">{{ list(filters.countries) }}</n-descriptions-item>
		<n-descriptions-item label="州 / 省">{{ list(filters.states) }}</n-descriptions-item>
		<n-descriptions-item label="客户类型">{{
			filters.company_types
				.map(type => companyTypeOptions.find(item => item.value === type)?.label || type)
				.join('、') || '不限'
		}}</n-descriptions-item>
		<n-descriptions-item label="自定义企业类型">{{
			list(filters.company_type_labels || [])
		}}</n-descriptions-item>
		<n-descriptions-item label="行业">{{ list(filters.industries) }}</n-descriptions-item>
		<n-descriptions-item label="企业规模">{{ list(filters.size_bands) }}</n-descriptions-item>
		<n-descriptions-item label="采购日期范围"
			>{{ filters.purchase.from || '不限开始日期' }} 至
			{{ filters.purchase.to || '不限结束日期' }}</n-descriptions-item
		>
		<n-descriptions-item label="采购产品">{{
			list(filters.purchase.products)
		}}</n-descriptions-item>
		<n-descriptions-item label="已记录 HS 编码（字面比较）">{{
			list(filters.purchase.hs_codes)
		}}</n-descriptions-item>
		<n-descriptions-item label="最少出货次数">{{
			filters.purchase.min_shipments || '不限'
		}}</n-descriptions-item>
		<n-descriptions-item label="网站">{{ presence[filters.website] }}</n-descriptions-item>
		<n-descriptions-item label="公开企业邮箱">{{
			presence[filters.public_email]
		}}</n-descriptions-item>
		<n-descriptions-item label="最低证据完整度">{{
			filters.min_evidence_completeness ? `${filters.min_evidence_completeness}%` : '不限'
		}}</n-descriptions-item>
	</n-descriptions>
</template>
<script setup lang="ts">
import type { SourcingFilters } from '@/types/sourcing'
import { companyTypeOptions } from '@/views/outreach/sourcing/state'
defineProps<{ filters: SourcingFilters }>()
const keywords = [
	{ key: 'include_all', label: '必须全部包含' },
	{ key: 'include_any', label: '至少包含一项' },
	{ key: 'exclude', label: '排除关键词' },
] as const
const presence = { any: '不限', required: '必须有', missing: '缺失' }
const list = (values: string[]) => values.join('、') || '不限'
</script>

<template>
	<n-alert type="info" class="mb-16px"
		>筛选条件随策略保存并生成新版本。精确匹配忽略大小写；近似匹配按来源支持的词干与近似词规则执行。运行时会列出“已筛选”与“此来源不支持，未筛选”，未知信息保留可见。标准与自定义企业类型同时选择时，任一类型符合即可；手动标签不等于已核验企业身份。</n-alert
	>
	<n-form label-placement="top">
		<n-form-item label="必须全部包含"
			><keyword-field v-model="model.include_all" label="必须全部包含"
		/></n-form-item>
		<n-form-item label="至少包含一项"
			><keyword-field v-model="model.include_any" label="至少包含一项"
		/></n-form-item>
		<n-form-item label="排除关键词"
			><keyword-field v-model="model.exclude" label="排除关键词"
		/></n-form-item>
		<div class="sourcing-grid">
			<n-form-item label="国家 / 地区代码"
				><list-field
					v-model="model.countries"
					label="国家 / 地区代码"
					placeholder="例如 US、CA，每行一项"
			/></n-form-item>
			<n-form-item label="州 / 省"
				><list-field v-model="model.states" label="州 / 省"
			/></n-form-item>
			<n-form-item label="企业类型"
				><n-select
					v-model:value="model.company_types"
					multiple
					:options="companyTypeOptions.filter(item => FILTER_COMPANY_TYPES.includes(item.value))"
					aria-label="企业类型"
			/></n-form-item>
			<n-form-item label="自定义企业类型"
				><taxonomy-field v-model="customTypes" kind="company_type" label="自定义企业类型" />
			</n-form-item>
			<n-form-item label="行业"
				><taxonomy-field v-model="model.industries" kind="industry" label="行业"
			/></n-form-item>
			<n-form-item label="企业规模"
				><list-field
					v-model="model.size_bands"
					label="企业规模"
					placeholder="使用数据源已有的规模字段"
			/></n-form-item>
			<n-form-item label="相关采购产品"
				><taxonomy-field v-model="model.purchase.products" kind="product" label="相关采购产品"
			/></n-form-item>
			<n-form-item label="HS 编码"
				><list-field
					v-model="model.purchase.hs_codes"
					label="HS 编码"
					placeholder="填写已核实的编码，不自动推断"
			/></n-form-item>
			<n-form-item label="最少出货次数"
				><n-input-number
					v-model:value="model.purchase.min_shipments"
					:min="0"
					:max="FILTER_MAX_SHIPMENTS"
					aria-label="最少出货次数"
			/></n-form-item>
			<n-form-item label="采购开始日期"
				><n-input
					v-model:value="model.purchase.from"
					placeholder="YYYY-MM-DD"
					:maxlength="10"
					aria-label="采购开始日期"
			/></n-form-item>
			<n-form-item label="采购结束日期"
				><n-input
					v-model:value="model.purchase.to"
					placeholder="YYYY-MM-DD"
					:maxlength="10"
					aria-label="采购结束日期"
			/></n-form-item>
			<n-form-item label="网站"
				><n-select v-model:value="model.website" :options="presence" aria-label="网站要求"
			/></n-form-item>
			<n-form-item label="公开企业邮箱"
				><n-select
					v-model:value="model.public_email"
					:options="presence"
					aria-label="公开企业邮箱要求"
			/></n-form-item>
			<n-form-item label="最低证据完整度（%）"
				><n-input-number
					v-model:value="model.min_evidence_completeness"
					:min="0"
					:max="FILTER_MAX_COMPLETENESS"
					aria-label="最低证据完整度"
			/></n-form-item>
		</div>
	</n-form>
</template>
<script setup lang="ts">
import type { SourcingFilters } from '@/types/sourcing'
import {
	FILTER_COMPANY_TYPES,
	FILTER_PRESENCE,
	FILTER_MAX_SHIPMENTS,
	FILTER_MAX_COMPLETENESS,
} from '@/types/sourcing-schema'
import { companyTypeOptions } from './state'
import ListField from './ListField.vue'
import KeywordField from './KeywordField.vue'
import TaxonomyField from './TaxonomyField.vue'
const model = defineModel<SourcingFilters>({ required: true })
const customTypes = computed({
	get: () => model.value.company_type_labels || [],
	set: (values: string[]) => {
		model.value = { ...model.value, schema_version: 2, company_type_labels: values }
	},
})
const presence = FILTER_PRESENCE.map(value => ({
	value,
	label: ({ any: '不限', required: '必须有', missing: '缺失' } as Record<string, string>)[value],
}))
</script>
<style scoped>
.sourcing-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
	gap: 0 20px;
}
</style>

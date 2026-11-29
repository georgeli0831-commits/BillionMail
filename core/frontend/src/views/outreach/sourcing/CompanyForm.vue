<template>
	<div class="sourcing-grid">
		<n-form-item label="公司名称"
			><n-input v-model:value="model.name" :maxlength="200" aria-label="公司名称"
		/></n-form-item>
		<n-form-item label="企业域名"
			><n-input
				v-model:value="model.domain"
				:maxlength="253"
				placeholder="example.com，不含 https://"
				aria-label="企业域名"
		/></n-form-item>
		<n-form-item label="国家 / 地区"
			><n-input v-model:value="model.country" :maxlength="100" aria-label="公司国家 / 地区"
		/></n-form-item>
		<n-form-item label="州 / 省"
			><n-input v-model:value="model.state" :maxlength="100" aria-label="公司州 / 省"
		/></n-form-item>
		<n-form-item label="企业身份"
			><n-select v-model:value="model.entity_role" :options="roleOptions" aria-label="企业身份"
		/></n-form-item>
		<n-form-item label="客户类型"
			><n-select
				v-model:value="model.company_type"
				:options="companyTypeOptions"
				aria-label="客户类型"
		/></n-form-item>
		<n-form-item label="行业"
			><n-input v-model:value="model.industry" :maxlength="100" aria-label="公司行业"
		/></n-form-item>
		<n-form-item label="企业规模"
			><n-input v-model:value="model.size_band" :maxlength="100" aria-label="公司企业规模"
		/></n-form-item>
		<n-form-item label="产品"><list-field v-model="model.products" label="公司产品" /></n-form-item>
		<n-form-item label="已核实的 HS 编码"
			><list-field v-model="model.hs_codes" label="公司 HS 编码"
		/></n-form-item>
		<n-form-item label="出货日期"
			><n-input
				v-model:value="model.shipment_date"
				:maxlength="10"
				placeholder="YYYY-MM-DD，未知留空"
				aria-label="出货日期"
		/></n-form-item>
		<n-form-item label="出货次数"
			><n-input-number
				v-model:value="model.shipment_count"
				:min="0"
				:max="1000000"
				aria-label="出货次数"
		/></n-form-item>
	</div>
	<n-form-item label="备注（不作为已核实事实）"
		><n-input v-model:value="model.notes" type="textarea" :maxlength="2000" aria-label="公司备注"
	/></n-form-item>
</template>
<script setup lang="ts">
import type { CompanyInput } from '@/types/sourcing'
import { companyTypeOptions, roleOptions } from './state'
import ListField from './ListField.vue'
const model = defineModel<CompanyInput>({ required: true })
</script>
<style scoped>
.sourcing-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
	gap: 0 20px;
}
</style>

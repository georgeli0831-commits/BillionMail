<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="initial ? '修改候选公司' : '新增候选公司'"
		style="width: 840px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving">
		<n-alert v-if="failed" type="error" class="mb-16px"
			>保存失败。请检查字段；版本冲突时关闭后刷新。</n-alert
		>
		<n-form label-placement="top" @submit.prevent="save">
			<n-form-item v-if="!initial" label="开发策略"
				><strategy-select v-model="selectedStrategy" label="候选公司开发策略" :disabled="saving"
			/></n-form-item>
			<company-form v-model="company" />
			<p>保存信息不等于事实验证。请在证据页补齐来源与采集时间；公司没有邮箱时仍可保留为候选。</p>
			<n-flex justify="end"
				><n-button :disabled="saving" @click="show = false">取消</n-button
				><n-button
					type="primary"
					attr-type="submit"
					:loading="saving"
					:disabled="!company.name.trim() || (!initial && !selectedStrategy)"
					>保存</n-button
				></n-flex
			>
		</n-form>
	</n-modal>
</template>
<script setup lang="ts">
import type { Company, Strategy } from '@/types/sourcing'
import { createCompany, updateCompany } from '@/api/modules/sourcing'
import { defaultCompany, writeIntent, type Intent } from './state'
import CompanyForm from './CompanyForm.vue'
import StrategySelect from './StrategySelect.vue'
const props = defineProps<{ initial: Company | null; strategies: Strategy[] }>()
const show = defineModel<boolean>('show', { default: false }),
	emit = defineEmits<{ saved: [] }>()
const company = ref(defaultCompany()),
	selectedStrategy = ref<Strategy | null>(null),
	saving = ref(false),
	failed = ref(false)
let intent: Intent | null = null
watch(show, open => {
	if (!open) return
	company.value = props.initial
		? {
				name: props.initial.name,
				domain: props.initial.domain,
				country: props.initial.country,
				state: props.initial.state,
				entity_role: props.initial.entity_role,
				company_type: props.initial.company_type,
				company_type_label: props.initial.company_type_label || '',
				industry: props.initial.industry,
				size_band: props.initial.size_band,
				products: [...props.initial.products],
				hs_codes: [...props.initial.hs_codes],
				shipment_date: props.initial.shipment_date,
				shipment_count: props.initial.shipment_count,
				notes: props.initial.notes,
			}
		: defaultCompany()
	selectedStrategy.value = null
	failed.value = false
	intent = null
})
async function save() {
	if (saving.value) return
	const input = structuredClone(toRaw(company.value))
	intent = writeIntent(intent, {
		company: input,
		id: props.initial?.id,
		version: props.initial?.version,
		strategy_id: selectedStrategy.value?.id,
		strategy_version: selectedStrategy.value?.version,
	})
	saving.value = true
	failed.value = false
	try {
		if (props.initial)
			await updateCompany({
				id: props.initial.id,
				version: props.initial.version,
				company: input,
				idempotency_key: intent.key,
			})
		else {
			const strategy = selectedStrategy.value
			if (!strategy) throw new Error()
			await createCompany({
				strategy_id: strategy.id,
				strategy_version: strategy.version,
				company: input,
				idempotency_key: intent.key,
			})
		}
		show.value = false
		emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>

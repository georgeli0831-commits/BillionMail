<template>
	<n-form label-placement="top" @submit.prevent="save">
		<n-alert v-if="failed" type="error" class="mb-16px"
			>证据保存失败。请核对来源、时间和依据，或刷新公司版本。</n-alert
		>
		<div class="grid">
			<n-form-item label="字段"
				><n-input
					v-model:value="form.field"
					:maxlength="100"
					aria-label="证据字段"
					placeholder="例如 company_type、products"
			/></n-form-item>
			<n-form-item label="字段值"
				><n-input v-model:value="form.value" :maxlength="1000" aria-label="证据字段值"
			/></n-form-item>
			<n-form-item label="证据类型"
				><n-select v-model:value="form.kind" :options="kinds" aria-label="证据类型"
			/></n-form-item>
			<n-form-item label="事实 / 推断 / 未知"
				><n-select v-model:value="form.label" :options="labels" aria-label="证据可信标签"
			/></n-form-item>
		</div>
		<n-form-item label="来源网址（HTTPS）"
			><n-input
				v-model:value="form.source_url"
				:maxlength="2048"
				placeholder="https://company.example/about"
				aria-label="证据来源网址"
		/></n-form-item>
		<n-form-item label="原文摘录（最多 1000 字）"
			><n-input
				v-model:value="form.excerpt"
				type="textarea"
				:maxlength="1000"
				aria-label="证据原文摘录"
		/></n-form-item>
		<n-form-item v-if="form.label === 'inference'" label="推断依据（同公司已有证据）"
			><n-select
				v-model:value="form.basis_evidence_ids"
				multiple
				:options="evidence.map(item => ({ value: item.id, label: `#${item.id} ${item.field}` }))"
				aria-label="推断依据"
		/></n-form-item>
		<n-form-item label="采集时间（Unix 秒，UTC）"
			><n-input-number v-model:value="form.retrieved_at" :min="1" aria-label="证据采集时间"
		/></n-form-item>
		<n-button
			type="primary"
			attr-type="submit"
			:loading="saving"
			:disabled="!form.field || (form.label === 'fact' && !form.source_url)"
			>保存证据</n-button
		>
	</n-form>
</template>
<script setup lang="ts">
import { addEvidence } from '@/api/modules/sourcing'
import type { Evidence, EvidenceInput } from '@/types/sourcing'
import { writeIntent, type Intent } from './state'
const props = defineProps<{ companyId: number; version: number; evidence: Evidence[] }>(),
	emit = defineEmits<{ saved: [] }>()
const initial = (): EvidenceInput => ({
	field: '',
	value: '',
	kind: 'web_page',
	source_url: '',
	import_batch_id: 0,
	import_row: 0,
	retrieved_at: Math.floor(Date.now() / 1000),
	excerpt: '',
	label: 'fact',
	basis_evidence_ids: [],
})
const form = ref(initial()),
	saving = ref(false),
	failed = ref(false)
let intent: Intent | null = null
const labels = [
	{ label: '事实（有来源）', value: 'fact' },
	{ label: '推断（有依据）', value: 'inference' },
	{ label: '未知', value: 'unknown' },
]
const kinds = [
	{ label: '公司网页', value: 'web_page' },
	{ label: '企业目录', value: 'listing' },
	{ label: '海关出货记录', value: 'customs_shipment' },
	{ label: '公开数据行', value: 'open_data_row' },
	{ label: '业主说明', value: 'owner_note' },
]
async function save() {
	if (saving.value) return
	const input = {
		company_id: props.companyId,
		version: props.version,
		evidence: structuredClone(toRaw(form.value)),
	}
	intent = writeIntent(intent, input)
	saving.value = true
	failed.value = false
	try {
		await addEvidence({ ...input, idempotency_key: intent.key })
		form.value = initial()
		intent = null
		emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>
<style scoped>
.grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
	gap: 0 20px;
}
</style>

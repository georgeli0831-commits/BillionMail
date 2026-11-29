<template>
	<n-form label-placement="top" @submit.prevent="save">
		<n-alert type="info" class="mb-16px"
			>邮箱来源、有效性和允许联系是三个独立判断。请填写公司公开邮箱或有明确来源的邮箱；不生成地址、不做
			SMTP 探测。accept-all 和 unknown 均不等于已验证有效。</n-alert
		>
		<n-alert v-if="failed" type="error" class="mb-16px"
			>联系人保存失败。请核对邮箱、来源和验证记录，或刷新公司版本。</n-alert
		>
		<div class="grid">
			<n-form-item label="联系人姓名"
				><n-input v-model:value="form.name" :maxlength="100" aria-label="联系人姓名"
			/></n-form-item>
			<n-form-item label="职位 / 角色"
				><n-input v-model:value="form.role" :maxlength="100" aria-label="联系人角色"
			/></n-form-item>
			<n-form-item label="邮箱"
				><n-input v-model:value="form.email" :maxlength="320" aria-label="联系人邮箱"
			/></n-form-item>
			<n-form-item label="邮箱来源类型"
				><n-select
					v-model:value="form.email_source_kind"
					:options="sources"
					aria-label="邮箱来源类型"
			/></n-form-item>
		</div>
		<n-form-item label="邮箱来源网址（HTTPS）"
			><n-input v-model:value="form.email_source_url" :maxlength="2048" aria-label="邮箱来源网址"
		/></n-form-item>
		<n-form-item label="有效性验证状态"
			><n-select
				v-model:value="form.verification_status"
				:options="statuses"
				aria-label="邮箱验证状态"
		/></n-form-item>
		<template v-if="form.verification_status === 'valid'">
			<n-form-item label="验证来源 / 服务（不是自行推测）"
				><n-input v-model:value="form.checker" :maxlength="100" aria-label="邮箱验证服务"
			/></n-form-item>
			<n-form-item label="验证时间（Unix 秒，UTC）"
				><n-input-number v-model:value="form.checked_at" :min="1" aria-label="邮箱验证时间"
			/></n-form-item>
		</template>
		<n-button
			type="primary"
			attr-type="submit"
			:loading="saving"
			:disabled="!form.email || !form.email_source_url"
			>保存联系人</n-button
		>
	</n-form>
</template>
<script setup lang="ts">
import { addContact } from '@/api/modules/sourcing'
import type { ContactInput } from '@/types/sourcing'
import { verificationLabel, writeIntent, type Intent } from './state'
const props = defineProps<{ companyId: number; version: number }>(),
	emit = defineEmits<{ saved: [] }>()
const initial = (): ContactInput => ({
	name: '',
	role: '',
	email: '',
	email_source_url: '',
	email_source_kind: 'company_site',
	verification_status: 'none',
	checker: '',
	checked_at: 0,
})
const form = ref(initial()),
	saving = ref(false),
	failed = ref(false)
let intent: Intent | null = null
const sources = [
	{ label: '公司官网', value: 'company_site' },
	{ label: '官方目录', value: 'official_listing' },
	{ label: '业主录入（附来源）', value: 'owner_entered' },
	{ label: '授权供应商', value: 'vendor' },
]
const statuses = Object.entries(verificationLabel).map(([value, label]) => ({ value, label }))
watch(
	() => form.value.verification_status,
	status => {
		if (status !== 'valid') {
			form.value.checker = ''
			form.value.checked_at = 0
		}
	}
)
async function save() {
	if (saving.value) return
	const input = {
		company_id: props.companyId,
		version: props.version,
		contact: structuredClone(toRaw(form.value)),
	}
	intent = writeIntent(intent, input)
	saving.value = true
	failed.value = false
	try {
		await addContact({ ...input, idempotency_key: intent.key })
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

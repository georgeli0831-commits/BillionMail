<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="initial ? '编辑人工关联资料' : '新增 WhatsApp 人工身份'"
		style="width: 680px; max-width: calc(100vw - 32px)"
		:mask-closable="!busy"
		:closable="!busy">
		<n-alert type="info" class="mb-16px"
			>此处登记内部参考身份，不会连接、核验或同步 WhatsApp 账号。创建时许可为未知。</n-alert
		>
		<n-form label-placement="top" @submit.prevent="save">
			<n-form-item label="关联候选公司"
				><company-lookup v-model="company" :disabled="busy"
			/></n-form-item>
			<n-form-item label="显示名称"
				><n-input
					v-model:value="form.display_name"
					:maxlength="200"
					:disabled="busy"
					aria-label="WhatsApp 身份显示名称"
			/></n-form-item>
			<n-form-item label="内部账户参考标识（不是已验证的平台账户）"
				><n-input
					v-model:value="form.account_ref"
					:maxlength="100"
					:disabled="busy || !!initial"
					placeholder="例如 sales-team"
					aria-label="WhatsApp 账户参考标识"
			/></n-form-item>
			<n-form-item label="该账户内的用户标识 / BSUID（人工登记，未核验）"
				><n-input
					v-model:value="form.user_id"
					:maxlength="200"
					:disabled="busy || !!initial"
					placeholder="填写实际已知标识，不生成或猜测"
					aria-label="WhatsApp 用户参考标识"
			/></n-form-item>
			<n-form-item label="电话号码（可空，E.164 格式）"
				><n-input
					v-model:value="form.phone"
					:maxlength="16"
					:disabled="busy || !!initial"
					placeholder="例如 +14155550123；未知留空"
					aria-label="WhatsApp 电话号码"
			/></n-form-item>
			<p v-if="initial" class="text-secondary">
				账户、用户标识和号码创建后保持固定。新的渠道身份应单独登记，不继承原身份的许可。
			</p>
			<n-form-item label="内部备注"
				><n-input
					v-model:value="form.notes"
					type="textarea"
					:maxlength="1000"
					:disabled="busy"
					aria-label="WhatsApp 身份内部备注"
			/></n-form-item>
			<n-flex justify="end"
				><n-button :disabled="busy" @click="show = false">取消</n-button
				><n-button type="primary" attr-type="submit" :disabled="!canSave" :loading="busy"
					>保存人工资料</n-button
				></n-flex
			>
		</n-form>
	</n-modal>
</template>
<script setup lang="ts">
import type {
	WhatsAppDetail,
	WorkspaceCommand,
	SelectedCompany,
	WorkspaceWriter,
} from '@/types/whatsapp'
import { defaultIdentity } from './state'
import CompanyLookup from './CompanyLookup.vue'
const props = defineProps<{
	initial: WhatsAppDetail | null
	busy: boolean
	write: WorkspaceWriter
}>()
const show = defineModel<boolean>('show', { required: true })
const company = ref<SelectedCompany | null>(null),
	form = ref(defaultIdentity())
const canSave = computed(
	() =>
		!props.busy &&
		!!company.value &&
		!!form.value.display_name.trim() &&
		(props.initial || (!!form.value.account_ref.trim() && !!form.value.user_id.trim()))
)
watch(show, open => {
	if (!open) return
	const initial = props.initial
	form.value = initial
		? {
				company_id: initial.identity.company_id,
				account_ref: initial.identity.account_ref,
				user_id: initial.identity.user_id,
				phone: initial.identity.phone,
				display_name: initial.identity.display_name,
				notes: initial.identity.notes,
			}
		: defaultIdentity()
	company.value = initial?.company || null
})
async function save() {
	if (!canSave.value || !company.value) return
	const profile = {
		company_id: company.value.id,
		display_name: form.value.display_name.trim(),
		notes: form.value.notes,
	}
	const command: WorkspaceCommand = props.initial
		? { action: 'profile', profile }
		: { action: 'create', identity: { ...form.value, ...profile } }
	if (await props.write(command)) show.value = false
}
</script>

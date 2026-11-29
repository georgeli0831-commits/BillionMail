<template>
	<n-modal
		v-model:show="show"
		preset="card"
		title="确认转入待核实人工资料"
		style="width: 720px; max-width: calc(100vw - 32px)"
		:closable="!state.busy"
		:mask-closable="!state.busy">
		<template v-if="selection">
			<n-alert type="warning" class="mb-16px"
				>仅由业主确认登记为“待确认人工身份”，WhatsApp 许可始终未知；不打开聊天、不发送、不自动生成
				BSUID。普通电话不代表 WhatsApp 可联系；文件内容为导入声明，公开性未核实。</n-alert
			>
			<p>{{ selection.company_name }} · 公司快照 v{{ selection.company_version }}</p>
			<p class="contact-value">
				{{ selection.contact.kind === 'phone' ? '普通国际电话' : '有引用的 WhatsApp 链接' }}：{{
					selection.contact.canonical
				}}
			</p>
			<n-collapse class="mb-16px"
				><n-collapse-item title="核对联系方式原值、引文与来源" name="sources"
					><provenance-record
						v-for="(source, index) in selection.contact.provenance"
						:key="index"
						:source="source" /></n-collapse-item
			></n-collapse>
			<n-form label-placement="top" @submit.prevent="submit">
				<n-form-item label="内部账户参考（人工登记，未平台核验）"
					><n-input
						v-model:value="accountRef"
						:maxlength="100"
						:disabled="state.busy"
						aria-label="转入人工账户参考"
						placeholder="由业主填写实际使用的内部参考"
				/></n-form-item>
				<n-form-item label="该账户内的用户参考（业主填写，不自动生成 BSUID）"
					><n-input
						v-model:value="userID"
						:maxlength="200"
						:disabled="state.busy"
						aria-label="转入人工用户参考"
						placeholder="填写实际已知参考；不以号码冒充已验证账号"
				/></n-form-item>
				<n-form-item label="人工资料显示名称"
					><n-input
						v-model:value="displayName"
						:maxlength="200"
						:disabled="state.busy"
						aria-label="转入人工显示名称"
				/></n-form-item>
				<n-form-item label="内部备注"
					><n-input
						v-model:value="notes"
						type="textarea"
						:maxlength="1000"
						:disabled="state.busy"
						aria-label="转入人工资料备注"
				/></n-form-item>
				<n-checkbox v-model:checked="confirmed" :disabled="state.busy" class="mb-16px"
					>我已核对公司和来源，并理解这不是平台核验或 WhatsApp 联系许可。</n-checkbox
				>
				<n-alert v-if="state.error" type="error" class="mb-16px" role="alert">{{
					state.error
				}}</n-alert>
				<n-flex justify="end"
					><n-button :disabled="state.busy" @click="refresh">关闭并重新筛选</n-button
					><n-button type="primary" attr-type="submit" :loading="state.busy" :disabled="!canSubmit"
						>确认登记待核实资料</n-button
					></n-flex
				>
			</n-form>
		</template>
	</n-modal>
</template>
<script setup lang="ts">
import type { ChannelTransferSelection, TransferResult } from '@/types/whatsapp-acquisition'
import { transferWhatsAppContact } from '@/api/modules/whatsapp-acquisition'
import { TransferSession, validManualReference } from './transfer-state'
import ProvenanceRecord from './ProvenanceRecord.vue'
const props = defineProps<{ selection: ChannelTransferSelection | null }>()
const show = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ transferred: [result: TransferResult]; refresh: [] }>()
const state = shallowRef({ busy: false, error: '' })
const session = new TransferSession(transferWhatsAppContact, next => {
	state.value = next
})
const accountRef = ref(''),
	userID = ref(''),
	displayName = ref(''),
	notes = ref(''),
	confirmed = ref(false)
let lastSelection = ''
watch([show, () => props.selection], ([open, selection]) => {
	if (!open || !selection) return
	const current = JSON.stringify({
		id: selection.company_id,
		version: selection.company_version,
		kind: selection.contact.kind,
		canonical: selection.contact.canonical,
	})
	if (current !== lastSelection) {
		accountRef.value = ''
		userID.value = ''
		displayName.value = selection.company_name
		notes.value = ''
		confirmed.value = false
		state.value = { busy: false, error: '' }
		lastSelection = current
	}
})
const canSubmit = computed(
	() =>
		!state.value.busy &&
		!!props.selection &&
		confirmed.value &&
		validManualReference(accountRef.value.trim(), 100) &&
		validManualReference(userID.value.trim(), 200) &&
		!!displayName.value.trim()
)
async function submit() {
	if (!canSubmit.value || !props.selection) return
	const selection = props.selection
	const result = await session.submit({
		company_id: selection.company_id,
		company_version: selection.company_version,
		contact_kind: selection.contact.kind,
		canonical: selection.contact.canonical,
		account_ref: accountRef.value.trim(),
		user_id: userID.value.trim(),
		display_name: displayName.value.trim(),
		notes: notes.value,
	})
	if (result) {
		emit('transferred', result)
		show.value = false
		confirmed.value = false
	}
}
function refresh() {
	if (!state.value.busy) {
		show.value = false
		emit('refresh')
	}
}
onUnmounted(() => session.dispose())
</script>
<style scoped>
.contact-value {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
</style>

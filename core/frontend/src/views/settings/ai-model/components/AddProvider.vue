<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:close-on-esc="false"
		:mask-closable="false"
		draggable
		class="w-150"
		:title="t('settings.aiModel.addProvider')">
		<n-form ref="addProviderFormDataRef" :model="addProviderFormData" :rules="rules">
			<n-form-item :label="$t('settings.aiModel.supplierTitle')" path="supplierTitle">
				<n-input v-model:value="addProviderFormData.supplierTitle"></n-input>
			</n-form-item>
			<n-form-item :label="$t('settings.aiModel.supplierName')" path="supplierName">
				<n-input v-model:value="addProviderFormData.supplierName"></n-input>
			</n-form-item>
			<n-form-item :label="t('settings.aiModel.apiPath')" path="baseUrl">
				<n-input v-model:value="addProviderFormData.baseUrl"></n-input>
			</n-form-item>
			<n-form-item :label="t('settings.aiModel.aPIKey')" path="apiKey">
				<n-input v-model:value="addProviderFormData.apiKey"></n-input>
			</n-form-item>
		</n-form>
		<template #footer>
			<div class="flex justify-end gap-5">
				<n-button>{{ t('common.actions.cancel') }}</n-button>
				<n-button type="primary" @click="confirmAddProvider(store)">{{ t('common.actions.confirm') }}</n-button>
			</div>
		</template>
	</n-modal>
</template>

<script setup lang="ts">
import { confirmAddProvider } from '../controller'
import { ModelStore } from '../dto'
const { t } = useI18n()
const store = inject<ModelStore>('modelStore')!
const { addProviderFormData, addProviderFormDataRef } = store
const show = ref(false)
const rules = computed(() => ({
	supplierTitle: [{ required: true, message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.supplierTitle') }), trigger: 'blur' }],
	supplierName: [{ required: true, message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.supplierName') }), trigger: 'blur' }],
	baseUrl: [{ required: true, message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.apiPath') }), trigger: 'blur' }],
	apiKey: [{ required: true, message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.aPIKey') }), trigger: 'blur' }],
}))

/**
 * @description Open modal
 */
function open() {
	show.value = true
}

/**
 * @description Close modal
 */
function close() {
	show.value = false
}

defineExpose({
	open,
	close,
})
</script>

<style scoped></style>

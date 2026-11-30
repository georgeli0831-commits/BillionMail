<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:close-on-esc="false"
		:mask-closable="false"
		draggable
		class="w-150"
		:title="t('settings.aiModel.addProvider')">
		<n-alert type="info" class="mb-12px"
			>保存不会调用提供方，不代表连接或生成已验证。模型 ID 请使用对应账号实际可用值。</n-alert
		>
		<n-alert v-if="providerError" type="error" class="mb-12px" role="alert">{{
			providerError
		}}</n-alert>
		<n-form-item label="供应商预设"
			><n-select v-model:value="preset" :options="presetOptions" @update:value="selectPreset"
		/></n-form-item>
		<n-form-item v-if="preset === 'qwen'" label="千问地域"
			><n-select v-model:value="addProviderFormData.baseUrl" :options="qwenRegions"
		/></n-form-item>
		<p v-if="preset === 'qwen'">
			API Key、模型与端点必须属于同一地域；专用 workspace 域名可手动填写。预设不验证账号权限。
		</p>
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
				<n-input
					v-model:value="addProviderFormData.apiKey"
					type="password"
					show-password-on="click"
					autocomplete="new-password"></n-input>
			</n-form-item>
		</n-form>
		<template #footer>
			<div class="flex justify-end gap-5">
				<n-button :disabled="providerBusy" @click="close">{{
					t('common.actions.cancel')
				}}</n-button>
				<n-button
					type="primary"
					:loading="providerBusy"
					:disabled="providerBusy"
					@click="confirmAddProvider(store)"
					>{{ t('common.actions.confirm') }}</n-button
				>
			</div>
		</template>
	</n-modal>
</template>

<script setup lang="ts">
import { confirmAddProvider } from '../controller'
import { ModelStore } from '../dto'
import { providerPresets, qwenRegions } from '../providers'
const { t } = useI18n()
const store = inject<ModelStore>('modelStore')!
const { addProviderFormData, addProviderFormDataRef, providerBusy, providerError } = store
const preset = ref('custom')
const presetOptions = [...providerPresets, { label: '自定义兼容服务', value: 'custom' }]
function selectPreset(value: string) {
	const selected = providerPresets.find(item => item.value === value)
	addProviderFormData.value = {
		supplierTitle: selected?.label || '',
		supplierName: selected?.value || '',
		baseUrl: selected?.baseUrl || '',
		apiKey: '',
	}
}
const show = ref(false)
const rules = computed(() => ({
	supplierTitle: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.supplierTitle') }),
			trigger: 'blur',
		},
	],
	supplierName: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.supplierName') }),
			trigger: 'blur',
		},
	],
	baseUrl: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.apiPath') }),
			trigger: 'blur',
		},
	],
	apiKey: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.aPIKey') }),
			trigger: 'blur',
		},
	],
}))

/**
 * @description Open modal
 */
function open() {
	providerError.value = ''
	selectPreset(preset.value)
	show.value = true
}

/**
 * @description Close modal
 */
function close() {
	show.value = false
	addProviderFormData.value.apiKey = ''
}

defineExpose({
	open,
	close,
})
</script>

<style scoped></style>

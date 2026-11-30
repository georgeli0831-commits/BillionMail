<template>
	<n-modal
		v-model:show="show"
		preset="card"
		draggable
		:close-on-esc="false"
		:mask-closable="false"
		:title="t('settings.aiModel.addModel')"
		class="w-100">
		<n-form ref="addModelFormRef" :model="addModelFormData" :rules="rules">
			<n-form-item :label="$t('settings.aiModel.modelId')" path="modelId">
				<n-input v-model:value="addModelFormData.modelId"></n-input>
			</n-form-item>
			<n-form-item :label="$t('settings.aiModel.modelAlias')" path="title">
				<n-input v-model:value="addModelFormData.title"></n-input>
			</n-form-item>
			<n-form-item :label="$t('settings.aiModel.modelFeature')" path="capability">
				<n-select
					v-model:value="addModelFormData.capability"
					:options="modelCapabilitiesExclude"
					multiple>
				</n-select>
			</n-form-item>
			<n-form-item :label="$t('settings.aiModel.contentLength')" path="max_tokens">
				<n-input-number
					v-model:value="addModelFormData.max_tokens"
					:min="1"
					class="w-100%"></n-input-number>
			</n-form-item>
		</n-form>
		<template #footer>
			<div class="flex justify-end gap-5">
				<n-button @click="close">{{ t('common.actions.cancel') }}</n-button>
				<n-button type="primary" @click="confirmAddModel(store)">{{
					t('common.actions.confirm')
				}}</n-button>
			</div>
		</template>
	</n-modal>
</template>

<script setup lang="ts">
import type { SelectOption } from 'naive-ui'
import { ModelStore } from '../dto'
import { confirmAddModel } from '../controller'
const { t } = useI18n()
const store = inject<ModelStore>('modelStore')!
const { addModelFormData, addModelFormRef } = store
const show = ref(false)
const modelCapabilities = computed<SelectOption[]>(() => [
	{
		label: t('settings.aiModel.capabilities.llm'),
		value: 'llm',
	},
	{
		label: t('settings.aiModel.capabilities.vision'),
		value: 'vision',
	},
	{
		label: t('settings.aiModel.capabilities.tools'),
		value: 'tools',
	},
	{
		label: t('settings.aiModel.capabilities.textToImage'),
		value: 'text-to-image',
	},
])

const modelCapabilitiesExclude = computed(() => {
	if (
		addModelFormData.value.capability.includes('llm') ||
		addModelFormData.value.capability.includes('vision') ||
		addModelFormData.value.capability.includes('tools')
	) {
		return modelCapabilities.value.map(item => {
			if (item.value === 'text-to-image') {
				return {
					...item,
					disabled: true,
				}
			} else {
				return item
			}
		})
	}

	if (addModelFormData.value.capability.includes('text-to-image')) {
		return modelCapabilities.value.map(item => {
			if (item.value === 'text-to-image') {
				return {
					...item,
				}
			} else {
				return {
					...item,
					disabled: true,
				}
			}
		})
	}

	return modelCapabilities.value
})

const rules = computed(() => ({
	modelId: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.modelId') }),
			trigger: 'blur',
		},
	],
	title: [
		{
			required: true,
			message: t('settings.aiModel.requiredField', { field: t('settings.aiModel.modelAlias') }),
			trigger: 'blur',
		},
	],
	capability: [
		{
			validator(_: any, value: any) {
				if (value.length) {
					return true
				} else {
					return new Error(
						t('settings.aiModel.requiredField', { field: t('settings.aiModel.modelFeature') })
					)
				}
			},
			trigger: 'blur',
		},
	],
	max_tokens: [
		{
			validator(_: any, value: any) {
				if (value) {
					return true
				} else {
					return new Error(
						t('settings.aiModel.requiredField', { field: t('settings.aiModel.contentLength') })
					)
				}
			},
			trigger: 'blur',
		},
	],
}))

/***
 * @description Open modal
 */
function open() {
	show.value = true
}

/**
 * @description Close  modal
 */
function close() {
	show.value = false
	addModelFormData.value.capability = ['llm']
	addModelFormData.value.max_tokens = 8192
	addModelFormData.value.modelId = ''
	addModelFormData.value.title = ''
}

defineExpose({
	open,
	close,
})
</script>

<style scoped></style>

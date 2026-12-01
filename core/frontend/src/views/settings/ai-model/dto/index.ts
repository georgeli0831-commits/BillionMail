import { FormInst } from 'naive-ui'

export type Provider = {
	supplierTitle: string
	supplierName: string
	baseUrl: string
	baseUrlExample: string
	isUseUrlExample: boolean
	hasApiKey: boolean
	home: string
	help: string
	status: boolean
	icon: string
	sort: number
}

export type ProviderForm = Provider & { apiKey: string }

export type Model = {
	modelId: string
	supplierName: string
	capability: string[]
	title: string
	status: boolean
	max_tokens: number
	source?: 'account' | 'official_preset' | 'saved'
}

export type ModelDiscovery = {
	models: Model[]
	source: 'account' | 'official_preset' | 'saved'
	warning?: string
	checked_at: number
}

export type AddProviderFormData = {
	supplierTitle: string
	supplierName: string
	baseUrl: string
	apiKey: string
}

export type AddModelFormData = {
	title: string
	modelId: string
	max_tokens: number
	capability: string[]
}

export type ModelStore = {
	providerList: Ref<Provider[]>
	modelList: Ref<Model[]>
	currentProvider: Ref<ProviderForm>
	configurationLoading: Ref<boolean>
	providerBusy: Ref<boolean>
	providerError: Ref<string>
	providerNotice: Ref<string>
	addProviderFormData: Ref<AddProviderFormData>
	addProviderFormDataRef: Ref<FormInst | null | undefined>
	addProviderRef: Ref<any>
	addModelFormData: Ref<AddModelFormData>
	addModelFormRef: Ref<FormInst | null | undefined>
	addModelRef: Ref<any>
}

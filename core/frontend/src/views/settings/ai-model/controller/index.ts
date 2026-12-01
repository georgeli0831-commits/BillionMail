import { instance } from '@/api'
import type { Model, ModelStore, Provider } from '../dto'
import { confirm } from '@/utils'
import { i18n } from '@/i18n'
import { keyUpdate } from '../providers'
import { decodeDiscovery } from '../discovery'
const { t } = i18n.global
export const instanceOptions = {
	fetchOptions: {
		get loading() {
			return t('template.ai.loading.message')
		},
		successMessage: true,
	},
}

// Only explicitly public metadata enters reactive state, even with an older server.
export function publicProvider(value: Provider): Provider {
	return {
		supplierTitle: value.supplierTitle,
		supplierName: value.supplierName,
		baseUrl: value.baseUrl,
		baseUrlExample: value.baseUrlExample,
		isUseUrlExample: value.isUseUrlExample,
		hasApiKey: value.hasApiKey === true,
		home: value.home,
		help: value.help,
		status: value.status,
		icon: value.icon,
		sort: value.sort,
	}
}
export async function getProviderList(store: ModelStore) {
	try {
		const selected = store.currentProvider.value.supplierName
		const values = await instance.post<Provider[], Provider[]>('/askai/supplier/list')
		store.providerList.value = values.map(publicProvider)
		const provider =
			store.providerList.value.find(item => item.supplierName === selected) ||
			store.providerList.value[0]
		if (provider) {
			store.currentProvider.value = { ...provider, apiKey: '' }
			await getModelList(provider.supplierName, store)
		} else {
			store.currentProvider.value.supplierName = ''
			store.currentProvider.value.apiKey = ''
			store.modelList.value = []
		}
	} catch {
		store.providerError.value = '供应商读取失败，请刷新后重试。'
	}
}
const modelRequests = new WeakMap<ModelStore, number>()
export function cancelModelDiscovery(store: ModelStore) {
	modelRequests.set(store, (modelRequests.get(store) || 0) + 1)
	store.configurationLoading.value = false
}
export async function getModelList(supplierName: string, store: ModelStore) {
	const ticket = (modelRequests.get(store) || 0) + 1
	modelRequests.set(store, ticket)
	const current = () =>
		modelRequests.get(store) === ticket && supplierName === store.currentProvider.value.supplierName
	store.configurationLoading.value = true
	store.providerError.value = ''
	store.providerNotice.value = ''
	try {
		const value = await instance.post<unknown, unknown>('/askai/supplier/discover_models', {
			supplierName,
		})
		if (!current()) return
		const discovery = decodeDiscovery(value, supplierName)
		store.modelList.value = discovery.models
		store.providerNotice.value =
			discovery.warning ||
			(discovery.source === 'account' ? '已读取账户模型，选择后即可测试连接。' : '')
	} catch {
		if (!current()) return
		store.providerError.value =
			'模型列表读取失败，已有模型仍保留。请检查已保存的配置或点击刷新模型。'
		if (!store.modelList.value.length) {
			try {
				const saved = await instance.post<Model[], Model[]>('/askai/supplier/models', {
					supplierName,
				})
				if (current() && Array.isArray(saved))
					store.modelList.value = decodeDiscovery(
						{
							models: saved.map(model => ({ ...model, source: 'saved' })),
							source: 'saved',
							checked_at: 0,
						},
						supplierName
					).models
			} catch {
				/* A failed refresh never clears saved models. */
			}
		}
	} finally {
		if (current()) store.configurationLoading.value = false
	}
}
export async function confirmAddProvider(store: ModelStore) {
	if (store.providerBusy.value) return
	store.providerError.value = ''
	store.providerNotice.value = ''
	try {
		await store.addProviderFormDataRef.value?.validate()
		store.providerBusy.value = true
		await instance.post(
			'/askai/supplier/add_supplier',
			{ ...store.addProviderFormData.value, ...keyUpdate(store.addProviderFormData.value.apiKey) },
			instanceOptions
		)
		store.addProviderRef.value.close()
		await getProviderList(store)
	} catch {
		store.providerError.value = '供应商未保存。请检查必填项、重复名称、API 地址及权限。'
	} finally {
		store.providerBusy.value = false
	}
}
export async function confirmAddModel(store: ModelStore) {
	try {
		await store.addModelFormRef.value?.validate()
		await instance.post(
			'/askai/supplier/add_model',
			{ ...store.addModelFormData.value, supplierName: store.currentProvider.value.supplierName },
			instanceOptions
		)
		await getModelList(store.currentProvider.value.supplierName, store)
		store.addModelRef.value.close()
	} catch {
		store.providerError.value = '模型未保存，请检查模型 ID、别名及服务端结果。'
	}
}
export async function getProviderConfiguration(store: ModelStore) {
	const supplierName = store.currentProvider.value.supplierName
	store.providerBusy.value = true
	store.providerError.value = ''
	try {
		const value = await instance.post<Provider, Provider>('/askai/supplier/get_supplier_config', {
			supplierName,
		})
		if (store.currentProvider.value.supplierName === supplierName) {
			const summary = publicProvider(value)
			store.currentProvider.value = { ...summary, apiKey: '' }
			const index = store.providerList.value.findIndex(item => item.supplierName === supplierName)
			if (index >= 0) store.providerList.value[index] = summary
		}
	} catch {
		store.providerError.value = '配置状态读取失败，不会回填 API Key。'
	} finally {
		store.providerBusy.value = false
	}
}
export async function changeProviderStatus(status: boolean, store: ModelStore) {
	if (store.providerBusy.value) return
	const provider = store.currentProvider.value
	store.providerBusy.value = true
	store.providerError.value = ''
	store.providerNotice.value = ''
	try {
		await instance.post(
			'/askai/supplier/set_supplier_status',
			{ supplierName: provider.supplierName, status },
			instanceOptions
		)
		provider.status = status
		const listed = store.providerList.value.find(
			item => item.supplierName === provider.supplierName
		)
		if (listed) listed.status = status
		await getModelList(provider.supplierName, store)
		store.providerNotice.value = '启用状态已保存；这不代表模型生成已验证。'
	} catch {
		provider.status = !status
		store.providerError.value = '启用状态未保存，请检查配置。'
	} finally {
		store.providerBusy.value = false
	}
}
export async function checkProviderApiConfiguration(store: ModelStore) {
	if (store.providerBusy.value) return
	const provider = store.currentProvider.value
	store.providerBusy.value = true
	store.providerError.value = ''
	store.providerNotice.value = ''
	try {
		await instance.post('/askai/supplier/testing', {
			supplierName: provider.supplierName,
			baseUrl: provider.baseUrl,
			...keyUpdate(provider.apiKey),
		})
		store.providerNotice.value =
			'模型列表连接检查成功；尚未验证选定模型的生成能力，请使用下方生成测试。'
	} catch {
		store.providerError.value = '连接检查未通过，请核对 API 地址、地域、Key、权限及额度。'
	} finally {
		store.providerBusy.value = false
	}
}
export async function setProviderConfiguration(store: ModelStore) {
	if (store.providerBusy.value) return
	const provider = store.currentProvider.value
	store.providerBusy.value = true
	store.providerError.value = ''
	store.providerNotice.value = ''
	try {
		await instance.post(
			'/askai/supplier/set_supplier_config',
			{
				supplierName: provider.supplierName,
				baseUrl: provider.baseUrl,
				...keyUpdate(provider.apiKey),
			},
			instanceOptions
		)
		provider.hasApiKey = provider.hasApiKey || !!provider.apiKey.trim()
		provider.apiKey = ''
		const listed = store.providerList.value.find(
			item => item.supplierName === provider.supplierName
		)
		if (listed) Object.assign(listed, publicProvider(provider))
		store.providerNotice.value = '配置已保存，正在读取可选模型。'
		await getModelList(provider.supplierName, store)
	} catch {
		store.providerError.value = '配置未保存；输入仍保留，请检查后重试。'
	} finally {
		store.providerBusy.value = false
	}
}
export async function setModelStatus(model: Model, status: boolean, store: ModelStore) {
	try {
		await instance.post(
			'/askai/supplier/set_model_status',
			{ supplierName: store.currentProvider.value.supplierName, modelId: model.modelId, status },
			instanceOptions
		)
	} catch {
		model.status = !status
		store.providerError.value = '模型启用状态未保存。'
	}
}
export async function removeProvider(store: ModelStore) {
	const supplierName = store.currentProvider.value.supplierName
	confirm({
		title: t('settings.aiModel.notice'),
		content: t('settings.aiModel.removeProvider', { name: supplierName }),
		onConfirm: async () => {
			try {
				await instance.post('/askai/supplier/remove_supplier', { supplierName }, instanceOptions)
				await getProviderList(store)
			} catch {
				store.providerError.value = '供应商删除失败。'
			}
		},
	})
}
export async function removeModel(model: Model, store: ModelStore) {
	if (model.source === 'account') {
		store.providerNotice.value = '账户模型来自供应商目录，请使用停用开关。'
		return
	}
	confirm({
		title: t('settings.aiModel.notice'),
		content: t('settings.aiModel.removeModel', { name: model.title }),
		onConfirm: async () => {
			try {
				await instance.post(
					'/askai/supplier/remove_model',
					{ supplierName: model.supplierName, modelId: model.modelId },
					instanceOptions
				)
				if (store.currentProvider.value.supplierName === model.supplierName)
					store.modelList.value = store.modelList.value.filter(
						item => item.modelId !== model.modelId
					)
			} catch {
				store.providerError.value = '模型删除失败。'
			}
		},
	})
}

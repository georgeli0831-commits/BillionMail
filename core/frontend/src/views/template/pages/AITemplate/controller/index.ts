import i18n from '@/i18n'
import { instance } from '@/api'
import { ChatInfo, TemplateStore, UsageInfo } from '../dto'
import { sliceContentToArray } from '../stream-state'
import { sendChat as streamChat } from '../stream-chat'
export { stopChat, disposeChat } from '../stream-chat'

const { t } = i18n.global

export const instanceOptions = {
	fetchOptions: {
		loading: t('template.ai.loading.message'),
		successMessage: true,
	},
}

/**
 * @description Create new template
 */
export async function createNewTemplate(chatId: string, temp_name: string) {
	try {
		await instance.post('/email_template/create', {
			temp_name,
			add_type: 2,
			chat_id: chatId,
			html_content: '',
		})
	} catch (error) {
		console.warn(error)
		throw error
	}
}

/**
 * @description Initial template info
 */
export async function initialTemplateInfo(store: TemplateStore) {
	await getModelList(store)
	await getChatInfo(store)
}

/**
 * @description Create ai template
 */
export async function createAiTemplate(sourceDomain: string) {
	try {
		const temp_name = `AI_temp_${new Date().getTime()}`
		const res = (await instance.post(
			'/askai/chat/create_chat',
			{
				domain: sourceDomain,
				add_type: 99,
				temp_name,
			},
			instanceOptions
		)) as Record<string, any>
		await createNewTemplate(res.chatId, temp_name)
		return res.chatId
	} catch (error) {
		console.warn(error)
		return null
	}
}

/**
 * @description Get model list
 */
export async function getModelList(store: TemplateStore) {
	const { modelList, currentModel, currentModelTitle } = store
	try {
		modelList.value = await instance.post('/askai/supplier/models')
		if (modelList.value.length) {
			currentModel.value = modelList.value[0]
			currentModelTitle.value = modelList.value[0].title
		}
	} catch (error) {
		console.warn(error)
	}
}

/**
 * @description Get chat list
 */
export async function getChatList() {
	// const { } = store
	try {
		await instance.post('/askai/chat/get_chat_list')
	} catch (error) {
		console.warn(error)
	}
}

/**
 * @description Get chat info
 */
export async function getChatInfo(store: TemplateStore) {
	const { chatId, chatInfo, currentModel, modelList, currentModelTitle, chatRecord, usageRecord } =
		store
	try {
		chatInfo.value = (await instance.post('/askai/chat/info', { chatId: chatId.value })) as ChatInfo
		// Check chatInfo and assign currentModel and currentModelTitle
		if (chatInfo.value.modelId && modelList.value.length) {
			const findModel = modelList.value.find(
				item =>
					item.modelId == chatInfo.value.modelId && item.supplierName == chatInfo.value.supplierName
			)
			if (findModel) {
				currentModel.value = findModel
				currentModelTitle.value = findModel.title
			}
		}
		// Init chatRecord
		for (let i = 0; i < chatInfo.value.messages.length; i++) {
			const key = `${chatInfo.value.messages[i].content}_+_${chatRecord.value.size}`
			if (chatInfo.value.messages[i].role == 'user') {
				const next = chatInfo.value.messages[i + 1]
				chatRecord.value.set(
					key,
					sliceContentToArray(next?.role === 'assistant' ? next.content : '')
				)
				if (next?.role === 'assistant' && next.usage) usageRecord.value.set(key, next.usage)
			}
		}
	} catch {
		store.error.value = '会话读取失败，请重试；当前草稿保留。'
	}
}

export async function sendChat(store: TemplateStore, event?: KeyboardEvent) {
	await streamChat(store, event, async () => {
		await getHtmlTemplateContent(store, usage =>
			store.usageRecord.value.set(store.currentChatRecordKey.value, usage)
		)
	})
}

/**
 * @description Remove markdown code mark
 */
export function removeHtmlCodeBlockMarkers(content: string) {
	return content.replace(/```html/g, '').replace(/```$/gm, '')
}

/**
 * @description Remove sign code for "<<<<<search" and ">>>>>replace"
 */
export function removeSignCode(content: string) {
	const signCodeRegex = /<<<<<<<\s+SEARCH[\s\S]*?=======([\s\S]*?)>>>>>>>\s+REPLACE/g
	return content.replace(signCodeRegex, '$1')
}

/**
 * @description Get content from title tags
 */
export function getContentFromTitleTags(content: string) {
	const match = content.match(/<title>(.*?)<\/title>/i)
	return match ? match[1] : ''
}

/**
 * @description Get html template code content
 */
export async function getHtmlTemplateContent(
	store: TemplateStore,
	callback?: (usage: UsageInfo) => void
) {
	const { chatId, previewCode, previewTit } = store
	try {
		const codeContent = (await instance.post('/askai/chat/get_html', {
			chatId: chatId.value,
		})) as Record<string, any>
		if (!codeContent || typeof codeContent.html_content !== 'string')
			throw new Error('invalid-template')
		previewCode.value = codeContent.html_content
		previewTit.value = getContentFromTitleTags(previewCode.value)
		if (callback) {
			callback(codeContent.last_usage)
		}
	} catch (error) {
		store.error.value = '模板内容读取失败；当前草稿未被替换。'
		throw error
	}
}

/**
 * @description Save code change
 */
export async function saveCodeChange(store: TemplateStore) {
	const { previewCode, chatId } = store
	try {
		await instance.post(
			'/askai/chat/modify_html',
			{ chatId: chatId.value, content: previewCode.value },
			instanceOptions
		)
		await getHtmlTemplateContent(store)
		store.error.value = ''
		return true
	} catch {
		store.error.value = '模板保存结果未确认；当前编辑内容已保留，请重试。'
		return false
	}
}

/**
 * @description Duplicate template
 */
export async function duplicateTemplate() {}

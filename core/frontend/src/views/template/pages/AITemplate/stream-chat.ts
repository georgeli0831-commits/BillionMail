import { instance } from '@/api'
import { i18n } from '@/i18n'
import type { TemplateStore } from './dto'
import { ChatEventDecoder, sliceContentToArray } from './stream-state'
interface StreamRun {
	controller: AbortController
	cancelled: boolean
	xhr: XMLHttpRequest | null
	prompt: string
}
const runs = new WeakMap<TemplateStore, StreamRun>()
const current = (store: TemplateStore, run: StreamRun) => runs.get(store) === run && !run.cancelled
export function disposeChat(store: TemplateStore) {
	const run = runs.get(store)
	if (run) {
		run.cancelled = true
		run.controller.abort()
		run.xhr?.abort()
		runs.delete(store)
	}
	store.isChat.value = false
	store.generateShow.value = false
}
export async function stopChat(store: TemplateStore) {
	const run = runs.get(store)
	if (!run) return
	disposeChat(store)
	if (!store.questionContent.value) store.questionContent.value = run.prompt
	store.error.value = '已停止本页接收，正在确认服务端取消；不会自动重试。'
	try {
		await instance.post('/askai/chat/stop', { chatId: store.chatId.value })
		store.error.value = '已请求停止生成；当前草稿保留，已发生的调用可能产生费用。'
	} catch {
		store.error.value = '已停止本页接收，但服务端取消未确认；请核对记录或用量后再发起新请求。'
	}
}
export async function sendChat(
	store: TemplateStore,
	e?: KeyboardEvent,
	refresh?: () => Promise<void>
) {
	if (store.isChat.value || !store.questionContent.value.trim()) return
	if (e && (e.isComposing || e.keyCode === 229 || e.shiftKey)) return
	e?.preventDefault()
	if (!store.currentModel.value.modelId || !store.currentModel.value.supplierName) {
		store.error.value = '请先配置并选择已启用的供应商与模型。'
		return
	}
	const run: StreamRun = {
		cancelled: false,
		controller: new AbortController(),
		xhr: null,
		prompt: store.questionContent.value,
	}
	runs.set(store, run)
	const key = `${run.prompt}_+_${store.chatRecord.value.size}`
	store.chatRecord.value.set(key, [])
	store.currentChatRecordKey.value = key
	store.error.value = ''
	store.questionContent.value = ''
	store.isChat.value = true
	store.generateShow.value = true
	let content = run.prompt
	if (store.useSpinTax.value)
		content += `  ${i18n.global.t('template.ai.spintax.instruction', { count: store.spinTaxLength.value })}`
	const decoder = new ChatEventDecoder()
	let position = 0,
		answer = '',
		streamError: unknown = null
	try {
		await instance.post(
			'/askai/chat/chat',
			{
				chatId: store.chatId.value,
				supplierName: store.currentModel.value.supplierName,
				modelId: store.currentModel.value.modelId,
				content,
				is_text: 'false',
			},
			{
				timeout: 120000,
				signal: run.controller.signal,
				fetchOptions: { cancelResInterceptor: true },
				responseType: 'text',
				onDownloadProgress: progress => {
					const xhr = progress.event?.target as XMLHttpRequest | null
					if (xhr) run.xhr = xhr
					if (!current(store, run) || streamError || !xhr) return
					try {
						const text = xhr.responseText
						for (const event of decoder.push(text.slice(position))) answer += event.content || ''
						position = text.length
						store.generateShow.value = false
						store.chatRecord.value.set(key, sliceContentToArray(answer))
						if (store.scrollable.value)
							store.chatScrollRef.value?.scrollTo({
								left: 0,
								top: store.scrollWrapperRef.value?.offsetHeight || 0,
							})
					} catch (error) {
						streamError = error
					}
				},
			}
		)
		if (!current(store, run)) return
		if (streamError) throw streamError
		decoder.finish()
		if (refresh) await refresh()
	} catch {
		if (current(store, run)) {
			store.error.value =
				'生成未成功完成。请核对连接、模型权限、额度或服务端结果；当前草稿已保留，不会自动重试。'
			if (!store.questionContent.value) store.questionContent.value = run.prompt
		}
	} finally {
		if (runs.get(store) === run) {
			store.isChat.value = false
			store.generateShow.value = false
			runs.delete(store)
		}
	}
}

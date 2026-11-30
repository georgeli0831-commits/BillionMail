import test from 'node:test'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import { moduleAt } from './local-ai-fixtures.mjs'
const chatStore = () =>
	Object.fromEntries(
		Object.entries({
			isChat: false,
			questionContent: 'Original prompt',
			chatId: 'fixture-chat',
			currentModel: { supplierName: 'openai', modelId: 'account-model' },
			chatRecord: new Map(),
			currentChatRecordKey: '',
			error: '',
			generateShow: false,
			useSpinTax: false,
			spinTaxLength: 1,
			scrollable: true,
			chatScrollRef: { scrollTo() {} },
			scrollWrapperRef: { offsetHeight: 1 },
			previewCode: '<html>preserved draft</html>',
		}).map(([key, value]) => [key, vue.ref(value)])
	)
async function streamModule(post) {
	const state = await import('../src/views/template/pages/AITemplate/stream-state.ts')
	return moduleAt('template/pages/AITemplate/stream-chat.ts', {
		'@/api': { instance: { post } },
		'@/i18n': { i18n: { global: { t: () => '' } } },
		'./stream-state': state,
	})
}
test('generation stream errors release busy and preserve both prompt and edited HTML', async () => {
	const stream = await streamModule(async () => {
			throw Error('offline')
		}),
		store = chatStore()
	await stream.sendChat(store)
	assert.equal(store.isChat.value, false)
	assert.equal(store.generateShow.value, false)
	assert.equal(store.questionContent.value, 'Original prompt')
	assert.equal(store.previewCode.value, '<html>preserved draft</html>')
	assert.ok(store.error.value)
})
test('completed split stream refreshes only after terminal event; cancelled old response is ignored', async () => {
	const wire = 'data: {"content":"hello"}\n\ndata: {"content":" world","is_end":true}\n\n'
	const stream = await streamModule(async (_path, _data, options) => {
			let text = ''
			for (const chunk of wire) {
				text += chunk
				options.onDownloadProgress({ event: { target: { responseText: text } } })
			}
		}),
		store = chatStore()
	let refresh = 0
	await stream.sendChat(store, undefined, async () => refresh++)
	assert.equal(refresh, 1)
	assert.equal([...store.chatRecord.value.values()][0].join(''), 'hello world')
	assert.equal(store.isChat.value, false)
	let finish,
		options,
		aborted = false
	const pending = await streamModule(async (path, _data, config) => {
		if (path.endsWith('/stop')) return
		options = config
		config.onDownloadProgress({
			event: {
				target: {
					responseText: 'data: {"content":"first"}\n\n',
					abort: () => {
						aborted = true
					},
				},
			},
		})
		await new Promise(resolve => {
			finish = resolve
		})
	})
	const other = chatStore(),
		work = pending.sendChat(other)
	await pending.stopChat(other)
	assert.equal(aborted, true)
	options.onDownloadProgress({ event: { target: { responseText: wire } } })
	finish()
	await work
	assert.equal(other.isChat.value, false)
	assert.equal([...other.chatRecord.value.values()][0].join(''), 'first')
	assert.equal(other.questionContent.value, 'Original prompt')
})
test('saving failure reports false and never replaces edited HTML', async () => {
	const controller = await moduleAt('template/pages/AITemplate/controller/index.ts', {
		'@/api': {
			instance: {
				post: async () => {
					throw Error('offline')
				},
			},
		},
		'@/i18n': { default: { global: { t: key => key } } },
		'../stream-state': await import('../src/views/template/pages/AITemplate/stream-state.ts'),
		'../stream-chat': {},
	})
	const store = chatStore()
	assert.equal(await controller.saveCodeChange(store), false)
	assert.equal(store.previewCode.value, '<html>preserved draft</html>')
	assert.ok(store.error.value)
})

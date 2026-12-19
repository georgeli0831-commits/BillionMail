import { parseSheet, workbookNames } from './parser-core'

interface Task {
	id: number
	filename: string
	buffer: ArrayBuffer
	selected?: number
	mode?: 'recipients'
}
self.onmessage = (event: MessageEvent<Task>) => {
	const { id, filename, buffer, selected, mode } = event.data
	try {
		const result =
			selected === undefined
				? workbookNames(buffer, filename)
				: parseSheet(buffer, filename, selected, mode)
		self.postMessage({ id, ok: true, result })
	} catch (error) {
		// Parser internals can contain raw cell values. Only our own bounded
		// boundary messages leave the worker; never log the file or raw error.
		const message =
			error instanceof Error &&
			/^(文件|请选择|压缩文件|加密文件|CSV |工作表 )/.test(error.message) &&
			error.message.length < 100
				? error.message
				: '文件格式损坏或不受支持，请检查工作表。'
		self.postMessage({ id, ok: false, message })
	}
}

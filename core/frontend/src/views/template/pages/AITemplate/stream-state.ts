export interface ChatEvent {
	content?: string
	is_end?: boolean
	error?: unknown
}
export class ChatEventDecoder {
	private buffer = ''
	ended = false
	push(chunk: string): ChatEvent[] {
		this.buffer = (this.buffer + chunk).replace(/\r\n/g, '\n')
		if (this.buffer.length > 1_048_576) throw new Error('生成事件超过限制。')
		const result: ChatEvent[] = []
		let boundary = this.buffer.indexOf('\n\n')
		while (boundary >= 0) {
			const event = this.buffer.slice(0, boundary)
			this.buffer = this.buffer.slice(boundary + 2)
			const lines = event.split('\n')
			const data = lines
				.filter(line => line.startsWith('data:'))
				.map(line => line.slice(5).trimStart())
				.join('\n')
			const name = lines
				.find(line => line.startsWith('event:'))
				?.slice(6)
				.trim()
			if (name === 'error') throw new Error('模型生成失败，请检查配置、额度或服务端结果。')
			if (data === '[DONE]') this.ended = true
			else if (data) {
				const value: unknown = JSON.parse(data)
				if (!value || typeof value !== 'object') throw new Error('生成事件格式错误。')
				const item = value as ChatEvent & { success?: boolean }
				if (item.error || item.success === false)
					throw new Error('模型生成失败，请检查配置、额度或服务端结果。')
				if (typeof item.content !== 'string' && item.is_end !== true)
					throw new Error('生成事件缺少内容。')
				if (item.is_end) this.ended = true
				result.push(item)
			}
			boundary = this.buffer.indexOf('\n\n')
		}
		return result
	}
	finish() {
		if (this.buffer.trim() || !this.ended)
			throw new Error('生成未完整结束；当前草稿已保留，请核对后重试。')
	}
}
export function sliceContentToArray(content: string): string[] {
	const pattern = /```[\s\S]*?(?:```|$)/g
	const code = content.match(pattern) || [],
		text = content.split(pattern),
		result: string[] = []
	for (let i = 0; i < Math.max(text.length, code.length); i++) {
		if (text[i]?.trim()) result.push(text[i])
		if (code[i]) result.push(code[i])
	}
	return result
}

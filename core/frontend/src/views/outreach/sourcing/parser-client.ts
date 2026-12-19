import { LIMITS } from './parser-limits.ts'
import type { ParsedSheet } from './parser-core'

let sequence = 0
export async function parseLocalFile(
	file: File,
	selected?: number,
	mode?: 'recipients'
): Promise<ParsedSheet | string[]> {
	if (!file.size || file.size > LIMITS.file) throw new Error('文件须大于 0 且不超过 5 MiB。')
	const buffer = await file.arrayBuffer()
	return new Promise((resolve, reject) => {
		const id = ++sequence
		const worker = new Worker(new URL('./import-worker.ts', import.meta.url), { type: 'module' })
		const timer = window.setTimeout(() => {
			worker.terminate()
			reject(new Error('解析超过 10 秒，已停止；请拆分文件后重试。'))
		}, LIMITS.timeout)
		const stop = () => {
			window.clearTimeout(timer)
			worker.terminate()
		}
		worker.onerror = () => {
			stop()
			reject(new Error('文件解析失败，请检查格式或拆分后重试。'))
		}
		worker.onmessage = (
			event: MessageEvent<{
				id: number
				ok: boolean
				result: ParsedSheet | string[]
				message: string
			}>
		) => {
			if (event.data.id !== id) return
			stop()
			if (event.data.ok) resolve(event.data.result)
			else reject(new Error(event.data.message))
		}
		worker.postMessage({ id, filename: file.name, buffer, selected, mode }, [buffer])
	})
}
export async function declaredFileHash(file: File): Promise<string> {
	if (!file.size || file.size > LIMITS.file) throw new Error('文件须大于 0 且不超过 5 MiB。')
	const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
	return [...new Uint8Array(digest)].map(byte => byte.toString(16).padStart(2, '0')).join('')
}

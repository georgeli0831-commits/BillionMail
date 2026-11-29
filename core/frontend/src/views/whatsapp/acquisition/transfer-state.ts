import type { TransferInput, TransferRequest, TransferResult } from '@/types/whatsapp-acquisition'
import { confirmedWriteRejection } from '../state.ts'

export interface TransferState {
	busy: boolean
	error: string
}
export type TransferAPI = (input: TransferRequest) => Promise<TransferResult>
export class TransferSession {
	state: TransferState = { busy: false, error: '' }
	private pending = new Map<string, TransferRequest>()
	private disposed = false
	private api: TransferAPI
	private changed: (state: TransferState) => void
	constructor(api: TransferAPI, changed: (state: TransferState) => void) {
		this.api = api
		this.changed = changed
	}
	private emit(patch: Partial<TransferState>) {
		if (!this.disposed) {
			this.state = { ...this.state, ...patch }
			this.changed(this.state)
		}
	}
	async submit(input: TransferInput): Promise<TransferResult | null> {
		if (this.disposed || this.state.busy) return null
		const fingerprint = JSON.stringify(input)
		let request = this.pending.get(fingerprint)
		if (!request) {
			if (this.pending.size >= 20) {
				this.emit({ error: '有多次未确认操作，请先核对已登记身份后重试。' })
				return null
			}
			request = { input: structuredClone(input), idempotency_key: crypto.randomUUID() }
			this.pending.set(fingerprint, request)
		}
		this.emit({ busy: true, error: '' })
		try {
			const result = await this.api(request)
			if (this.disposed) return null
			if (
				result.review_status !== 'pending_confirmation' ||
				!Number.isSafeInteger(result.identity.id) ||
				result.identity.id < 1 ||
				!Number.isSafeInteger(result.identity.version) ||
				result.identity.version < 1 ||
				result.identity.company_id !== request.input.company_id ||
				result.identity.consent_status !== 'unknown' ||
				result.contact.kind !== request.input.contact_kind ||
				result.contact.canonical !== request.input.canonical
			)
				throw new Error('result')
			this.pending.delete(fingerprint)
			return result
		} catch (error) {
			const rejected = confirmedWriteRejection(error)
			if (rejected) this.pending.delete(fingerprint)
			this.emit({
				error: rejected
					? '操作已被拒绝。请核对公司版本、来源及人工参考标识；资料变化时关闭并重新筛选后再确认。'
					: '登记结果未确认。相同资料重试会保留原公司版本与操作编号，避免丢失响应后重复创建。',
			})
			return null
		} finally {
			this.emit({ busy: false })
		}
	}
	dispose() {
		this.disposed = true
		this.pending.clear()
	}
}

export function validManualReference(value: string, maximum: number): boolean {
	return (
		value.length >= 1 && value.length <= maximum && /^[A-Za-z0-9][A-Za-z0-9._:@+-]*$/.test(value)
	)
}

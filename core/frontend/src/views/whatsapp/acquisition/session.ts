import type {
	AcquisitionPage,
	AcquisitionRun,
	AcquisitionStart,
} from '@/types/whatsapp-acquisition'
import { confirmedWriteRejection } from '../state.ts'

export interface AcquisitionAPI {
	start(input: AcquisitionStart): Promise<AcquisitionPage>
	get(runID: string): Promise<AcquisitionRun>
	results(input: { run_id: string; cursor: string; limit: number }): Promise<AcquisitionPage>
}
export interface AcquisitionState {
	page: AcquisitionPage | null
	busy: boolean
	error: string
	stopped: boolean
	pageIndex: number
}
export const initialAcquisitionState = (): AcquisitionState => ({
	page: null,
	busy: false,
	error: '',
	stopped: false,
	pageIndex: 0,
})
export class AcquisitionSession {
	state = initialAcquisitionState()
	private revision = 0
	private disposed = false
	private history = ['']
	private pending = new Map<string, AcquisitionStart>()
	private api: AcquisitionAPI
	private changed: (state: AcquisitionState) => void
	constructor(api: AcquisitionAPI, changed: (state: AcquisitionState) => void) {
		this.api = api
		this.changed = changed
	}
	private emit(patch: Partial<AcquisitionState>) {
		if (this.disposed) return
		this.state = { ...this.state, ...patch }
		this.changed(this.state)
	}
	private current(ticket: number) {
		return !this.disposed && ticket === this.revision
	}
	private begin() {
		const ticket = ++this.revision
		this.emit({ busy: true, error: '', stopped: false })
		return ticket
	}
	private validPage(page: AcquisitionPage, runID?: string) {
		if (
			!/^[a-f0-9]{32}$/.test(page.run.id) ||
			page.run.version < 1 ||
			page.run.source !== 'whatsapp_import_pool' ||
			!Number.isInteger(page.run.limit) ||
			page.run.limit < 1 ||
			page.run.limit > 50 ||
			(runID && page.run.id !== runID) ||
			page.next_cursor.length > 512 ||
			!Array.isArray(page.hits) ||
			!Array.isArray(page.unknowns)
		)
			throw new Error('page')
	}
	async start(input: Omit<AcquisitionStart, 'idempotency_key'>): Promise<void> {
		if (this.disposed || this.state.busy) return
		const snapshot = structuredClone(input),
			fingerprint = JSON.stringify(snapshot)
		let intent = this.pending.get(fingerprint)
		if (!intent) {
			if (this.pending.size >= 20) {
				this.emit({ error: '有多次结果未确认的筛选，请先核对原操作后重试。' })
				return
			}
			intent = { ...snapshot, idempotency_key: crypto.randomUUID() }
			this.pending.set(fingerprint, intent)
		}
		const ticket = this.begin()
		try {
			const page = await this.api.start(intent)
			if (!this.current(ticket)) return
			this.validPage(page)
			if (
				page.run.strategy_id !== intent.input.strategy_id ||
				page.run.strategy_version !== intent.input.strategy_version ||
				page.run.limit !== intent.limit
			)
				throw new Error('snapshot')
			this.pending.delete(fingerprint)
			this.history = ['']
			this.emit({ page, pageIndex: 0 })
		} catch (error) {
			const rejected = confirmedWriteRejection(error)
			if (rejected && this.current(ticket)) this.pending.delete(fingerprint)
			if (this.current(ticket))
				this.emit({
					error: rejected
						? '筛选被服务器拒绝，请核对策略版本与参数后重试。'
						: '筛选结果未确认。相同条件重试会使用原操作编号；当前已保存快照继续保留。',
				})
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	async load(runID: string): Promise<void> {
		if (this.disposed || this.state.busy) return
		const id = runID.trim()
		if (!/^[a-f0-9]{32}$/.test(id)) {
			this.emit({ error: '请输入 32 位有效运行编号。' })
			return
		}
		const ticket = this.begin()
		try {
			const run = await this.api.get(id)
			if (!this.current(ticket)) return
			if (
				run.id !== id ||
				run.version < 1 ||
				!Number.isInteger(run.limit) ||
				run.limit < 1 ||
				run.limit > 50
			)
				throw new Error('run')
			const page = await this.api.results({ run_id: id, cursor: '', limit: run.limit })
			if (!this.current(ticket)) return
			this.validPage(page, id)
			this.history = ['']
			this.emit({ page, pageIndex: 0 })
		} catch {
			if (this.current(ticket))
				this.emit({ error: '运行记录读取失败，请核对编号和权限；原快照保留。' })
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	async navigate(direction: 'previous' | 'next') {
		const page = this.state.page,
			oldIndex = this.state.pageIndex
		if (!page || this.disposed || this.state.busy || (direction === 'previous' && oldIndex < 1))
			return
		const cursor = direction === 'next' ? page.next_cursor : this.history[oldIndex - 1]
		if (direction === 'next' && !cursor) return
		const ticket = this.begin()
		try {
			const next = await this.api.results({ run_id: page.run.id, cursor, limit: page.run.limit })
			if (!this.current(ticket)) return
			this.validPage(next, page.run.id)
			if (next.run.version !== page.run.version || next.run.limit !== page.run.limit)
				throw new Error('snapshot')
			if (direction === 'next') this.history = [...this.history.slice(0, oldIndex + 1), cursor]
			this.emit({ page: next, pageIndex: oldIndex + (direction === 'next' ? 1 : -1) })
		} catch {
			if (this.current(ticket))
				this.emit({ error: '结果页读取失败，签名游标可能已失效；当前页与页码保留，可重试。' })
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	stop() {
		if (!this.disposed) {
			this.revision++
			this.emit({ busy: false, stopped: true })
		}
	}
	dispose() {
		this.disposed = true
		this.revision++
		this.pending.clear()
	}
}

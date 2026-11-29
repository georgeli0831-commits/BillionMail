import type { AIRun, AIResult, AIStartInput } from '@/types/sourcing-ai'
import { terminalStatuses } from './state.ts'
import { writeIntent, type Intent } from '../../outreach/sourcing/state.ts'

export interface AssessmentAPI {
	start(data: { input: AIStartInput; idempotency_key: string }): Promise<AIRun>
	get(data: { run_id: string }): Promise<AIRun>
	result(data: { run_id: string }): Promise<AIResult>
	cancel(data: { run_id: string; version: number; idempotency_key: string }): Promise<AIRun>
}
export interface SessionState {
	run: AIRun | null
	result: AIResult | null
	busy: boolean
	polling: boolean
	error: string
}
export class AssessmentSession {
	state: SessionState = { run: null, result: null, busy: false, polling: false, error: '' }
	private generation = 0
	private disposed = false
	private timer: ReturnType<typeof setTimeout> | null = null
	private startIntent: Intent | null = null
	private cancelIntent: Intent | null = null
	private api: AssessmentAPI
	private changed: (state: SessionState) => void
	private delay: number
	constructor(api: AssessmentAPI, changed: (state: SessionState) => void, delay = 2000) {
		this.api = api
		this.changed = changed
		this.delay = delay
	}
	private emit(patch: Partial<SessionState>) {
		this.state = { ...this.state, ...patch }
		this.changed(this.state)
	}
	private current(ticket: number) {
		return !this.disposed && ticket === this.generation
	}
	private begin() {
		if (this.timer) clearTimeout(this.timer)
		this.timer = null
		return ++this.generation
	}
	private applyRun(run: AIRun) {
		if (!this.state.run || run.id !== this.state.run.id || run.version >= this.state.run.version)
			this.emit({ run })
	}
	private schedule(ticket: number) {
		if (!this.current(ticket) || !this.state.run || terminalStatuses.has(this.state.run.status)) {
			if (this.current(ticket)) this.emit({ polling: false })
			return
		}
		this.emit({ polling: true })
		this.timer = setTimeout(() => {
			void this.refresh(ticket)
		}, this.delay)
	}
	private async readResult(ticket: number, run: AIRun) {
		const result = await this.api.result({ run_id: run.id })
		if (!this.current(ticket)) return
		this.applyRun(result.run)
		this.emit({ result })
	}
	private async refresh(ticket: number) {
		const previous = this.state.run
		if (!previous || !this.current(ticket)) return
		try {
			const run = await this.api.get({ run_id: previous.id })
			if (!this.current(ticket)) return
			this.applyRun(run)
			if (run.completed !== previous.completed || run.status !== previous.status)
				await this.readResult(ticket, run)
			this.schedule(ticket)
		} catch {
			if (this.current(ticket))
				this.emit({
					polling: false,
					error: '自动刷新中断，任务可能仍在运行。请按任务编号重新读取；这不会新建任务。',
				})
		}
	}
	async start(input: AIStartInput) {
		if (this.state.busy || this.disposed) return
		const ticket = this.begin()
		this.emit({ busy: true, polling: false, error: '' })
		this.startIntent = writeIntent(this.startIntent, input)
		try {
			const run = await this.api.start({ input, idempotency_key: this.startIntent.key })
			if (!this.current(ticket)) return
			this.startIntent = null
			this.cancelIntent = null
			this.emit({ run, result: null })
			await this.readResult(ticket, run)
			this.schedule(ticket)
		} catch {
			if (this.current(ticket))
				this.emit({
					error:
						'任务或结果未确认成功。已有编号时请读取该任务；相同内容重试会沿用未确认操作的编号。',
				})
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	async load(id: string) {
		if (this.state.busy || this.disposed || !/^[a-f0-9]{32}$/.test(id.trim())) return
		const ticket = this.begin()
		this.emit({ busy: true, polling: false, error: '' })
		try {
			const run = await this.api.get({ run_id: id.trim() })
			if (!this.current(ticket)) return
			this.emit({ run, result: null })
			await this.readResult(ticket, run)
			this.schedule(ticket)
		} catch {
			if (this.current(ticket)) this.emit({ error: '任务读取失败。请核对编号和权限，稍后重试。' })
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	async cancel() {
		const run = this.state.run
		if (!run || this.state.busy || this.disposed || terminalStatuses.has(run.status)) return
		const ticket = this.begin(),
			payload = { run_id: run.id, version: run.version }
		this.emit({ busy: true, polling: false, error: '' })
		this.cancelIntent = writeIntent(this.cancelIntent, payload)
		try {
			const cancelled = await this.api.cancel({
				...payload,
				idempotency_key: this.cancelIntent.key,
			})
			if (!this.current(ticket)) return
			this.cancelIntent = null
			this.applyRun(cancelled)
			await this.readResult(ticket, cancelled)
			this.schedule(ticket)
		} catch {
			if (this.current(ticket))
				this.emit({
					error: '取消未确认成功，可能已有新版本。请先重新读取任务；已完成的证据不会撤销。',
				})
		} finally {
			if (this.current(ticket)) this.emit({ busy: false })
		}
	}
	dispose() {
		this.disposed = true
		this.begin()
	}
}

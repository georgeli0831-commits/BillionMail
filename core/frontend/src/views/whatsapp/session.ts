import type { Page } from '@/types/sourcing'
import type {
	BoundWorkspaceCommand,
	IdentityListInput,
	WhatsAppDetail,
	WhatsAppDraft,
	WhatsAppEvent,
	WhatsAppIdentity,
	WhatsAppMutation,
	WhatsAppStatus,
	WhatsAppTask,
	WorkspaceCommand,
	WorkspaceSection,
} from '@/types/whatsapp'
import {
	PAGE_SIZE,
	confirmedWriteRejection,
	draftBlockReason,
	manualWorkspaceAvailable,
	pageOffset,
} from './state.ts'

export interface WorkspaceAPI {
	metadata(): Promise<WhatsAppStatus>
	list(input: IdentityListInput): Promise<Page<WhatsAppIdentity>>
	get(id: number): Promise<WhatsAppDetail>
	mutate(command: BoundWorkspaceCommand): Promise<WhatsAppMutation>
	timeline(id: number, limit: number, offset: number): Promise<Page<WhatsAppEvent>>
	drafts(id: number, limit: number, offset: number): Promise<Page<WhatsAppDraft>>
	tasks(id: number, limit: number, offset: number): Promise<Page<WhatsAppTask>>
}
export interface WorkspaceState {
	metadata: WhatsAppStatus | null
	list: Page<WhatsAppIdentity>
	listOffset: number
	detail: WhatsAppDetail | null
	selectedID: number
	listLoading: boolean
	detailLoading: boolean
	sectionLoading: boolean
	writing: boolean
	error: string
	pages: Record<WorkspaceSection, number>
}
export const initialWorkspaceState = (): WorkspaceState => ({
	metadata: null,
	list: { list: [], total: 0 },
	listOffset: 0,
	detail: null,
	selectedID: 0,
	listLoading: false,
	detailLoading: false,
	sectionLoading: false,
	writing: false,
	error: '',
	pages: { timeline: 1, drafts: 1, tasks: 1 },
})
export class WhatsAppSession {
	state = initialWorkspaceState()
	private disposed = false
	private selection = 0
	private listing = 0
	private metadataRead = 0
	private paging = 0
	private lastList: IdentityListInput | null = null
	private pending = new Map<string, BoundWorkspaceCommand>()
	private api: WorkspaceAPI
	private changed: (state: WorkspaceState) => void
	constructor(api: WorkspaceAPI, changed: (state: WorkspaceState) => void) {
		this.api = api
		this.changed = changed
	}
	private emit(patch: Partial<WorkspaceState>) {
		if (this.disposed) return
		this.state = { ...this.state, ...patch }
		this.changed(this.state)
	}
	async metadata() {
		if (this.disposed) return
		const ticket = ++this.metadataRead
		try {
			const metadata = await this.api.metadata()
			if (this.disposed || ticket !== this.metadataRead) return
			if (!manualWorkspaceAvailable(metadata)) throw new Error('status')
			this.emit({ metadata })
		} catch {
			if (ticket === this.metadataRead)
				this.emit({ metadata: null, error: '连接状态读取失败或模块未启用，人工工作区暂不可操作。' })
		}
	}
	async list(input: IdentityListInput, clearError = true) {
		if (this.disposed) return
		const ticket = ++this.listing
		this.lastList = { ...input }
		this.emit({ listLoading: true, ...(clearError ? { error: '' } : {}) })
		try {
			const list = await this.api.list(input)
			if (ticket === this.listing) this.emit({ list, listOffset: input.offset })
		} catch {
			if (ticket === this.listing)
				this.emit({ error: '会话身份读取失败，请刷新。当前已保存的资料仍保留。' })
		} finally {
			if (ticket === this.listing) this.emit({ listLoading: false })
		}
	}
	async select(id: number, clearError = true) {
		if (this.disposed || !Number.isSafeInteger(id) || id < 1) return
		const ticket = ++this.selection
		this.paging++
		this.emit({
			selectedID: id,
			detail: null,
			detailLoading: true,
			sectionLoading: false,
			...(clearError ? { error: '' } : {}),
		})
		try {
			const detail = await this.api.get(id)
			if (this.disposed || ticket !== this.selection) return
			if (detail.identity.id !== id || detail.identity.version < 1) throw new Error('identity')
			this.emit({
				detail: {
					...detail,
					timeline: { ...detail.timeline, list: detail.timeline.list.slice(0, PAGE_SIZE) },
					drafts: { ...detail.drafts, list: detail.drafts.list.slice(0, PAGE_SIZE) },
					tasks: { ...detail.tasks, list: detail.tasks.list.slice(0, PAGE_SIZE) },
				},
				pages: { timeline: 1, drafts: 1, tasks: 1 },
			})
		} catch {
			if (ticket === this.selection)
				this.emit({ error: '会话详情读取失败。请核对访问权限后刷新。' })
		} finally {
			if (ticket === this.selection) this.emit({ detailLoading: false })
		}
	}
	async page(section: WorkspaceSection, number: number) {
		const detail = this.state.detail
		if (!detail || this.state.writing || this.disposed) return
		let offset: number
		try {
			offset = pageOffset(number)
		} catch {
			return
		}
		const ticket = ++this.paging,
			selection = this.selection,
			id = detail.identity.id
		this.emit({ sectionLoading: true, error: '' })
		try {
			let next: WhatsAppDetail
			if (section === 'timeline')
				next = { ...detail, timeline: await this.api.timeline(id, PAGE_SIZE, offset) }
			else if (section === 'drafts')
				next = { ...detail, drafts: await this.api.drafts(id, PAGE_SIZE, offset) }
			else next = { ...detail, tasks: await this.api.tasks(id, PAGE_SIZE, offset) }
			if (!this.disposed && ticket === this.paging && selection === this.selection)
				this.emit({ detail: next, pages: { ...this.state.pages, [section]: number } })
		} catch {
			if (ticket === this.paging && selection === this.selection)
				this.emit({ error: '该页读取失败。原页面保留，可重试翻页。' })
		} finally {
			if (ticket === this.paging) this.emit({ sectionLoading: false })
		}
	}
	async write(command: WorkspaceCommand): Promise<boolean> {
		if (this.disposed || this.state.writing || !manualWorkspaceAvailable(this.state.metadata))
			return false
		const identity = this.state.detail?.identity
		if (command.action !== 'create' && !identity) return false
		if (command.action === 'draft' && identity && !identity.draft_allowed) {
			this.emit({ error: draftBlockReason(identity.draft_block_reason) })
			return false
		}
		const id = command.action === 'create' ? 0 : identity!.id
		const fingerprint = JSON.stringify({ id, command })
		let bound = this.pending.get(fingerprint)
		if (!bound) {
			bound = {
				...structuredClone(command),
				id,
				version: command.action === 'create' ? 0 : identity!.version,
				idempotency_key: crypto.randomUUID(),
			}
			if (this.pending.size >= 20) {
				this.emit({ error: '有多次结果未确认的写入，请先核对记录并重试原操作，避免重复创建。' })
				return false
			}
			this.pending.set(fingerprint, bound)
		}
		const selection = this.selection
		this.emit({ writing: true, error: '' })
		try {
			const result = await this.api.mutate(bound)
			if (this.disposed) return false
			if (
				!Number.isSafeInteger(result.identity.id) ||
				result.identity.id < 1 ||
				result.identity.version < 1
			)
				throw new Error('mutation')
			this.pending.delete(fingerprint)
			if (selection === this.selection) await this.select(result.identity.id, false)
			if (this.lastList) await this.list(this.lastList, false)
			return true
		} catch (error) {
			const rejected = confirmedWriteRejection(error)
			if (rejected) this.pending.delete(fingerprint)
			if (
				(rejected || command.action === 'draft') &&
				command.action !== 'create' &&
				selection === this.selection
			)
				await this.refreshPolicy(id, selection)
			this.emit({
				error: rejected
					? '服务器已拒绝此操作。请核对当前资料与版本后重试；重试会使用新的操作编号。'
					: '写入结果未确认。相同内容重试会复用原版本和操作编号，避免丢失响应后重复创建；禁联或退出会阻止草稿。',
			})
			return false
		} finally {
			this.emit({ writing: false })
		}
	}
	private async refreshPolicy(id: number, selection: number) {
		try {
			const detail = await this.api.get(id)
			if (
				!this.disposed &&
				selection === this.selection &&
				this.state.detail?.identity.id === id &&
				detail.identity.id === id &&
				detail.identity.version > 0
			) {
				this.emit({
					detail: { ...this.state.detail, identity: detail.identity, company: detail.company },
				})
			}
		} catch {
			/* Preserve current manual input when the policy refresh fails. */
		}
	}
	dispose() {
		this.disposed = true
		this.selection++
		this.listing++
		this.metadataRead++
		this.paging++
		this.pending.clear()
	}
	async refreshList() {
		if (this.lastList) await this.list(this.lastList, false)
	}
}

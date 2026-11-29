import { instance } from '@/api'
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
} from '@/types/whatsapp'
const base = '/okwhip/v1/whatsapp'
const post = <T>(path: string, input: object): Promise<T> =>
	instance.post<T, T>(`${base}/${path}`, input)
export const whatsappMetadata = () => post<WhatsAppStatus>('metadata', {})
export const listWhatsAppIdentities = (input: IdentityListInput) =>
	post<Page<WhatsAppIdentity>>('identities/list', input)
export const getWhatsAppIdentity = (id: number) => post<WhatsAppDetail>('identities/get', { id })
export function mutateWhatsApp(command: BoundWorkspaceCommand) {
	const { action, id, version, idempotency_key } = command
	const current = { id, version, idempotency_key }
	switch (action) {
		case 'create':
			return post<WhatsAppMutation>('identities/create', {
				identity: command.identity,
				idempotency_key,
			})
		case 'profile':
			return post<WhatsAppMutation>('identities/update', { ...current, profile: command.profile })
		case 'consent':
			return post<WhatsAppMutation>('identities/consent', { ...current, consent: command.consent })
		case 'note':
			return post<WhatsAppMutation>('notes/add', { ...current, note: command.note })
		case 'draft':
			return post<WhatsAppMutation>('drafts/save', { ...current, draft: command.draft })
		case 'task':
			return post<WhatsAppMutation>('tasks/save', { ...current, task: command.task })
		case 'complete':
			return post<WhatsAppMutation>('tasks/complete', {
				...current,
				task_id: command.task_id,
				task_version: command.task_version,
			})
		case 'block':
			return post<WhatsAppMutation>('identities/block', { ...current, reason: command.reason })
	}
}
export const whatsappTimeline = (id: number, limit: number, offset: number) =>
	post<Page<WhatsAppEvent>>('timeline/list', { id, limit, offset })
export const whatsappDrafts = (id: number, limit: number, offset: number) =>
	post<Page<WhatsAppDraft>>('drafts/list', { id, limit, offset })
export const whatsappTasks = (id: number, limit: number, offset: number) =>
	post<Page<WhatsAppTask>>('tasks/list', { id, limit, offset, status: '' })

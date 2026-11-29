import {
	getWhatsAppIdentity,
	listWhatsAppIdentities,
	mutateWhatsApp,
	whatsappDrafts,
	whatsappMetadata,
	whatsappTasks,
	whatsappTimeline,
} from '@/api/modules/whatsapp'
import { initialWorkspaceState, WhatsAppSession } from './session'
export function useWhatsAppWorkspace() {
	const state = shallowRef(initialWorkspaceState())
	const session = new WhatsAppSession(
		{
			metadata: whatsappMetadata,
			list: listWhatsAppIdentities,
			get: getWhatsAppIdentity,
			mutate: mutateWhatsApp,
			timeline: whatsappTimeline,
			drafts: whatsappDrafts,
			tasks: whatsappTasks,
		},
		next => {
			state.value = next
		}
	)
	onUnmounted(() => session.dispose())
	return { state, session }
}

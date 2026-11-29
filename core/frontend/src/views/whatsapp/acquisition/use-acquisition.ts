import {
	getWhatsAppAcquisition,
	startWhatsAppAcquisition,
	whatsAppAcquisitionResults,
} from '@/api/modules/whatsapp-acquisition'
import { AcquisitionSession, initialAcquisitionState } from './session'

export function useAcquisition() {
	const state = shallowRef(initialAcquisitionState())
	const session = new AcquisitionSession(
		{
			start: startWhatsAppAcquisition,
			get: getWhatsAppAcquisition,
			results: whatsAppAcquisitionResults,
		},
		next => {
			state.value = next
		}
	)
	onUnmounted(() => session.dispose())
	return { state, session }
}

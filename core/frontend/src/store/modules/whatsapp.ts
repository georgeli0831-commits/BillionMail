import { defineStore } from 'pinia'
import { whatsappCapability } from '@/views/whatsapp/capabilities'

// Capability is refreshed from the server and never persisted as authorization.
export default defineStore('WhatsAppCapability', () => {
	const enabled = ref(false)
	const state = ref<'loading' | 'ready' | 'unavailable'>('loading')
	function setVersion(data: unknown) {
		enabled.value = whatsappCapability(data)
		state.value = 'ready'
	}
	function unavailable() {
		enabled.value = false
		state.value = 'unavailable'
	}
	return { enabled, state, setVersion, unavailable }
})

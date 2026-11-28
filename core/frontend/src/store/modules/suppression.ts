import { defineStore } from 'pinia'
import { suppressionEnabled } from '@/views/outreach/suppressions/state'

// The existing authenticated version read carries only a feature flag, never a
// claim about the current user's role. Every action is authorised by the API.
export default defineStore('SuppressionCapability', () => {
	const enabled = ref(false)
	const state = ref<'loading' | 'ready' | 'unavailable'>('loading')

	function setVersion(data: unknown) {
		enabled.value = suppressionEnabled(data)
		state.value = 'ready'
	}

	function unavailable() {
		enabled.value = false
		state.value = 'unavailable'
	}

	return { enabled, state, setVersion, unavailable }
})

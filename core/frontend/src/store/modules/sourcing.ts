import { defineStore } from 'pinia'

export default defineStore('SourcingCapability', () => {
	const enabled = ref(false)
	const state = ref<'loading' | 'ready' | 'unavailable'>('loading')
	function setVersion(data: unknown) {
		enabled.value =
			typeof data === 'object' &&
			data !== null &&
			'okwhip_u3_enabled' in data &&
			data.okwhip_u3_enabled === true &&
			'okwhip_u1_enabled' in data &&
			data.okwhip_u1_enabled === true
		state.value = 'ready'
	}
	function unavailable() {
		enabled.value = false
		state.value = 'unavailable'
	}
	return { enabled, state, setVersion, unavailable }
})

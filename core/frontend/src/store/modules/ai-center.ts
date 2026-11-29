import { defineStore } from 'pinia'
import { aiCenterCapabilities } from '@/views/ai-center/capabilities'

export default defineStore('AICenterCapability', () => {
	const searchEnabled = ref(false)
	const aiEnabled = ref(false)
	const state = ref<'loading' | 'ready' | 'unavailable'>('loading')
	const enabled = computed(() => searchEnabled.value || aiEnabled.value)
	function setVersion(data: unknown) {
		const capabilities = aiCenterCapabilities(data)
		searchEnabled.value = capabilities.search
		aiEnabled.value = capabilities.ai
		state.value = 'ready'
	}
	function unavailable() {
		searchEnabled.value = false
		aiEnabled.value = false
		state.value = 'unavailable'
	}
	return { searchEnabled, aiEnabled, enabled, state, setVersion, unavailable }
})

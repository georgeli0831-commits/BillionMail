import { defineStore } from 'pinia'
import { mcpEnabled } from '@/views/outreach/mcp/state'

// Capability controls visibility only. The API rechecks active owner authority.
export default defineStore('McpCapability', () => {
	const enabled = ref(false)
	const state = ref<'loading' | 'ready' | 'unavailable'>('loading')
	function setVersion(data: unknown) {
		enabled.value = mcpEnabled(data)
		state.value = 'ready'
	}
	function unavailable() {
		enabled.value = false
		state.value = 'unavailable'
	}
	return { enabled, state, setVersion, unavailable }
})

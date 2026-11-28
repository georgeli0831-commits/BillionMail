import { defineStore } from 'pinia'
import { oneClickEnabled } from '@/views/market/task/unsubscribe-warning'

export default defineStore('UnsubscribeCapability', () => {
	const enabled = ref(false)
	const setVersion = (data: unknown) => { enabled.value = oneClickEnabled(data) }
	const unavailable = () => { enabled.value = false }
	return { enabled, setVersion, unavailable }
})

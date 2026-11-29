import type { DiscoveryInput, DiscoveryRun } from '@/types/sourcing-search'
import { startSourcingDiscovery, getSourcingDiscovery } from '@/api/modules/sourcing-search'
import { writeIntent, type Intent } from '@/views/outreach/sourcing/state'
import { RequestGate } from './state'

export function useDiscovery() {
	const run = ref<DiscoveryRun | null>(null),
		busy = ref(false),
		error = ref('')
	let intent: Intent | null = null
	let timer: ReturnType<typeof setTimeout> | undefined
	const gate = new RequestGate()
	function stop() {
		gate.stop()
		clearTimeout(timer)
		busy.value = false
	}
	async function read(id: string, ticket: number) {
		try {
			const result = await getSourcingDiscovery(id)
			if (!gate.current(ticket)) return
			run.value = result
			if (['queued', 'running'].includes(result.status)) {
				timer = setTimeout(() => read(id, ticket), 1500)
			} else busy.value = false
		} catch {
			if (gate.current(ticket)) {
				error.value = '搜索状态读取失败。可按记录编号重新读取；不会自动再调用搜索服务。'
				busy.value = false
			}
		}
	}
	async function start(input: DiscoveryInput) {
		if (busy.value) return
		stop()
		const ticket = gate.begin()
		busy.value = true
		error.value = ''
		intent = writeIntent(intent, input)
		try {
			const result = await startSourcingDiscovery(input, intent.key)
			if (!gate.current(ticket)) return
			run.value = result
			intent = null
			if (['queued', 'running'].includes(result.status)) await read(result.id, ticket)
			else busy.value = false
		} catch {
			if (gate.current(ticket)) {
				error.value = '搜索未确认成功，请核对配置或重试。相同内容重试沿用操作编号，避免重复计费。'
				busy.value = false
			}
		}
	}
	function resume(id: string) {
		if (!/^[a-f0-9]{32}$/.test(id)) {
			error.value = '请输入 32 位搜索记录编号。'
			return
		}
		stop()
		error.value = ''
		busy.value = true
		read(id, gate.begin())
	}
	onUnmounted(stop)
	return { run, busy, error, start, resume, stop }
}
